package dist

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	atom "sync/atomic"
	"testing"
	"time"
)

func TestBundleVerifiedOfflineActivation(t *testing.T) {
	p, r, _, mux, url := fixture(t)
	var offline atom.Bool
	var requests atom.Int32
	payload := zipped("assets/poster")
	mux.HandleFunc("/archive", func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		if offline.Load() {
			w.WriteHeader(502)
			return
		}
		w.Write(payload)
	})
	r.Projects[0].Source = Source{Type: "http", URL: url + "/archive", Version: "v1", Path: "all.zip", Hash: Sum(payload)}
	r.Projects[0].Rules = []Rule{{Match: "*.zip", Unzip: true, To: "media"}}
	idx, err := p.Publish(r)
	must(t, err)
	ref := *idx.Projects[0].Latest
	dest := filepath.Join(t.TempDir(), "demo.zip")
	must(t, p.Bundle("demo", dest))
	offline.Store(true)
	count := requests.Load()
	mux.HandleFunc("/mirror.zip", func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, dest) })
	a, err := New(Config{ID: "edge", Keys: p.Keys, Roots: []string{url}, Data: t.TempDir(), Hosts: p.Hosts, Local: true})
	must(t, err)
	raw, err := a.fetchBundle(ref, url+"/mirror.zip")
	must(t, err)
	must(t, a.Install(ref, raw))
	staged := a.Config
	staged.Data = t.TempDir()
	staged.Projects = []string{"demo"}
	local, err := New(staged)
	must(t, err)
	bytesOnDisk, err := os.ReadFile(dest)
	must(t, err)
	must(t, atomic(filepath.Join(local.Data, "inbox", bundleName(ref)), bytesOnDisk))
	must(t, local.Sync())
	assertFile(t, local, "/projects/demo/v1/media/assets/poster", 200, "hello")
	assertFile(t, a, "/projects/demo/v1/media/assets/poster", 200, "hello")
	if requests.Load() != count {
		t.Fatal("unnecessary fetch after bundle import")
	}
	if _, err = a.unpack(Ref{Project: "demo", Version: "v2"}, dest); err == nil {
		t.Fatal("wrong version")
	}
	// A damaged source member must never become a ready snapshot.
	reader, err := zip.OpenReader(dest)
	must(t, err)
	bad := &bytes.Buffer{}
	writer := zip.NewWriter(bad)
	for i, f := range reader.File {
		in, e := f.Open()
		must(t, e)
		b, e := io.ReadAll(in)
		must(t, e)
		in.Close()
		if i == 1 {
			b[0] ^= 1
		}
		member, e := writer.CreateHeader(&zip.FileHeader{Name: f.Name, Method: zip.Store})
		must(t, e)
		_, e = member.Write(b)
		must(t, e)
	}
	reader.Close()
	must(t, writer.Close())
	must(t, os.WriteFile(dest, bad.Bytes(), 0600))
	c := a.Config
	c.Data = t.TempDir()
	fresh, err := New(c)
	must(t, err)
	if _, err = fresh.unpack(ref, dest); err == nil || len(fresh.Status().Projects) != 0 {
		t.Fatal("accepted modified bundle")
	}
	assertFile(t, a, "/projects/demo/v1/media/assets/poster", 200, "hello")
}
func TestGitHubRoutes(t *testing.T) {
	const proxy = "https://gh.pid.im"
	p := Policy{Hosts: []string{"github.com", "raw.githubusercontent.com", "example.org"}, GitHubProxy: proxy}
	for _, s := range []string{"https://github.com/owner/repo/releases/download/v2/file.zip", "https://raw.githubusercontent.com/owner/repo/dist/api/v1/projects.json"} {
		if !slices.Equal(p.routes(s), []string{proxy + "/" + s, s}) {
			t.Fatal(s)
		}
	}
	for _, s := range []string{"https://example.org/asset", "https://github.com.evil.example/releases/download/v2/file", "https://github.com/owner/repo/releases/download/v2/a?token=secret", "https://api.github.com/user"} {
		if !slices.Equal(p.routes(s), []string{s}) {
			t.Fatal("unexpected proxy route", s)
		}
	}
	p.cooldown = new(atom.Int64)
	p.cooldown.Store(time.Now().Add(time.Minute).Unix())
	if len(p.routes("https://github.com/owner/repo/releases/download/v2/file.zip")) != 1 {
		t.Fatal("ignored Retry-After")
	}
	for _, raw := range []string{"http://example.org", "https://x:y@host.example", "https://127.0.0.1", "https://proxy.example/?query", "https://example.org/path", "https://a.local"} {
		if validProxy(raw) {
			t.Fatal("accepted", raw)
		}
	}
}

func TestBundleFallback(t *testing.T) {
	p, r, a, mux, url := fixture(t)
	mux.HandleFunc("/file", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("hello")) })
	r.Projects[0].Source = Source{Type: "http", URL: url + "/file", Version: "v1", Path: "asset", Hash: Sum([]byte("hello"))}
	_, err := p.Publish(r)
	must(t, err)
	// GitHub isn't on the fixture host list. A missing bundle must still
	// allow a cold install via the trusted original manifest.
	a.BundleRepo = "example/demo"
	must(t, a.Sync())
	assertFile(t, a, "/projects/demo/v1/asset", 200, "hello")
	// No-op polls must not fetch another bundle or file.
	before := a.Status().Projects["demo"]
	must(t, a.Sync())
	if a.Status().Projects["demo"] != before {
		t.Fatal("reinstalled unchanged version")
	}
}
