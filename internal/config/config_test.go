package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/hardiksethi22/tslinks/internal/slug"
)

var configEnvKeys = []string{
	"TSLINKS_CONFIG",
	"TSLINKS_DATA_DIR",
	"TSLINKS_NAMESPACES",
	"TSLINKS_AUTHKEY",
	"TS_AUTHKEY",
	"TS_CLIENT_SECRET",
	"TS_ADVERTISE_TAGS",
	"TS_CONTROL_URL",
	"TSLINKS_ADMIN_LOGIN",
	"TSLINKS_EXTRA_HOSTS",
	"TSLINKS_ENABLE_TLS",
	"TSLINKS_HEALTH_INTERVAL",
}

func clearConfigEnv(t *testing.T) {
	t.Helper()
	for _, key := range configEnvKeys {
		t.Setenv(key, "")
	}
}

func TestLoadDefaults(t *testing.T) {
	clearConfigEnv(t)

	cfg, err := Load("", "")
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}
	if cfg.DataDir != DefaultDataDir {
		t.Errorf("DataDir = %q, want %q", cfg.DataDir, DefaultDataDir)
	}
	if cfg.HealthInterval != DefaultHealthInterval {
		t.Errorf("HealthInterval = %s, want %s", cfg.HealthInterval, DefaultHealthInterval)
	}
	if cfg.EnableTLS {
		t.Errorf("EnableTLS = true, want false")
	}
	if len(cfg.Namespaces) != 0 {
		t.Errorf("Namespaces = %v, want empty", cfg.Namespaces)
	}
	if cfg.SupportsDynamicNamespaces() {
		t.Errorf("SupportsDynamicNamespaces() = true, want false")
	}
}

func TestLoadYAML(t *testing.T) {
	clearConfigEnv(t)

	yamlContent := `
data_dir: /var/lib/tslinks
namespaces:
  - homelab
  - personal
auth_key: tskey-yaml-123
client_secret: tskey-client-yaml
advertise_tags:
  - tag:tslinks
  - tag:homelab
control_url: https://control.example.com
admin_login: "  Alice@Example.COM "
extra_hosts:
  - lab.example.internal
  - 10.0.0.5
enable_tls: true
health_interval: 2m
listen_dev: 127.0.0.1:9000
`
	path := filepath.Join(t.TempDir(), "tslinks.yaml")
	if err := os.WriteFile(path, []byte(yamlContent), 0o600); err != nil {
		t.Fatalf("write yaml: %v", err)
	}

	cfg, err := Load(path, "")
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}
	if cfg.DataDir != "/var/lib/tslinks" {
		t.Errorf("DataDir = %q, want /var/lib/tslinks", cfg.DataDir)
	}
	if !reflect.DeepEqual(cfg.Namespaces, []string{"homelab", "personal"}) {
		t.Errorf("Namespaces = %v, want [homelab personal]", cfg.Namespaces)
	}
	if cfg.AuthKey != "tskey-yaml-123" {
		t.Errorf("AuthKey = %q, want tskey-yaml-123", cfg.AuthKey)
	}
	if cfg.ClientSecret != "tskey-client-yaml" {
		t.Errorf("ClientSecret = %q, want tskey-client-yaml", cfg.ClientSecret)
	}
	if !cfg.SupportsDynamicNamespaces() {
		t.Errorf("SupportsDynamicNamespaces() = false, want true")
	}
	if !reflect.DeepEqual(cfg.AdvertiseTags, []string{"tag:tslinks", "tag:homelab"}) {
		t.Errorf("AdvertiseTags = %v, want [tag:tslinks tag:homelab]", cfg.AdvertiseTags)
	}
	if cfg.ControlURL != "https://control.example.com" {
		t.Errorf("ControlURL = %q, want https://control.example.com", cfg.ControlURL)
	}
	if cfg.AdminLogin != "alice@example.com" {
		t.Errorf("AdminLogin = %q, want alice@example.com", cfg.AdminLogin)
	}
	if !reflect.DeepEqual(cfg.ExtraHosts, []string{"lab.example.internal", "10.0.0.5"}) {
		t.Errorf("ExtraHosts = %v, want [lab.example.internal 10.0.0.5]", cfg.ExtraHosts)
	}
	if !cfg.EnableTLS {
		t.Errorf("EnableTLS = false, want true")
	}
	if cfg.HealthInterval != 2*time.Minute {
		t.Errorf("HealthInterval = %s, want 2m0s", cfg.HealthInterval)
	}
	if cfg.ListenDev != "127.0.0.1:9000" {
		t.Errorf("ListenDev = %q, want 127.0.0.1:9000", cfg.ListenDev)
	}

	// TSLINKS_CONFIG fallback when yamlPath argument is empty.
	t.Setenv("TSLINKS_CONFIG", path)
	fromEnv, err := Load("", "127.0.0.1:8081")
	if err != nil {
		t.Fatalf("Load via TSLINKS_CONFIG unexpected error: %v", err)
	}
	if fromEnv.ListenDev != "127.0.0.1:8081" {
		t.Errorf("ListenDev = %q, want flag override 127.0.0.1:8081", fromEnv.ListenDev)
	}
}

func TestLoadEnvOverridePrecedence(t *testing.T) {
	clearConfigEnv(t)

	yamlContent := `
data_dir: /yaml/data
namespaces:
  - from-yaml
auth_key: from-yaml
enable_tls: true
health_interval: 45s
`
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(yamlContent), 0o600); err != nil {
		t.Fatalf("write yaml: %v", err)
	}

	t.Run("TS_AUTHKEY overrides YAML auth_key", func(t *testing.T) {
		clearConfigEnv(t)
		t.Setenv("TS_AUTHKEY", "from-ts-env")
		cfg, err := Load(path, "")
		if err != nil {
			t.Fatalf("Load() error: %v", err)
		}
		if cfg.AuthKey != "from-ts-env" {
			t.Errorf("AuthKey = %q, want from-ts-env", cfg.AuthKey)
		}
	})

	t.Run("TSLINKS_AUTHKEY overrides TS_AUTHKEY and YAML", func(t *testing.T) {
		clearConfigEnv(t)
		t.Setenv("TS_AUTHKEY", "from-ts-env")
		t.Setenv("TSLINKS_AUTHKEY", "from-tslinks-env")
		cfg, err := Load(path, "")
		if err != nil {
			t.Fatalf("Load() error: %v", err)
		}
		if cfg.AuthKey != "from-tslinks-env" {
			t.Errorf("AuthKey = %q, want from-tslinks-env", cfg.AuthKey)
		}
	})

	t.Run("env overrides namespaces, enable_tls, health_interval, and data_dir", func(t *testing.T) {
		clearConfigEnv(t)
		t.Setenv("TSLINKS_DATA_DIR", "/env/data")
		t.Setenv("TSLINKS_NAMESPACES", " env-one , , env-two ")
		t.Setenv("TSLINKS_ENABLE_TLS", "false")
		t.Setenv("TSLINKS_HEALTH_INTERVAL", "90s")
		t.Setenv("TS_CLIENT_SECRET", "secret-env")
		t.Setenv("TS_ADVERTISE_TAGS", "tag:a, tag:b")
		t.Setenv("TS_CONTROL_URL", "https://ctrl.env")
		t.Setenv("TSLINKS_ADMIN_LOGIN", "BOB@EXAMPLE.COM")
		t.Setenv("TSLINKS_EXTRA_HOSTS", " alt.internal , 100.64.0.9 ")

		cfg, err := Load(path, "")
		if err != nil {
			t.Fatalf("Load() error: %v", err)
		}
		if cfg.DataDir != "/env/data" {
			t.Errorf("DataDir = %q, want /env/data", cfg.DataDir)
		}
		if !reflect.DeepEqual(cfg.Namespaces, []string{"env-one", "env-two"}) {
			t.Errorf("Namespaces = %v, want [env-one env-two]", cfg.Namespaces)
		}
		if cfg.EnableTLS {
			t.Errorf("EnableTLS = true, want false")
		}
		if cfg.HealthInterval != 90*time.Second {
			t.Errorf("HealthInterval = %s, want 90s", cfg.HealthInterval)
		}
		if cfg.ClientSecret != "secret-env" || !cfg.SupportsDynamicNamespaces() {
			t.Errorf("ClientSecret = %q, SupportsDynamicNamespaces = %v", cfg.ClientSecret, cfg.SupportsDynamicNamespaces())
		}
		if !reflect.DeepEqual(cfg.AdvertiseTags, []string{"tag:a", "tag:b"}) {
			t.Errorf("AdvertiseTags = %v, want [tag:a tag:b]", cfg.AdvertiseTags)
		}
		if cfg.ControlURL != "https://ctrl.env" {
			t.Errorf("ControlURL = %q, want https://ctrl.env", cfg.ControlURL)
		}
		if cfg.AdminLogin != "bob@example.com" {
			t.Errorf("AdminLogin = %q, want bob@example.com", cfg.AdminLogin)
		}
		if !reflect.DeepEqual(cfg.ExtraHosts, []string{"alt.internal", "100.64.0.9"}) {
			t.Errorf("ExtraHosts = %v, want [alt.internal 100.64.0.9]", cfg.ExtraHosts)
		}
	})

	t.Run("invalid TSLINKS_ENABLE_TLS errors", func(t *testing.T) {
		clearConfigEnv(t)
		t.Setenv("TSLINKS_ENABLE_TLS", "notabool")
		if _, err := Load("", ""); err == nil {
			t.Fatal("expected error for invalid TSLINKS_ENABLE_TLS")
		}
	})

	t.Run("invalid TSLINKS_HEALTH_INTERVAL errors", func(t *testing.T) {
		clearConfigEnv(t)
		t.Setenv("TSLINKS_HEALTH_INTERVAL", "soon")
		if _, err := Load("", ""); err == nil {
			t.Fatal("expected error for invalid TSLINKS_HEALTH_INTERVAL")
		}
	})
}

func TestLoadHealthIntervalClampingAndValidation(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		want    time.Duration
		wantErr bool
	}{
		{name: "zero disables probing", raw: "0", want: 0},
		{name: "0s disables probing", raw: "0s", want: 0},
		{name: "1s clamps to 15s", raw: "1s", want: MinHealthInterval},
		{name: "14s clamps to 15s", raw: "14s", want: MinHealthInterval},
		{name: "15s stays 15s", raw: "15s", want: 15 * time.Second},
		{name: "2m stays 2m", raw: "2m", want: 2 * time.Minute},
		{name: "negative errors", raw: "-5s", wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearConfigEnv(t)
			t.Setenv("TSLINKS_HEALTH_INTERVAL", tc.raw)
			cfg, err := Load("", "")
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for health_interval=%q", tc.raw)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for health_interval=%q: %v", tc.raw, err)
			}
			if cfg.HealthInterval != tc.want {
				t.Errorf("HealthInterval = %s, want %s", cfg.HealthInterval, tc.want)
			}
		})
	}
}

func TestLoadNamespaceValidationAndDeduplication(t *testing.T) {
	t.Run("deduplicates preserving order", func(t *testing.T) {
		clearConfigEnv(t)
		t.Setenv("TSLINKS_NAMESPACES", "homelab, personal, homelab, team-1, personal")
		cfg, err := Load("", "")
		if err != nil {
			t.Fatalf("Load() unexpected error: %v", err)
		}
		want := []string{"homelab", "personal", "team-1"}
		if !reflect.DeepEqual(cfg.Namespaces, want) {
			t.Errorf("Namespaces = %v, want %v", cfg.Namespaces, want)
		}
	})

	invalidCases := []struct {
		name string
		raw  string
		want error
	}{
		{name: "uppercase", raw: "HomeLab", want: slug.ErrInvalidNamespace},
		{name: "dot", raw: "my.lab", want: slug.ErrInvalidNamespace},
		{name: "leading hyphen", raw: "-lab", want: slug.ErrInvalidNamespace},
		{name: "reserved admin", raw: "admin", want: slug.ErrReservedNamespace},
		{name: "reserved tslinks", raw: "tslinks", want: slug.ErrReservedNamespace},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			clearConfigEnv(t)
			t.Setenv("TSLINKS_NAMESPACES", tc.raw)
			_, err := Load("", "")
			if !errors.Is(err, tc.want) {
				t.Fatalf("Load() err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestLoadYAMLErrors(t *testing.T) {
	clearConfigEnv(t)

	if _, err := Load(filepath.Join(t.TempDir(), "missing.yaml"), ""); err == nil {
		t.Fatal("expected error for missing YAML file")
	}

	badYAML := filepath.Join(t.TempDir(), "bad.yaml")
	if err := os.WriteFile(badYAML, []byte("namespaces: [unclosed"), 0o600); err != nil {
		t.Fatalf("write bad yaml: %v", err)
	}
	if _, err := Load(badYAML, ""); err == nil {
		t.Fatal("expected error for invalid YAML syntax")
	}

	badDur := filepath.Join(t.TempDir(), "bad-dur.yaml")
	if err := os.WriteFile(badDur, []byte("health_interval: nope\n"), 0o600); err != nil {
		t.Fatalf("write bad duration yaml: %v", err)
	}
	if _, err := Load(badDur, ""); err == nil {
		t.Fatal("expected error for invalid YAML health_interval")
	}
}
