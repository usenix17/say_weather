package weather

import (
	"fmt"
	"math"
	"strings"
)

var stateNames = map[string]string{
	"AL": "Alabama", "AK": "Alaska", "AZ": "Arizona", "AR": "Arkansas",
	"CA": "California", "CO": "Colorado", "CT": "Connecticut", "DE": "Delaware",
	"FL": "Florida", "GA": "Georgia", "HI": "Hawaii", "ID": "Idaho",
	"IL": "Illinois", "IN": "Indiana", "IA": "Iowa", "KS": "Kansas",
	"KY": "Kentucky", "LA": "Louisiana", "ME": "Maine", "MD": "Maryland",
	"MA": "Massachusetts", "MI": "Michigan", "MN": "Minnesota", "MS": "Mississippi",
	"MO": "Missouri", "MT": "Montana", "NE": "Nebraska", "NV": "Nevada",
	"NH": "New Hampshire", "NJ": "New Jersey", "NM": "New Mexico", "NY": "New York",
	"NC": "North Carolina", "ND": "North Dakota", "OH": "Ohio", "OK": "Oklahoma",
	"OR": "Oregon", "PA": "Pennsylvania", "RI": "Rhode Island", "SC": "South Carolina",
	"SD": "South Dakota", "TN": "Tennessee", "TX": "Texas", "UT": "Utah",
	"VT": "Vermont", "VA": "Virginia", "WA": "Washington", "WV": "West Virginia",
	"WI": "Wisconsin", "WY": "Wyoming", "DC": "Washington D.C.",
}

func expandState(abbr string) string {
	if name, ok := stateNames[strings.ToUpper(abbr)]; ok {
		return name
	}
	return abbr
}

// BuildSpeech converts a Conditions struct into a natural-language string
// suitable for text-to-speech synthesis.
func BuildSpeech(c *Conditions) string {
	var sb strings.Builder

	fmt.Fprintf(&sb, "Current conditions in %s, %s. ", c.Location.City, expandState(c.Location.State))
	fmt.Fprintf(&sb, "%s. %d degrees. Winds at %d miles per hour. Humidity %d percent. ",
		c.Description,
		int(math.Round(c.TempF)),
		int(math.Round(c.WindMPH)),
		c.HumidityPct,
	)

	for _, f := range c.Forecast {
		if f.Label == "" {
			continue
		}
		fmt.Fprintf(&sb, "%s: %s, high of %d, low of %d. ",
			f.Label,
			f.Description,
			int(math.Round(f.HighF)),
			int(math.Round(f.LowF)),
		)
	}

	return sb.String()
}

// ZipPhrase converts a 5-digit zip code string to a spoken form,
// e.g. "10001" → "1 0 0 0 1".
func ZipPhrase(zip string) string {
	digits := make([]string, len(zip))
	for i, ch := range zip {
		digits[i] = string(ch)
	}
	return strings.Join(digits, " ")
}
