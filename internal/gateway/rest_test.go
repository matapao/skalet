package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRESTDiscoveryAndDispatch(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer fixture" {
			t.Error("missing credentials or wrong method")
		}
		w.WriteHeader(422)
		_, _ = w.Write([]byte("provider reply"))
	}))
	defer srv.Close()
	req := Request{Kind: "rest", URL: srv.URL, Bearer: "fixture", Action: "discover"}
	b, err := REST(t.Context(), req)
	var c Catalog
	if err != nil || json.Unmarshal(b, &c) != nil || !c.valid() || calls.Load() != 0 {
		t.Fatalf("discovery: %s, %v", b, err)
	}
	req.Action, req.Tool, req.Arguments = "call", "post", json.RawMessage(`{"n":1}`)
	if _, err = REST(t.Context(), req); err == nil || calls.Load() != 0 {
		t.Fatal("dispatched an unapproved catalog")
	}
	req.Fingerprint = c.Fingerprint
	b, err = REST(t.Context(), req)
	if err != nil || calls.Load() != 1 || !strings.Contains(string(b), `"isError":true`) || !strings.Contains(string(b), "provider reply") {
		t.Fatal(string(b), err)
	}
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, srv.URL, http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	req.URL = redirect.URL
	if _, err = REST(t.Context(), req); err == nil || calls.Load() != 1 {
		t.Fatal("followed a redirect")
	}
}
