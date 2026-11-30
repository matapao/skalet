package server

import "errors"

// ErrRestart ends Run once the owner asked Skalet to start again (POST /api/owner/restart), after everything stopped
// as on a signal and the data folder's claim was released: serve then starts Skalet again from its own program, which
// the owner's desktop app may have just replaced with a newer one.
var ErrRestart = errors.New("skalet starts again from its program")

// Restart asks Run to end with ErrRestart. Asked twice before it does, it ends once.
func (s *Server) Restart() {
	select {
	case s.restart <- struct{}{}:
	default:
	}
}
