package web

import (
	"embed"
	"html/template"
	"io/fs"
)

//go:embed static/* templates/*.html
var embeddedFS embed.FS

func loadStaticFS() fs.FS {
	sub, err := fs.Sub(embeddedFS, "static")
	if err != nil {
		panic(err)
	}
	return sub
}

func loadTemplates() *template.Template {
	return template.Must(template.ParseFS(embeddedFS, "templates/*.html"))
}
