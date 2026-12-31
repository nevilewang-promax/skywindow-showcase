// Package design bundles the Kindle illustrations with the server.
package design

import "embed"

//go:embed aircraft-*/*.png aircraft-related.json airlines/mono airlines/related.json weather/*.png cities/*.png
var Assets embed.FS
