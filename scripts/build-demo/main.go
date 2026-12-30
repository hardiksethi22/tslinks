// build-demo renders demo/ directly from internal/web/templates and internal/web/static
// so the GitHub Pages demo cannot drift from the real server UI.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"strings"

	"github.com/hardiksethi22/tslinks/internal/auth"
	"github.com/hardiksethi22/tslinks/internal/store"
)

const demoBanner = `    <div class="demo-banner" role="note">
      <span class="demo-banner-copy">
        <span class="demo-dot" aria-hidden="true"></span>
        <span><strong>Interactive Demo</strong> — rendered from the real <code>tslinks</code> templates &amp; assets with mocked <code>fetch()</code> (<code>localStorage</code>).</span>
      </span>
      <button type="button" class="demo-banner-btn" id="btn-reset-demo">Reset demo</button>
    </div>
`

func main() {
	checkOnly := flag.Bool("check", false, "verify demo/ matches generated output without writing files")
	flag.Parse()

	files, err := generate()
	if err != nil {
		fmt.Fprintf(os.Stderr, "build-demo: %v\n", err)
		os.Exit(1)
	}

	var stale []string
	for rel, want := range files {
		if *checkOnly {
			got, err := os.ReadFile(rel)
			if err != nil || !bytes.Equal(got, want) {
				stale = append(stale, rel)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(rel), 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "mkdir %s: %v\n", rel, err)
			os.Exit(1)
		}
		if err := os.WriteFile(rel, want, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "write %s: %v\n", rel, err)
			os.Exit(1)
		}
	}

	if len(stale) > 0 {
		fmt.Fprintf(os.Stderr, "demo/ is out of date (%s); run: go run ./scripts/build-demo\n", strings.Join(stale, ", "))
		os.Exit(1)
	}
	if *checkOnly {
		fmt.Println("OK: demo/ matches internal/web templates and static assets")
	}
}

func generate() (map[string][]byte, error) {
	tmpl, err := template.ParseFS(os.DirFS("internal/web/templates"), "*.html")
	if err != nil {
		return nil, fmt.Errorf("parse templates: %w", err)
	}

	type switchItem struct {
		Slug        string
		DisplayName string
		URL         string
		Active      bool
	}
	caller := auth.Identity{Login: "alice@example.com", DisplayName: "Alice", IsAdmin: true}

	var dashBuf bytes.Buffer
	err = tmpl.ExecuteTemplate(&dashBuf, "dashboard.html", struct {
		Namespace     store.Namespace
		Namespaces    []switchItem
		Caller        auth.Identity
		CanEdit       bool
		CanAdmin      bool
		LinkCount     int
		DevMode       bool
		BootstrapJSON template.JS
	}{
		Namespace: store.Namespace{Slug: "homelab", DisplayName: "Homelab", ShowHealthDots: true},
		Namespaces: []switchItem{
			{Slug: "homelab", DisplayName: "Homelab", URL: "./index.html?ns=homelab", Active: true},
			{Slug: "personal", DisplayName: "Personal", URL: "./index.html?ns=personal", Active: false},
		},
		Caller:        caller,
		CanEdit:       true,
		CanAdmin:      true,
		LinkCount:     0,
		DevMode:       false,
		BootstrapJSON: template.JS("{}"),
	})
	if err != nil {
		return nil, fmt.Errorf("render dashboard: %w", err)
	}

	var adminBuf bytes.Buffer
	err = tmpl.ExecuteTemplate(&adminBuf, "admin.html", struct {
		CurrentNamespace string
		Caller           auth.Identity
		IsGlobalAdmin    bool
		BootstrapJSON    template.JS
	}{
		CurrentNamespace: "homelab",
		Caller:           caller,
		IsGlobalAdmin:    true,
		BootstrapJSON:    template.JS("{}"),
	})
	if err != nil {
		return nil, fmt.Errorf("render admin: %w", err)
	}

	dashHTML := adaptHTML(dashBuf.String(), "dashboard", "./app.js")
	adminHTML := adaptHTML(adminBuf.String(), "admin", "./admin.js")

	appCSS, err := os.ReadFile("internal/web/static/app.css")
	if err != nil {
		return nil, err
	}
	bannerCSS, err := os.ReadFile("demo/demo-banner.css")
	if err != nil {
		return nil, err
	}
	appJS, err := os.ReadFile("internal/web/static/app.js")
	if err != nil {
		return nil, err
	}
	adminJS, err := os.ReadFile("internal/web/static/admin.js")
	if err != nil {
		return nil, err
	}

	combinedCSS := append(bytes.Clone(appCSS), '\n')
	combinedCSS = append(combinedCSS, bannerCSS...)

	return map[string][]byte{
		"demo/index.html": []byte(dashHTML),
		"demo/admin.html": []byte(adminHTML),
		"demo/app.css":    combinedCSS,
		"demo/app.js":     appJS,
		"demo/admin.js":   adminJS,
	}, nil
}

func adaptHTML(raw, page, scriptSrc string) string {
	out := strings.ReplaceAll(raw, `href="/.static/app.css"`, `href="./app.css"`)
	out = strings.ReplaceAll(out, `src="/.static/app.js"`, `src="./app.js"`)
	out = strings.ReplaceAll(out, `src="/.static/admin.js"`, `src="./admin.js"`)
	out = strings.ReplaceAll(out, `href="/.admin"`, `href="./admin.html"`)
	out = strings.ReplaceAll(out, `href="/"`, `href="./index.html"`)
	out = strings.Replace(out, "<body>", fmt.Sprintf(`<body data-demo-page="%s">`, page), 1)
	out = strings.Replace(out, `<div class="shell">`, "<div class=\"shell\">\n"+demoBanner, 1)
	out = strings.Replace(out, fmt.Sprintf(`<script src="%s"></script>`, scriptSrc),
		fmt.Sprintf("<script src=\"./mock-fetch.js\"></script>\n  <script src=\"%s\"></script>", scriptSrc), 1)
	return out
}
