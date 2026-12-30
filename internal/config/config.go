// Package config loads tslinks runtime configuration from YAML, env vars, and flags.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/hardiksethi22/tslinks/internal/slug"
	"gopkg.in/yaml.v3"
)

const (
	DefaultDataDir        = "./data"
	DefaultHealthInterval = 60 * time.Second
	MinHealthInterval     = 15 * time.Second
)

// Config holds all configuration needed to start tslinks.
type Config struct {
	DataDir        string        `yaml:"data_dir"`
	Namespaces     []string      `yaml:"namespaces"`
	AuthKey        string        `yaml:"auth_key"`
	ClientSecret   string        `yaml:"client_secret"`
	AdvertiseTags  []string      `yaml:"advertise_tags"`
	ControlURL     string        `yaml:"control_url"`
	AdminLogin     string        `yaml:"admin_login"`
	ExtraHosts     []string      `yaml:"extra_hosts"`
	EnableTLS      bool          `yaml:"enable_tls"`
	HealthInterval time.Duration `yaml:"health_interval"`
	ListenDev      string        `yaml:"listen_dev"`
}

type yamlConfig struct {
	DataDir        string   `yaml:"data_dir"`
	Namespaces     []string `yaml:"namespaces"`
	AuthKey        string   `yaml:"auth_key"`
	ClientSecret   string   `yaml:"client_secret"`
	AdvertiseTags  []string `yaml:"advertise_tags"`
	ControlURL     string   `yaml:"control_url"`
	AdminLogin     string   `yaml:"admin_login"`
	ExtraHosts     []string `yaml:"extra_hosts"`
	EnableTLS      bool     `yaml:"enable_tls"`
	HealthInterval string   `yaml:"health_interval"`
	ListenDev      string   `yaml:"listen_dev"`
}

// Load reads an optional YAML file and applies environment variable overrides.
// Explicit env vars win over YAML values; listenDev overrides ListenDev when non-empty.
func Load(yamlPath, listenDev string) (Config, error) {
	cfg := Config{
		DataDir:        DefaultDataDir,
		HealthInterval: DefaultHealthInterval,
	}

	if yamlPath == "" {
		yamlPath = os.Getenv("TSLINKS_CONFIG")
	}
	if yamlPath != "" {
		data, err := os.ReadFile(yamlPath)
		if err != nil {
			return Config{}, fmt.Errorf("read config %q: %w", yamlPath, err)
		}
		var yc yamlConfig
		if err := yaml.Unmarshal(data, &yc); err != nil {
			return Config{}, fmt.Errorf("parse config %q: %w", yamlPath, err)
		}
		if yc.DataDir != "" {
			cfg.DataDir = yc.DataDir
		}
		if len(yc.Namespaces) > 0 {
			cfg.Namespaces = append([]string(nil), yc.Namespaces...)
		}
		if yc.AuthKey != "" {
			cfg.AuthKey = yc.AuthKey
		}
		if yc.ClientSecret != "" {
			cfg.ClientSecret = yc.ClientSecret
		}
		if len(yc.AdvertiseTags) > 0 {
			cfg.AdvertiseTags = append([]string(nil), yc.AdvertiseTags...)
		}
		if yc.ControlURL != "" {
			cfg.ControlURL = yc.ControlURL
		}
		if yc.AdminLogin != "" {
			cfg.AdminLogin = strings.ToLower(strings.TrimSpace(yc.AdminLogin))
		}
		if len(yc.ExtraHosts) > 0 {
			cfg.ExtraHosts = append([]string(nil), yc.ExtraHosts...)
		}
		cfg.EnableTLS = yc.EnableTLS
		if yc.HealthInterval != "" {
			d, err := time.ParseDuration(yc.HealthInterval)
			if err != nil {
				return Config{}, fmt.Errorf("invalid health_interval %q: %w", yc.HealthInterval, err)
			}
			cfg.HealthInterval = d
		}
		if yc.ListenDev != "" {
			cfg.ListenDev = yc.ListenDev
		}
	}

	if v := strings.TrimSpace(os.Getenv("TSLINKS_DATA_DIR")); v != "" {
		cfg.DataDir = v
	}
	if v, ok := os.LookupEnv("TSLINKS_NAMESPACES"); ok && strings.TrimSpace(v) != "" {
		cfg.Namespaces = splitCSV(v)
	}
	if v := strings.TrimSpace(os.Getenv("TSLINKS_AUTHKEY")); v != "" {
		cfg.AuthKey = v
	} else if v := strings.TrimSpace(os.Getenv("TS_AUTHKEY")); v != "" {
		cfg.AuthKey = v
	}
	if v := strings.TrimSpace(os.Getenv("TS_CLIENT_SECRET")); v != "" {
		cfg.ClientSecret = v
	}
	if v, ok := os.LookupEnv("TS_ADVERTISE_TAGS"); ok && strings.TrimSpace(v) != "" {
		cfg.AdvertiseTags = splitCSV(v)
	}
	if v := strings.TrimSpace(os.Getenv("TS_CONTROL_URL")); v != "" {
		cfg.ControlURL = v
	}
	if v := strings.TrimSpace(os.Getenv("TSLINKS_ADMIN_LOGIN")); v != "" {
		cfg.AdminLogin = strings.ToLower(v)
	}
	if v, ok := os.LookupEnv("TSLINKS_EXTRA_HOSTS"); ok && strings.TrimSpace(v) != "" {
		cfg.ExtraHosts = splitCSV(v)
	}
	if v, ok := os.LookupEnv("TSLINKS_ENABLE_TLS"); ok && strings.TrimSpace(v) != "" {
		b, err := strconv.ParseBool(strings.TrimSpace(v))
		if err != nil {
			return Config{}, fmt.Errorf("invalid TSLINKS_ENABLE_TLS %q: %w", v, err)
		}
		cfg.EnableTLS = b
	}
	if v, ok := os.LookupEnv("TSLINKS_HEALTH_INTERVAL"); ok && strings.TrimSpace(v) != "" {
		d, err := time.ParseDuration(strings.TrimSpace(v))
		if err != nil {
			return Config{}, fmt.Errorf("invalid TSLINKS_HEALTH_INTERVAL %q: %w", v, err)
		}
		cfg.HealthInterval = d
	}
	if listenDev != "" {
		cfg.ListenDev = listenDev
	}

	if cfg.HealthInterval < 0 {
		return Config{}, fmt.Errorf("health_interval must be >= 0, got %s", cfg.HealthInterval)
	}
	if cfg.HealthInterval > 0 && cfg.HealthInterval < MinHealthInterval {
		cfg.HealthInterval = MinHealthInterval
	}

	dedup := make([]string, 0, len(cfg.Namespaces))
	seen := make(map[string]struct{}, len(cfg.Namespaces))
	for _, ns := range cfg.Namespaces {
		clean, err := slug.ValidateNamespace(strings.TrimSpace(ns))
		if err != nil {
			return Config{}, fmt.Errorf("bootstrap namespace %q: %w", ns, err)
		}
		if _, dup := seen[clean]; dup {
			continue
		}
		seen[clean] = struct{}{}
		dedup = append(dedup, clean)
	}
	cfg.Namespaces = dedup

	return cfg, nil
}

// SupportsDynamicNamespaces reports whether OAuth credentials are present to
// spin up new tsnet namespace nodes dynamically from the UI.
func (c Config) SupportsDynamicNamespaces() bool {
	return c.ClientSecret != ""
}

func splitCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}
