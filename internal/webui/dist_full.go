//go:build !first

package webui

import "embed"

// The full variant's web build: its launcher, with every part, and the door's page.
//
//go:embed all:dist/full
var dist embed.FS

// built is where in dist the variant's build is.
const built = "dist/full"
