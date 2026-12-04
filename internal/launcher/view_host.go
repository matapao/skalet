package launcher

import (
	_ "embed"
	"io"
	"net/http"

	"skalet.app/skalet/internal/web"
)

// These are the only scripts allowed in the opaque host and its data-only rendered child.
// Authored JavaScript runs in a dedicated worker without a DOM. Its only UI channel is an HTML snapshot.

//go:embed view-host.js
var viewHostScript string

//go:embed view-events.js
var viewEvents string

// viewPolicy is the view host's content security policy, its scripts named by their hashes: as fixed as they are.
var viewPolicy = "sandbox allow-scripts; default-src 'none'; script-src " + web.ScriptHash(viewHostScript) + " " + web.ScriptHash(viewEvents) + "; worker-src data:; style-src 'unsafe-inline'; img-src data:; font-src data:; media-src data:; frame-src data:; frame-ancestors 'self'; connect-src 'none'; base-uri 'none'; form-action 'none'"

func viewHost(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Security-Policy", viewPolicy)
	w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), display-capture=(), usb=(), serial=(), clipboard-read=(), clipboard-write=()")
	w.Header().Set("X-DNS-Prefetch-Control", "off")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, `<!doctype html><meta charset="utf-8"><style>html,body,iframe{width:100%;height:100%;border:0;margin:0;display:block}output:not(:empty){position:absolute;bottom:0;background:white;color:black}</style><iframe sandbox="allow-scripts" referrerpolicy="no-referrer" title="View content"></iframe><output></output><script id="events" type="text/plain">`+viewEvents+`</script><script>`+viewHostScript+`</script>`)
}
