package gateway

import "regexp"

// What a connection's page sees of a sign-in in the browser: whether one waits, from when it begins until its token
// is in, and why the last one ended without a token, the provider's refusal, Skalet's failure or its time running out.
// Kept while Skalet runs: a sign-in that waited when it stopped is gone, as is the provider's state for it.

// oauthError is an OAuth error code as RFC 6749 gives it (access_denied, …), which a sign-in's end names.
var oauthError = regexp.MustCompile(`^[a-z_]{1,64}$`)

// signingIn says whether a sign-in for id waits or finishes, and why its last one ended. The caller holds s.mu.
func (s *Store) signingIn(id string) (bool, string) {
	for _, p := range s.signIns {
		if p.id == id {
			return true, ""
		}
	}
	return s.finishing[id], s.signInEnds[id]
}

// signInEnded ends the sign-in for id that finished: with a token for "", or for why.
func (s *Store) signInEnded(id, why string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.finishing, id)
	if why == "" {
		delete(s.signInEnds, id)
		return
	}
	s.signInEnds[id] = why
}

// providerRefusal is why a sign-in the provider sent back without a code ended: its error code, when it gave one.
func providerRefusal(code string) string {
	if oauthError.MatchString(code) {
		return "The provider ended the sign-in: " + code + "."
	}
	return "The sign-in was not completed."
}
