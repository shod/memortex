package panel

import (
	"io/fs"
	"net/http"
	"path"
	"time"

	"github.com/shod/memortex/internal/panel/web"
)

// Deps is everything the panel handler needs. Tests set every field; the
// command fills them from the real backend and clock.
//
// @created-by T008
// @spec FR-091
type Deps struct {
	// Backend answers the pages (research R8).
	Backend Backend
	// Now is the clock. Nil means time.Now.
	Now func() time.Time
	// Secret is the open secret that guards /_login-code and /_ping (R3).
	Secret string
	// Auth holds codes and sessions. Nil means a new store over Now.
	Auth *authStore
	// Addr is the panel listen address shown in the side status block.
	//
	// @created-by T013
	Addr string
	// Hub fans the daemon events out to /live. Nil means a new hub over
	// Backend; serve passes its own so it can close the hub on shutdown.
	Hub *hub
}

// staticHandler serves the embedded js, css, png and woff2 files under /static/.
// Other files (notes such as VENDOR.md or OFL.txt) and directories answer 404.
// The handler sets the woff2 type itself: the MIME tables do not list it
// reliably and the panel sends nosniff (feature 027, research R3).
//
// @created-by T011
// @modified-by T004
func staticHandler() http.Handler {
	sub, err := fs.Sub(web.Files, "static")
	if err != nil {
		panic(err) // the embedded tree always has static/
	}
	files := http.StripPrefix("/static/", http.FileServerFS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch path.Ext(r.URL.Path) {
		case ".js", ".css":
			w.Header().Set("Cache-Control", "max-age=86400")
			files.ServeHTTP(w, r)
		case ".png":
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Cache-Control", "max-age=86400")
			files.ServeHTTP(w, r)
		case ".woff2":
			w.Header().Set("Content-Type", "font/woff2")
			w.Header().Set("Cache-Control", "max-age=86400")
			files.ServeHTTP(w, r)
		default:
			http.NotFound(w, r)
		}
	})
}

// Handler builds the panel HTTP handler: the guards, login, the secret routes,
// the static files and the session pages. The pages come in later tasks; "/"
// shows the empty layout until then.
//
// @created-by T008
// @modified-by T011, T014, T019, T020, T024, T025, T028, T030, T035, T047
func Handler(d Deps) http.Handler {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Auth == nil {
		d.Auth = newAuthStore(d.Now)
	}
	rend, err := newRenderer()
	if err != nil {
		panic(err) // the embedded layout is part of the program
	}
	if d.Hub == nil {
		d.Hub = newHub(hubOptions{Backend: d.Backend})
	}
	vs := newViews(d.Backend, d.Now)
	vs.addr = d.Addr
	mux := http.NewServeMux()
	mux.HandleFunc("GET /login", loginHandler(d.Auth))
	mux.HandleFunc("POST /_login-code", loginCodeHandler(d.Auth, d.Secret))
	mux.HandleFunc("GET /_ping", pingHandler(d.Secret))
	mux.Handle("GET /static/", staticHandler())
	mux.Handle("GET /live", liveHandler(d.Hub))
	mux.HandleFunc("GET /{$}", summaryHandler(rend, vs))
	mux.HandleFunc("GET /search", searchHandler(rend, vs))
	mux.HandleFunc("GET /feed", feedHandler(rend, vs))
	cardRoutes(mux, rend, vs)
	mux.HandleFunc("GET /parts/{name}", partsHandler(rend, vs))
	sourcesRoutes(mux, rend, vs)
	queueRoutes(mux, rend, vs)
	settingsRoutes(mux, rend, vs)
	qualityRoutes(mux, rend, vs)
	return Guard(mux, d.Auth)
}
