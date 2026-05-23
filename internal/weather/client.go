package weather

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Client fetches weather data using two APIs:
//   - api.zippopotam.us  — zip code → lat/lon (no key required)
//   - api.weather.gov    — NOAA/NWS weather data (no key required)
type Client struct {
	hc *http.Client
}

func NewClient(timeout time.Duration) *Client {
	return &Client{hc: &http.Client{Timeout: timeout}}
}

// Location holds the geographic result of a zip code lookup.
type Location struct {
	City  string
	State string // 2-letter abbreviation
	Lat   float64
	Lon   float64
}

// ForecastDay is one day of the 3-day forecast.
type ForecastDay struct {
	Label       string // "Today", "Tomorrow", or weekday name
	Description string // NWS short forecast (e.g., "Mostly Sunny")
	HighF       float64
	LowF        float64
}

// Conditions is the full weather result returned to the caller.
type Conditions struct {
	Location    Location
	TempF       float64
	Description string // NWS text description (e.g., "Partly Cloudy")
	WindMPH     float64
	HumidityPct int
	Forecast    [3]ForecastDay
}

// Fetch geocodes zip then retrieves current conditions + 3-day forecast from NOAA.
func (c *Client) Fetch(ctx context.Context, zip string) (*Conditions, error) {
	loc, err := c.geocodeZip(ctx, zip)
	if err != nil {
		return nil, fmt.Errorf("geocoding %s: %w", zip, err)
	}
	return c.fetchWeather(ctx, loc)
}

// ── Geocoding (zippopotam.us) ─────────────────────────────────────────────────

type zippoResponse struct {
	Places []struct {
		PlaceName string `json:"place name"`
		StateAbbr string `json:"state abbreviation"`
		Latitude  string `json:"latitude"`
		Longitude string `json:"longitude"`
	} `json:"places"`
}

func (c *Client) geocodeZip(ctx context.Context, zip string) (*Location, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.zippopotam.us/us/"+zip, nil)
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("geocode request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("zip code %s not found", zip)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("geocode HTTP %d", resp.StatusCode)
	}

	var zr zippoResponse
	if err := json.NewDecoder(resp.Body).Decode(&zr); err != nil {
		return nil, fmt.Errorf("geocode decode: %w", err)
	}
	if len(zr.Places) == 0 {
		return nil, fmt.Errorf("no places for zip %s", zip)
	}

	p := zr.Places[0]
	lat, err := strconv.ParseFloat(p.Latitude, 64)
	if err != nil {
		return nil, fmt.Errorf("bad latitude %q: %w", p.Latitude, err)
	}
	lon, err := strconv.ParseFloat(p.Longitude, 64)
	if err != nil {
		return nil, fmt.Errorf("bad longitude %q: %w", p.Longitude, err)
	}

	return &Location{City: p.PlaceName, State: p.StateAbbr, Lat: lat, Lon: lon}, nil
}

// ── NOAA / NWS weather ────────────────────────────────────────────────────────

// noaaGet performs a GET against api.weather.gov with the required User-Agent.
func (c *Client) noaaGet(ctx context.Context, url string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "call_weather/1.0 github.com/starnix/call_weather")
	req.Header.Set("Accept", "application/geo+json")

	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("NOAA request %s: %w", url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("NOAA HTTP %d for %s", resp.StatusCode, url)
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}

// noaaPointsResp is the /points/{lat},{lon} response.
type noaaPointsResp struct {
	Properties struct {
		Forecast            string `json:"forecast"`
		ObservationStations string `json:"observationStations"`
		RelativeLocation    struct {
			Properties struct {
				City  string `json:"city"`
				State string `json:"state"`
			} `json:"properties"`
		} `json:"relativeLocation"`
	} `json:"properties"`
}

// noaaStationsResp is the /gridpoints/{wfo}/{x},{y}/stations response.
type noaaStationsResp struct {
	Features []struct {
		Properties struct {
			StationIdentifier string `json:"stationIdentifier"`
		} `json:"properties"`
	} `json:"features"`
}

// noaaValue is a nullable numeric measurement with a unit code.
type noaaValue struct {
	Value    *float64 `json:"value"`
	UnitCode string   `json:"unitCode"`
}

// noaaObsResp is the /stations/{id}/observations/latest response.
type noaaObsResp struct {
	Properties struct {
		TextDescription  string    `json:"textDescription"`
		Temperature      noaaValue `json:"temperature"`
		WindSpeed        noaaValue `json:"windSpeed"`
		RelativeHumidity noaaValue `json:"relativeHumidity"`
	} `json:"properties"`
}

// noaaForecastResp is the /gridpoints/{wfo}/{x},{y}/forecast response.
type noaaForecastResp struct {
	Properties struct {
		Periods []struct {
			Name        string `json:"name"`
			IsDaytime   bool   `json:"isDaytime"`
			Temperature int    `json:"temperature"`
			ShortForecast string `json:"shortForecast"`
		} `json:"periods"`
	} `json:"properties"`
}

func (c *Client) fetchWeather(ctx context.Context, loc *Location) (*Conditions, error) {
	// Step 1: resolve grid point (forecast URL + observation stations URL).
	var pts noaaPointsResp
	ptsURL := fmt.Sprintf("https://api.weather.gov/points/%.4f,%.4f", loc.Lat, loc.Lon)
	if err := c.noaaGet(ctx, ptsURL, &pts); err != nil {
		return nil, fmt.Errorf("NWS points: %w", err)
	}

	// Use NWS location name if available (nearest city is more precise than zip centroid).
	if pts.Properties.RelativeLocation.Properties.City != "" {
		loc.City = pts.Properties.RelativeLocation.Properties.City
		loc.State = pts.Properties.RelativeLocation.Properties.State
	}

	// Steps 2+3 (current observation) and 4 (forecast) run concurrently.
	type obsResult struct {
		obs *noaaObsResp
		err error
	}
	type fcResult struct {
		fc  *noaaForecastResp
		err error
	}

	obsCh := make(chan obsResult, 1)
	fcCh := make(chan fcResult, 1)

	go func() {
		obs, err := c.fetchObservation(ctx, pts.Properties.ObservationStations)
		obsCh <- obsResult{obs, err}
	}()
	go func() {
		var fc noaaForecastResp
		err := c.noaaGet(ctx, pts.Properties.Forecast, &fc)
		fcCh <- fcResult{&fc, err}
	}()

	obsRes := <-obsCh
	fcRes := <-fcCh

	if fcRes.err != nil {
		return nil, fmt.Errorf("NWS forecast: %w", fcRes.err)
	}
	periods := fcRes.fc.Properties.Periods

	cond := &Conditions{Location: *loc}

	// Populate current conditions from the latest observation when available;
	// fall back to the first forecast period if observation data is missing.
	if obsRes.err == nil && obsRes.obs != nil {
		obs := obsRes.obs.Properties
		if obs.Temperature.Value != nil {
			cond.TempF = celsiusToF(*obs.Temperature.Value)
		}
		if obs.WindSpeed.Value != nil {
			cond.WindMPH = toMPH(*obs.WindSpeed.Value, obs.WindSpeed.UnitCode)
		}
		if obs.RelativeHumidity.Value != nil {
			cond.HumidityPct = int(math.Round(*obs.RelativeHumidity.Value))
		}
		cond.Description = obs.TextDescription
	}
	// Fill any blanks from the first forecast period.
	if len(periods) > 0 {
		if cond.TempF == 0 {
			cond.TempF = float64(periods[0].Temperature)
		}
		if cond.Description == "" {
			cond.Description = periods[0].ShortForecast
		}
	}

	cond.Forecast = buildForecast(periods)
	return cond, nil
}

// fetchObservation gets the latest reading from the nearest NWS station.
func (c *Client) fetchObservation(ctx context.Context, stationsURL string) (*noaaObsResp, error) {
	var stations noaaStationsResp
	if err := c.noaaGet(ctx, stationsURL, &stations); err != nil {
		return nil, err
	}
	if len(stations.Features) == 0 {
		return nil, fmt.Errorf("no observation stations found")
	}
	stationID := stations.Features[0].Properties.StationIdentifier
	obsURL := "https://api.weather.gov/stations/" + stationID + "/observations/latest"

	var obs noaaObsResp
	if err := c.noaaGet(ctx, obsURL, &obs); err != nil {
		return nil, err
	}
	return &obs, nil
}

// buildForecast extracts the next 3 daytime periods and pairs each with its
// corresponding overnight low from the following night period.
func buildForecast(periods []struct {
	Name          string `json:"name"`
	IsDaytime     bool   `json:"isDaytime"`
	Temperature   int    `json:"temperature"`
	ShortForecast string `json:"shortForecast"`
}) [3]ForecastDay {
	var forecast [3]ForecastDay
	dayCount := 0

	for i := 0; i < len(periods) && dayCount < 3; i++ {
		p := periods[i]
		if !p.IsDaytime {
			continue
		}

		label := p.Name
		switch dayCount {
		case 0:
			label = "Today"
		case 1:
			label = "Tomorrow"
		}

		f := ForecastDay{
			Label:       label,
			Description: p.ShortForecast,
			HighF:       float64(p.Temperature),
		}

		// Pair with the immediately following night period for the low.
		if i+1 < len(periods) && !periods[i+1].IsDaytime {
			f.LowF = float64(periods[i+1].Temperature)
		}

		forecast[dayCount] = f
		dayCount++
	}

	return forecast
}

// ── Unit conversions ──────────────────────────────────────────────────────────

func celsiusToF(c float64) float64 { return c*9.0/5.0 + 32 }

func toMPH(value float64, unitCode string) float64 {
	switch {
	case strings.Contains(unitCode, "km_h"):
		return value * 0.621371
	case strings.Contains(unitCode, "m_s"):
		return value * 2.23694
	default:
		return value // assume already mph
	}
}
