package slug

import (
	"fmt"
	"net/url"
	"strings"
)

// JoinTargetURL appends rest to targetURL cleanly without escaping the scheme/host
// or allowing ".." path traversal segments.
func JoinTargetURL(targetURL, rest string) (*url.URL, error) {
	target, err := ValidateTargetURL(targetURL)
	if err != nil {
		return nil, err
	}
	cleanRest := strings.TrimLeft(rest, "/")
	if cleanRest != "" {
		for _, seg := range strings.Split(cleanRest, "/") {
			if seg == ".." {
				return nil, fmt.Errorf("invalid path traversal segment")
			}
		}
		target.Path = singleJoiningSlash(target.Path, cleanRest)
		target.RawPath = ""
	}
	return target, nil
}

func singleJoiningSlash(a, b string) string {
	aslash := strings.HasSuffix(a, "/")
	bslash := strings.HasPrefix(b, "/")
	switch {
	case aslash && bslash:
		return a + b[1:]
	case !aslash && !bslash:
		if a == "" {
			return "/" + b
		}
		return a + "/" + b
	default:
		return a + b
	}
}
