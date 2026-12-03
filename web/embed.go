// Package web embeds the built frontend in the host binary.
package web

import (
	"embed"
	"io/fs"
)

//go:embed dist
var embedded embed.FS

var Dist, _ = fs.Sub(embedded, "dist")
