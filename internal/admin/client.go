package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"skalet.app/skalet/internal/owner"
)

// said is what goes to the agent when a call fails: the running Skalet's own words, or this server's. Never a raw
// error of the network, the HTTP client or a decoder.
type said struct{ text string }

func (e said) Error() string { return e.text }

// refused is the launcher's refusal that passes on a connection's server's own error (provider), as it gave it; the
// agent hears it as that server's JSON-RPC error.
type refused struct {
	text     string
	provider json.RawMessage
}

func (e refused) Error() string { return e.text }
func (e refused) Unwrap() error { return said{e.text} }

// noSkalet is what an agent hears when no Skalet runs on this computer's data folder.
var noSkalet = said{"No Skalet runs here: install Skalet's service (skalet system install), then try again."}

// launcher is the running Skalet's launcher address, or why there is none.
func (s *Server) launcher(ctx context.Context) (string, error) {
	if s.Find == nil {
		return "", noSkalet
	}
	address, ok := s.Find(ctx)
	if !ok {
		return "", noSkalet
	}
	return address, nil
}

// fetch calls the launcher's API, as the CLI's commands do: body as JSON when there is one, the answer into out (a
// *string takes it as text). A failure is the launcher's own words, or this server's.
func (s *Server) fetch(ctx context.Context, method, path string, body, out any) error {
	address, err := s.launcher(ctx)
	if err != nil {
		return err
	}
	var payload io.Reader = http.NoBody
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return said{"These arguments can't be sent."}
		}
		payload = bytes.NewReader(data)
	}
	ctx, cancel := context.WithTimeout(ctx, callTime)
	defer cancel()
	// address is the launcher of the Skalet on this data folder, on loopback, from the folder's claim.
	request, err := http.NewRequestWithContext(ctx, method, address+path, payload) // #nosec G704 -- loopback only
	if err != nil {
		return said{"This call can't be made."}
	}
	if body != nil {
		request.Header.Set("content-type", "application/json")
	}
	client := s.Owner
	if client == nil {
		client = owner.NewClient("")
	}
	// Every call but health is the owner's; the token goes only to a Skalet that proves it holds its hash.
	response, err := client.Do(request, path != "/api/health")
	if err != nil {
		return said{"The Skalet here didn't answer."}
	}
	defer func() { _ = response.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(response.Body, answerMax))
	if err != nil {
		return said{"The Skalet here didn't answer in full."}
	}
	if response.StatusCode >= 300 {
		var failure struct {
			Error    string          `json:"error"`
			Provider json.RawMessage `json:"providerError"`
		}
		if json.Unmarshal(data, &failure) == nil && failure.Error != "" && len(failure.Provider) > 0 {
			return refused{failure.Error, failure.Provider}
		}
		if json.Unmarshal(data, &failure) == nil && failure.Error != "" {
			return said{failure.Error}
		}
		return said{fmt.Sprintf("The Skalet here refused it (%d).", response.StatusCode)}
	}
	if text, ok := out.(*string); ok {
		*text = string(data)
		return nil
	}
	if out != nil && json.Unmarshal(data, out) != nil {
		return said{"The Skalet here answered in a way this server doesn't read: is it a different version?"}
	}
	return nil
}
