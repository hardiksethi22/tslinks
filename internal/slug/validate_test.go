package slug

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateNamespace(t *testing.T) {
	valid := []string{"homelab", "personal", "a", "team-ops-1", strings.Repeat("a", 63)}
	for _, s := range valid {
		got, err := ValidateNamespace(s)
		if err != nil {
			t.Errorf("ValidateNamespace(%q) unexpected error: %v", s, err)
		}
		if got != s {
			t.Errorf("ValidateNamespace(%q) = %q, want %q", s, got, s)
		}
	}

	invalid := []struct {
		input string
		want  error
	}{
		{"", ErrInvalidNamespace},
		{"-lead", ErrInvalidNamespace},
		{"trail-", ErrInvalidNamespace},
		{"Upper", ErrInvalidNamespace},
		{"has.dot", ErrInvalidNamespace},
		{"has_under", ErrInvalidNamespace},
		{"has space", ErrInvalidNamespace},
		{strings.Repeat("a", 64), ErrInvalidNamespace},
		{"admin", ErrReservedNamespace},
		{"api", ErrReservedNamespace},
		{"localhost", ErrReservedNamespace},
		{"tslinks", ErrReservedNamespace},
		{"healthz", ErrReservedNamespace},
		{"tailscale", ErrReservedNamespace},
		{"magicdns", ErrReservedNamespace},
	}
	for _, tc := range invalid {
		_, err := ValidateNamespace(tc.input)
		if !errors.Is(err, tc.want) {
			t.Errorf("ValidateNamespace(%q) err = %v, want %v", tc.input, err, tc.want)
		}
	}
}

func TestNormalizeShortPath(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"Grafana", "grafana"},
		{"/docs/API/", "docs/api"},
		{"  team/wiki  ", "team/wiki"},
	}
	for _, tc := range cases {
		got, err := NormalizeShortPath(tc.in)
		if err != nil {
			t.Errorf("NormalizeShortPath(%q) unexpected error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Errorf("NormalizeShortPath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	bad := []struct {
		in   string
		want error
	}{
		{"", ErrInvalidShortPath},
		{"///", ErrInvalidShortPath},
		{"a/../b", ErrInvalidShortPath},
		{"a//b", ErrInvalidShortPath},
		{"a?b=1", ErrInvalidShortPath},
		{"a#frag", ErrInvalidShortPath},
		{"a b", ErrInvalidShortPath},
		{"/.admin", ErrReservedShortPath},
		{".api/links", ErrReservedShortPath},
		{".healthz", ErrReservedShortPath},
		{".well-known/acme", ErrReservedShortPath},
	}
	for _, tc := range bad {
		_, err := NormalizeShortPath(tc.in)
		if !errors.Is(err, tc.want) {
			t.Errorf("NormalizeShortPath(%q) err = %v, want %v", tc.in, err, tc.want)
		}
	}
}

func TestValidateTargetURL(t *testing.T) {
	good := []string{
		"http://100.64.0.10:3000",
		"https://grafana.homelab.ts.net/d/abc?orgId=1",
		"HTTP://example.com",
	}
	for _, raw := range good {
		u, err := ValidateTargetURL(raw)
		if err != nil {
			t.Errorf("ValidateTargetURL(%q) unexpected error: %v", raw, err)
			continue
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			t.Errorf("ValidateTargetURL(%q) scheme = %q", raw, u.Scheme)
		}
	}

	bad := []string{
		"",
		"javascript:alert(1)",
		"JAVASCRIPT:alert(1)",
		"data:text/html,<script>alert(1)</script>",
		"vbscript:msgbox(1)",
		"file:///etc/passwd",
		"ftp://example.com/file",
		"https://",
		"not-a-url",
		"https://example.com/\nfoo",
	}
	for _, raw := range bad {
		if _, err := ValidateTargetURL(raw); !errors.Is(err, ErrInvalidTargetURL) {
			t.Errorf("ValidateTargetURL(%q) err = %v, want ErrInvalidTargetURL", raw, err)
		}
	}
}
