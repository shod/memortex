// Package web holds the static files and HTML templates of the panel.
// They are part of the memortex-panel program through embed (research R1).
package web

import "embed"

// Files contains the html/template files (templates) and the static files
// (htmx and the panel scripts and styles).
//
//go:embed templates static
var Files embed.FS
