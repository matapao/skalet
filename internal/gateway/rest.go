package gateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"time"

	"skalet.app/skalet/internal/appdoor"
)

// Keep the canonical ordering used by existing saved REST connector grants.
const restTools = `[{"description":"Send JSON to the configured endpoint.","inputSchema":{"additionalProperties":true,"type":"object"},"name":"post"}]`

var restHTTP = &http.Client{
	Transport:     reach{},
	Timeout:       60 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// REST serves the single-tool HTTP transport directly from the gateway.
func REST(ctx context.Context, req Request) (json.RawMessage, error) {
	if err := validate(Definition{ID: "rest", Kind: req.Kind, URL: req.URL}, req.Bearer); err != nil || req.Kind != "rest" {
		return nil, ErrUnavailable
	}
	hash := sha256.Sum256([]byte(restTools))
	fingerprint := hex.EncodeToString(hash[:])
	if req.Action == "discover" {
		return json.Marshal(map[string]any{"tools": json.RawMessage(restTools), "fingerprint": fingerprint})
	}
	data := bytes.TrimSpace(req.Arguments)
	if req.Action != "call" || req.Fingerprint != fingerprint || req.Tool != "post" || len(data) == 0 || data[0] != '{' || !json.Valid(data) {
		return nil, ErrChanged
	}
	call, err := http.NewRequestWithContext(ctx, http.MethodPost, req.URL, bytes.NewReader(data))
	if err != nil {
		return nil, ErrUnavailable
	}
	call.Header.Set("Content-Type", "application/json")
	if req.Bearer != "" {
		call.Header.Set("Authorization", "Bearer "+req.Bearer)
	}
	reply, err := restHTTP.Do(call) // #nosec G704 -- fixed owner-configured endpoint, redirects refused
	if err != nil {
		return nil, ErrUnavailable
	}
	defer func() { _ = reply.Body.Close() }()
	if reply.StatusCode >= 300 && reply.StatusCode < 400 {
		return nil, ErrUnavailable
	}
	body, err := appdoor.ReadPacket(reply.Body)
	if err != nil {
		return nil, ErrNoReply
	}
	return json.Marshal(map[string]any{"isError": reply.StatusCode < 200 || reply.StatusCode >= 300, "content": []map[string]string{{"type": "text", "text": string(body)}}})
}
