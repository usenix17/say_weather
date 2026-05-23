package config

import (
	"errors"
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	SIP     SIPConfig         `yaml:"sip"`
	Audio   AudioConfig       `yaml:"audio"`
	Weather WeatherConfig     `yaml:"weather"`
	Logging LoggingConfig     `yaml:"logging"`
	Callers map[string]string `yaml:"callers"`
}

type SIPConfig struct {
	Server           string   `yaml:"server"`
	Domain           string   `yaml:"domain"`
	Port             int      `yaml:"port"`
	Username         string   `yaml:"username"`
	AuthID           string   `yaml:"auth_id"`
	Password         string   `yaml:"password"`
	DisplayName      string   `yaml:"display_name"`
	Transport        string   `yaml:"transport"`
	RegisterInterval Duration `yaml:"register_interval"`
	LocalPort        int      `yaml:"local_port"`
	RTPPortMin       int      `yaml:"rtp_port_min"`
	RTPPortMax       int      `yaml:"rtp_port_max"`
}

type AudioConfig struct {
	Codec string `yaml:"codec"`
}

type WeatherConfig struct {
	// HTTPTimeout is applied to each geocoding and weather API request.
	HTTPTimeout Duration `yaml:"http_timeout"`
}

type LoggingConfig struct {
	Level  string `yaml:"level"`
	Format string `yaml:"format"`
}

// Duration wraps time.Duration for YAML unmarshaling ("300s", "5m", etc.).
type Duration time.Duration

func (d *Duration) UnmarshalYAML(value *yaml.Node) error {
	dur, err := time.ParseDuration(value.Value)
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", value.Value, err)
	}
	*d = Duration(dur)
	return nil
}

func (d Duration) D() time.Duration { return time.Duration(d) }

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading config %s: %w", path, err)
	}

	cfg := defaults()
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parsing config: %w", err)
	}

	if cfg.SIP.AuthID == "" {
		cfg.SIP.AuthID = cfg.SIP.Username
	}
	if cfg.SIP.Domain == "" {
		cfg.SIP.Domain = cfg.SIP.Server
	}

	return cfg, validate(cfg)
}

func defaults() *Config {
	return &Config{
		SIP: SIPConfig{
			Port:             5060,
			DisplayName:      "Weather Line",
			Transport:        "udp",
			RegisterInterval: Duration(300 * time.Second),
			LocalPort:        5060,
			RTPPortMin:       10000,
			RTPPortMax:       10100,
		},
		Audio: AudioConfig{
			Codec: "PCMU",
		},
		Weather: WeatherConfig{
			HTTPTimeout: Duration(10 * time.Second),
		},
		Logging: LoggingConfig{
			Level:  "info",
			Format: "json",
		},
	}
}

func validate(cfg *Config) error {
	var errs []error

	if cfg.SIP.Server == "" {
		errs = append(errs, errors.New("sip.server is required"))
	}
	if cfg.SIP.Username == "" {
		errs = append(errs, errors.New("sip.username is required"))
	}
	if cfg.SIP.Password == "" {
		errs = append(errs, errors.New("sip.password is required"))
	}
	switch cfg.SIP.Transport {
	case "udp", "tcp", "tls":
	default:
		errs = append(errs, fmt.Errorf("sip.transport must be udp/tcp/tls, got %q", cfg.SIP.Transport))
	}
	switch cfg.Audio.Codec {
	case "PCMU", "PCMA":
	default:
		errs = append(errs, fmt.Errorf("audio.codec must be PCMU or PCMA, got %q", cfg.Audio.Codec))
	}
	if cfg.SIP.RTPPortMax <= cfg.SIP.RTPPortMin {
		errs = append(errs, errors.New("sip.rtp_port_max must be > sip.rtp_port_min"))
	}

	return errors.Join(errs...)
}
