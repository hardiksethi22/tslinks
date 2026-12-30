// Package proxy validates and joins short-link target URLs.
package proxy

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/hardiksethi22/tslinks/internal/slug"
)

// JoinTargetURL appends rest to targetURL cleanly without escaping the scheme/host.
func JoinTargetURL(targetURL, rest string) (*url.URL, error) {
	target, err := slug.ValidateTargetURL(targetURL)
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
