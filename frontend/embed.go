// Package frontend embeds the frontend output rebuilt by make frontend.
// Generated assets are not tracked; use make app or make all before compiling
// the desktop entry directly.
package frontend

import "embed"

//go:embed all:dist
var Dist embed.FS
