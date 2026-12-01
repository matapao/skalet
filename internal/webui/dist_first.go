//go:build first

package webui

import "embed"

// The first variant's web build: its launcher, with no part beyond Skalet's own.
//
//go:embed all:dist/first
var dist embed.FS

// built is where in dist the variant's build is.
const built = "dist/first"
