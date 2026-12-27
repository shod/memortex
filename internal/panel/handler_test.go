package panel

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestStaticFonts checks that staticHandler serves .woff2 files with the font
// type and a one-day cache, and keeps the license and vendor notes private
// (feature 027, research R3).
//
// @created-by T003
func TestStaticFonts(t *testing.T) {
	h := staticHandler()
	get := func(p string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, p, nil))
		return rec
	}

	rec := get("/static/fonts/IBMPlexSans-Regular-Latin1.woff2")
	if rec.Code != http.StatusOK {
		t.Errorf("woff2: status %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "font/woff2" {
		t.Errorf("woff2: Content-Type %q, want font/woff2", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "max-age=86400" {
		t.Errorf("woff2: Cache-Control %q, want max-age=86400", got)
	}

	for _, p := range []string{"/static/fonts/OFL.txt", "/static/VENDOR.md"} {
		if rec := get(p); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s: status %d, want 404", p, rec.Code)
		}
	}
}

// TestStaticFavicon checks that staticHandler serves the brand icon as a PNG
// with a one-day cache.
func TestStaticFavicon(t *testing.T) {
	rec := httptest.NewRecorder()
	staticHandler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/static/favicon.png", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("favicon: status %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "image/png" {
		t.Errorf("favicon: Content-Type %q, want image/png", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "max-age=86400" {
		t.Errorf("favicon: Cache-Control %q, want max-age=86400", got)
	}
}
