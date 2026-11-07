// Package frontend embeds the frontend build output (dist/).
// The frontend project (React + TypeScript + Vite) will be initialized in this
// directory and build into dist/.
package frontend

import "embed"

//go:embed all:dist
var Dist embed.FS
