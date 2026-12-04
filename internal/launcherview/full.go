//go:build !first

package launcherview

import (
	_ "embed"
	"html/template"
)

//go:embed full.gohtml
var fullSettings string

func init() { template.Must(views.Parse(fullSettings)) }
