// Package page writes a timeline as a web page that plays it.
package page

import (
	"embed"
	"encoding/json"
	"html/template"
	"io"

	"github.com/sbauer/go-rocket/rocketcast/internal/timeline"
)

//go:embed page.html style.css playback.js field.js renderer.js app.js
var files embed.FS

var page = template.Must(template.ParseFS(files, "page.html"))

// Write writes a page that needs no other files or network access.
func Write(w io.Writer, title string, match *timeline.Timeline) error {
	// Marshal escapes <, > and &, so names cannot end the script element.
	data, err := json.Marshal(match)
	if err != nil {
		return err
	}
	style, err := files.ReadFile("style.css")
	if err != nil {
		return err
	}
	var scripts []template.JS
	for _, name := range []string{"playback.js", "field.js", "renderer.js", "app.js"} {
		script, err := files.ReadFile(name)
		if err != nil {
			return err
		}
		scripts = append(scripts, template.JS(script))
	}
	return page.Execute(w, struct {
		Title    string
		Style    template.CSS
		Timeline template.JS
		Scripts  []template.JS
	}{title, template.CSS(style), template.JS(data), scripts})
}
