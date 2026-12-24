package dist

import (
	"net/http/httptest"
	"slices"
	"testing"
)

func TestCustomSite(t *testing.T) {
	opts := RepositoryOptions{Repo: "owner/test", Node: "edge", Site: "download.example.com"}
	cfg, err := repoConfig(opts)
	must(t, err)
	if !slices.Contains(cfg.Roots, "https://download.example.com") {
		t.Fatal(cfg.Roots)
	}
	_, _, a, _, _ := fixture(t)
	a.CORS = cfg.CORS
	for _, origin := range []string{"https://owner.github.io", "https://download.example.com", "https://download.example.com.bad.test"} {
		req := httptest.NewRequest("GET", "/status.json", nil)
		req.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		a.ServeHTTP(w, req)
		expected := origin
		if origin == "https://download.example.com.bad.test" {
			expected = ""
		}
		if w.Header().Get("Access-Control-Allow-Origin") != expected || w.Header().Get("Vary") != "Origin" {
			t.Fatal(origin)
		}
	}
	opts.Site = "example.com/user"
	if _, err = repoConfig(opts); err == nil {
		t.Fatal("允许含路径的主机名")
	}
}
