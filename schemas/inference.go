//go:build !first

package schemas

import (
	"embed"
	"io/fs"
)

// The inference part's contracts: its endpoints, their updates, and which of their models each app's runtimes may use.
// Only a build that carries the part has them.
//
//go:embed inference/*.json
var inference embed.FS

func init() {
	folder, err := fs.Sub(inference, "inference")
	if err != nil {
		panic(err) // the folder is embedded above
	}
	Add(folder)
}
