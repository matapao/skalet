package device

import "testing"

func TestPlatformNamesAsManifestsDo(t *testing.T) {
	cases := map[[2]string]string{
		{"linux", "arm64"}: "linux-arm64", {"linux", "arm"}: "linux-arm", {"linux", "amd64"}: "linux-x64",
		{"darwin", "arm64"}: "darwin-arm64", {"windows", "amd64"}: "win32-x64", {"windows", "arm64"}: "win32-arm64",
	}
	for in, want := range cases {
		if got := platform(in[0], in[1]); got != want {
			t.Errorf("%v: got %s, want %s", in, got, want)
		}
	}
}

func TestDefaultNames(t *testing.T) {
	cases := map[string]string{
		"Karis-MacBook-Pro.local":            "skalet-karis-macbook-pro",
		"box":                                "skalet-box",
		"":                                   "skalet",
		"--":                                 "skalet",
		"a-very-long-host-name-that-goes-on": "skalet-a-very-long-host-name-tha",
		"Ærlig_Navn":                         "skalet-rlig-navn",
	}
	for host, want := range cases {
		if got := nameFor(host); got != want {
			t.Errorf("%q: got %q, want %q", host, got, want)
		}
	}
}

func TestMemoryIsKnownHere(t *testing.T) {
	if MemoryMB() < 0 {
		t.Fatal("negative memory")
	}
}
