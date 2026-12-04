package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestDefaultsThenUpdatesThenReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "settings.json")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := store.Get(); got.Name == "" || got.Version != 2 || !got.Suggestions.For("") || !got.Suggestions.For("notes") {
		t.Fatalf("%+v", got)
	}
	for _, update := range []string{`{"name":"skalet-box"}`, `{"suggestions":{"skalet":false}}`,
		`{"suggestions":{"app":"notes","on":false}}`, `{"suggestions":{"app":"notes","on":false}}`,
		`{"suggestions":{"app":"chess","on":false}}`, `{"suggestions":{"app":"chess","on":true}}`} {
		if _, _, err := store.Apply([]byte(update)); err != nil {
			t.Fatal(update, err)
		}
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got := reopened.Get()
	if got.Name != "skalet-box" || got.Suggestions.For("") || got.Suggestions.For("notes") || !got.Suggestions.For("chess") ||
		!slices.Equal(got.Suggestions.Off, []string{"notes"}) {
		t.Fatalf("%+v", got)
	}
	if err := reopened.Forget("notes"); err != nil || !reopened.Get().Suggestions.For("notes") {
		t.Fatal("a removed app's choice stayed:", err, reopened.Get())
	}
}

func TestUpdatesAreValidated(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`{}`, `{"name":"Not A Name"}`, `{"owner":"x"}`, `[`, `{"suggestions":true}`,
		`{"suggestions":{"app":"notes"}}`, `{"suggestions":{"app":"Not An App","on":true}}`} {
		if _, _, err := store.Apply([]byte(bad)); err == nil {
			t.Errorf("%s was applied", bad)
		}
	}
}

func TestADamagedFileIsRefused(t *testing.T) {
	for _, text := range []string{`{"version":1,"name":"x","lan":"no"}`, `{"version":2,"name":"x"}`,
		`{"version":2,"name":"x","suggestions":{"skalet":true,"off":[]},"lan":true}`, `{"version":3}`, `[`} {
		path := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(path); err == nil {
			t.Errorf("%s opened", text)
		}
	}
}

func TestVersion1WithoutLANSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"name":"my-mac","suggestions":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		store, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		got := store.Get()
		if got.Version != 2 || got.Name != "my-mac" || !got.Suggestions.Skalet || got.Kept["lan"] != nil || got.Parts["network"] != nil {
			t.Fatalf("unexpected migrated settings: %+v", got)
		}
	}
}

// A version 1 file is written again as version 2: its name kept; its suggestions off for Skalet and, once they are
// known, for every app there was; and everything else it held kept for the part that had it, which takes it once.
func TestAVersion1FileIsConvertedOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"name":"skalet-box","lan":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := store.Get(); got.Version != 2 || got.Name != "skalet-box" || got.Suggestions.For("") {
		t.Fatalf("%+v", got)
	}
	if err := store.Settle([]string{"notes", "chess"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Settle([]string{"later"}); err != nil {
		t.Fatal(err)
	}
	if got := store.Get(); got.Suggestions.For("notes") || got.Suggestions.For("chess") || !got.Suggestions.For("later") {
		t.Fatalf("%+v", got)
	}
	kept, ok, err := store.Take("lan")
	if err != nil || !ok || string(kept) != "true" {
		t.Fatal(string(kept), ok, err)
	}
	if _, ok, _ := store.Take("lan"); ok {
		t.Fatal("taken twice")
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.Get(); got.Kept != nil || got.Version != 2 || !slices.Equal(got.Suggestions.Off, []string{"notes", "chess"}) {
		t.Fatalf("%+v", got)
	}

	on := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(on, []byte(`{"version":1,"name":"skalet-box","lan":false,"suggestions":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err = Open(on)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Settle([]string{"notes"}); err != nil || !store.Get().Suggestions.For("") || !store.Get().Suggestions.For("notes") {
		t.Fatal(err, store.Get())
	}
}

// A part keeps its own settings, which nothing else reads; a build keeps those of parts it doesn't carry as they are.
func TestAPartsSettingsAreItsOwn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if store.Part("some-part") != nil {
		t.Fatal("a part had settings before it kept any")
	}
	if err := store.SetPart("some-part", map[string]bool{"on": true}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Apply([]byte(`{"name":"skalet-box"}`)); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]bool
	if err := json.Unmarshal(reopened.Part("some-part"), &got); err != nil || !got["on"] {
		t.Fatal(got, err)
	}
}
