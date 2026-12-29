// Package web holds the dashboard page; it is compiled into the pidesk binary.
package web

import "embed"

//go:embed index.html m.html manifest.json icon.svg icon-192.png icon-512.png css js fonts
var FS embed.FS
