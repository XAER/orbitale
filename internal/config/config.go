// Package config loads orbitale.yaml and environment overrides.
package config

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"time"

	"gopkg.in/yaml.v3"
)

// Agent is an agent allowed to push metrics, identified by its token.
type Agent struct {
	Name  string `yaml:"name"`
	Token string `yaml:"token"`
}

// Retention controls how long each resolution is kept.
type Retention struct {
	Raw    time.Duration `yaml:"raw"`
	Minute time.Duration `yaml:"minute"`
	Hour   time.Duration `yaml:"hour"`
}

// Config is the server configuration.
type Config struct {
	Listen    string    `yaml:"listen"`
	DataDir   string    `yaml:"data_dir"`
	Agents    []Agent   `yaml:"agents"`
	Retention Retention `yaml:"retention"`
	Weather   Weather   `yaml:"weather"`
}

// Weather points the weather widget at Open-Meteo, or at a self-hosted
// instance of it. Empty fields use the public service.
type Weather struct {
	ForecastURL  string `yaml:"forecast_url"`
	GeocodingURL string `yaml:"geocoding_url"`
}

// Default returns a config with sensible defaults.
func Default() Config {
	return Config{
		Listen:  ":8080",
		DataDir: "/data",
		Retention: Retention{
			Raw:    48 * time.Hour,
			Minute: 30 * 24 * time.Hour,
			Hour:   365 * 24 * time.Hour,
		},
	}
}

var envRef = regexp.MustCompile(`\$\{env:([A-Za-z_][A-Za-z0-9_]*)\}`)

// expandEnv replaces ${env:NAME} references, so secrets can stay out of the file.
func expandEnv(s string) string {
	return envRef.ReplaceAllStringFunc(s, func(m string) string {
		return os.Getenv(envRef.FindStringSubmatch(m)[1])
	})
}

// Load reads the YAML file at path (if it exists) on top of the defaults,
// then applies ORBITALE_* environment overrides.
func Load(path string) (Config, error) {
	cfg := Default()
	if path != "" {
		raw, err := os.ReadFile(path)
		switch {
		case err == nil:
			if err := yaml.Unmarshal([]byte(expandEnv(string(raw))), &cfg); err != nil {
				return cfg, fmt.Errorf("parse %s: %w", path, err)
			}
		case errors.Is(err, os.ErrNotExist):
			// No file is fine: env-only setups are supported.
		default:
			return cfg, err
		}
	}
	if v := os.Getenv("ORBITALE_LISTEN"); v != "" {
		cfg.Listen = v
	}
	if v := os.Getenv("ORBITALE_DATA_DIR"); v != "" {
		cfg.DataDir = v
	}
	if v := os.Getenv("ORBITALE_WEATHER_FORECAST_URL"); v != "" {
		cfg.Weather.ForecastURL = v
	}
	if v := os.Getenv("ORBITALE_WEATHER_GEOCODING_URL"); v != "" {
		cfg.Weather.GeocodingURL = v
	}
	// A single agent token from env is the quickest way to get started.
	if v := os.Getenv("ORBITALE_AGENT_TOKEN"); v != "" {
		cfg.Agents = append(cfg.Agents, Agent{Name: "default", Token: v})
	}
	return cfg, cfg.Validate()
}

// Validate checks for configuration mistakes that would fail silently later.
func (c Config) Validate() error {
	seen := map[string]bool{}
	for _, a := range c.Agents {
		if a.Token == "" {
			return fmt.Errorf("agent %q has an empty token", a.Name)
		}
		if len(a.Token) < 16 {
			return fmt.Errorf("agent %q token is shorter than 16 characters", a.Name)
		}
		if seen[a.Token] {
			return fmt.Errorf("agent %q reuses another agent's token", a.Name)
		}
		seen[a.Token] = true
	}
	if c.Retention.Raw <= 0 || c.Retention.Minute <= 0 || c.Retention.Hour <= 0 {
		return errors.New("retention durations must be positive")
	}
	return nil
}
