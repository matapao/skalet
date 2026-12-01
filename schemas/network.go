//go:build !first

package schemas

import (
	"embed"
	"io/fs"
)

// The network part's contracts: its settings (network), its field in the settings' update, and the door in the
// start-up line. Only a build that carries the part has them.
//
//go:embed network/*.json
var network embed.FS

func init() {
	folder, err := fs.Sub(network, "network")
	if err != nil {
		panic(err) // the folder is embedded above
	}
	Add(folder)
}
