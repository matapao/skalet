package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultsThenUpdatesThenReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "settings.json")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := store.Get(); got.LAN || got.Name == "" || got.Version != 1 {
		t.Fatalf("%+v", got)
	}
	if _, _, err := store.Apply([]byte(`{"lan":true,"name":"skalet-box"}`)); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.Get(); !got.LAN || got.Name != "skalet-box" {
		t.Fatalf("%+v", got)
	}
}

func TestUpdatesAreValidated(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`{}`, `{"lan":"yes"}`, `{"name":"Not A Name"}`, `{"owner":"x"}`, `[`} {
		if _, _, err := store.Apply([]byte(bad)); err == nil {
			t.Errorf("%s was applied", bad)
		}
	}
}

func TestADamagedFileIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"name":"x","lan":"no"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err == nil {
		t.Fatal("a damaged settings file opened")
	}
}
