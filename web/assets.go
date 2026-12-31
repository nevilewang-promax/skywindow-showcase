// Package web embeds the phone controls in the SkyWindow executable.
package web

import "embed"

//go:embed samples/*.png index.html control.css control.js budget.html budget.css budget.js icon.svg icon-180.png icon-192.png icon-512.png manifest.webmanifest
var Files embed.FS
