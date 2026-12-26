// Package web holds the interface and the Samsung app that the program serves.
package web

import "embed"

//go:embed all:ui all:join all:apk
var Files embed.FS
