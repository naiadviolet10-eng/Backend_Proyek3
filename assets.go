package main

import (
	"embed"
	"html/template"
	"io/fs"
	"net/http"
)

//go:embed static templates
var embeddedAssets embed.FS

func parseTemplate(nama string, funcs template.FuncMap) (*template.Template, error) {
	t := template.New(nama)
	if funcs != nil {
		t = t.Funcs(funcs)
	}
	return t.ParseFS(embeddedAssets, "templates/"+nama)
}

func staticFileHandler() http.Handler {
	sub, err := fs.Sub(embeddedAssets, "static")
	if err != nil {
		return http.FileServer(http.Dir("static"))
	}
	return http.FileServer(http.FS(sub))
}
