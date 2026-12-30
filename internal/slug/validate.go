// Package slug validates namespace DNS labels, short link paths, and target URLs.
package slug

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

var (
	// ErrInvalidNamespace indicates a namespace slug violates RFC-1123 label rules.
	ErrInvalidNamespace = errors.New("invalid namespace slug")
	// ErrReservedNamespace indicates a namespace slug uses a reserved name.
	ErrReservedNamespace = errors.New("reserved namespace slug")
	// ErrInvalidShortPath indicates a short link path is empty or malformed.
	ErrInvalidShortPath = errors.New("invalid short path")
	// ErrReservedShortPath indicates a short link path conflicts with internal routes.
	ErrReservedShortPath = errors.New("reserved short path")
	// ErrInvalidTargetURL indicates a target URL is missing, malformed, or uses a disallowed scheme.
	ErrInvalidTargetURL = errors.New("invalid target URL")
)

var reservedNamespaces = map[string]struct{}{
	"admin":      {},
	"api":        {},
	"assets":     {},
	"healthz":    {},
	"localhost":  {},
	"magicdns":   {},
	"static":     {},
	"tailscale":  {},
	"tslinks":    {},
	"well-known": {},
}

var reservedPrefixes = []string{
	".admin",
	".api",
	".healthz",
	".static",
	".well-known",
}

// ValidateNamespace checks that s is a strict lowercase RFC-1123 single DNS label
// (1-63 chars, [a-z0-9-], no leading or trailing hyphen) and not reserved.
func ValidateNamespace(s string) (string, error) {
	if s == "" || len(s) > 63 {
		return "", fmt.Errorf("%w: must be 1-63 characters", ErrInvalidNamespace)
	}
	if s[0] == '-' || s[len(s)-1] == '-' {
		return "", fmt.Errorf("%w: cannot start or end with a hyphen", ErrInvalidNamespace)
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		if !isLower && !isDigit && c != '-' {
			return "", fmt.Errorf("%w: must contain only lowercase letters, digits, and hyphens", ErrInvalidNamespace)
		}
	}
	if _, reserved := reservedNamespaces[s]; reserved {
		return "", fmt.Errorf("%w: %q", ErrReservedNamespace, s)
	}
	return s, nil
}

// NormalizeShortPath normalizes a short link path (trim slashes, lowercase) and
// rejects empty paths, control characters, traversal segments, and internal prefixes.
func NormalizeShortPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.Trim(trimmed, "/")
	if trimmed == "" {
		return "", fmt.Errorf("%w: cannot be empty", ErrInvalidShortPath)
	}
	normalized := strings.ToLower(trimmed)
	if len(normalized) > 256 {
		return "", fmt.Errorf("%w: exceeds 256 characters", ErrInvalidShortPath)
	}
	if strings.ContainsAny(normalized, " \t\r\n?#\\") {
		return "", fmt.Errorf("%w: contains disallowed characters", ErrInvalidShortPath)
	}
	for _, r := range normalized {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("%w: contains control character", ErrInvalidShortPath)
		}
	}
	segments := strings.Split(normalized, "/")
	for _, seg := range segments {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("%w: invalid path segment %q", ErrInvalidShortPath, seg)
		}
	}
	first := segments[0]
	for _, prefix := range reservedPrefixes {
		if first == prefix {
			return "", fmt.Errorf("%w: prefix %q is reserved", ErrReservedShortPath, prefix)
		}
	}
	return normalized, nil
}

// ValidateTargetURL parses raw and ensures it is an absolute http or https URL
// with a non-empty host and no control characters.
func ValidateTargetURL(raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: cannot be empty", ErrInvalidTargetURL)
	}
	for _, r := range trimmed {
		if r < 0x20 || r == 0x7f {
			return nil, fmt.Errorf("%w: contains control character", ErrInvalidTargetURL)
		}
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidTargetURL, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("%w: scheme %q is not allowed (only http and https)", ErrInvalidTargetURL, u.Scheme)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("%w: missing host", ErrInvalidTargetURL)
	}
	u.Scheme = scheme
	return u, nil
}
