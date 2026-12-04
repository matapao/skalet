package apps

import (
	"crypto/rand"
	"encoding/base64"
	"path/filepath"
	"sync"

	"skalet.app/skalet/internal/front"
	"skalet.app/skalet/internal/manifest"
)

// App is one installed app.
type App struct {
	m        *Manager
	Manifest *manifest.Manifest
	Dir      string         // the installed version's folder
	Ports    map[string]int // each listener's front port
	frameID  string

	browserStateMu sync.Mutex
	mu             sync.Mutex
	fronts         map[string]*front.Front
	frontErr       string // why a front couldn't open: its port is taken
}

// ID is the app's id.
func (a *App) ID() string { return a.Manifest.ID }

// Static is the folder the app's files are in (front.Target).
func (a *App) Static() string {
	return filepath.Join(a.Dir, filepath.FromSlash(a.Manifest.Run.Static.Root))
}

// FrameScope binds a browser handoff to this installed instance and listener.
func (a *App) FrameScope(listener string) string { return a.frameID + "_" + listener }

func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
