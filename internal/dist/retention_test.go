package dist

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/johannesboyne/gofakes3"
	"github.com/johannesboyne/gofakes3/backend/s3mem"
)

func assertFile(t *testing.T, a *Agent, path string, code int, want string) {
	t.Helper()
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	if rec.Code != code || code == 200 && rec.Body.String() != want {
		t.Fatalf("%s: %d %q", path, rec.Code, rec.Body.String())
	}
}
func TestRetention(t *testing.T) {
	p, r, a, mux, url := fixture(t)
	for _, v := range []string{"nine", "ten", "eleven", "twelve"} {
		mux.HandleFunc("/"+v, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(v)) })
	}
	release := func(v string, keep *int) Index {
		r.Projects[0].Keep = keep
		r.Projects[0].Source = Source{Type: "http", Version: v, Path: "dir/data", URL: url + "/" + v, Hash: Sum([]byte(v))}
		idx, e := p.Publish(r)
		must(t, e)
		return idx
	}
	path := func(v string) string { return "/projects/demo/" + v + "/dir/data" }
	for _, v := range []string{"nine", "ten", "eleven"} {
		release(v, new(0))
		must(t, a.Sync())
	}
	for _, v := range []string{"nine", "ten", "eleven"} {
		assertFile(t, a, path(v), 200, v)
	}
	idx := release("eleven", new(2))
	if idx.Projects[0].Latest.Revision != 3 {
		t.Fatal(idx)
	}
	plan, e := a.PreviewRetention()
	must(t, e)
	if !slices.Equal(plan, []string{"projects/demo/nine"}) {
		t.Fatal(plan)
	}
	assertFile(t, a, path("nine"), 200, "nine")
	must(t, a.Sync())
	assertFile(t, a, path("nine"), 404, "")
	assertFile(t, a, path("ten"), 200, "ten")
	assertFile(t, a, path("eleven"), 200, "eleven")
	if _, e := os.Stat(filepath.Join(a.Data, "cache", Sum([]byte("nine")))); !os.IsNotExist(e) {
		t.Fatal("expired cache", e)
	}
	// Corrupt latest on disk before reducing the retention count. Refuse to
	// remove the fallback until the verified payload exists again.
	idx = release("eleven", nil)
	if retention(idx.Projects[0].Keep) != 1 {
		t.Fatal("default")
	}
	file := a.public(path("eleven")[1:])
	must(t, os.WriteFile(file, []byte("bad"), 0644))
	if a.Sync() == nil {
		t.Fatal("pruned with bad latest")
	}
	assertFile(t, a, path("ten"), 200, "ten")
	must(t, os.WriteFile(file, []byte("eleven"), 0644))
	must(t, a.Sync())
	assertFile(t, a, path("ten"), 404, "")
	assertFile(t, a, path("eleven"), 200, "eleven")
	release("twelve", nil)
	must(t, a.Sync())
	assertFile(t, a, path("eleven"), 404, "")
	assertFile(t, a, path("twelve"), 200, "twelve")
	reboot, e := New(a.Config)
	must(t, e)
	assertFile(t, reboot, path("twelve"), 200, "twelve")
	assertFile(t, reboot, path("ten"), 404, "")
	h, e := p.history("demo")
	must(t, e)
	if len(h.Versions) != 4 {
		t.Fatal("published history was lost")
	}
}

func TestRetentionSharedAndInterrupted(t *testing.T) {
	p, r, a, mux, url := fixture(t)
	for _, v := range []string{"shared", "new", "later"} {
		mux.HandleFunc("/"+v, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(v)) })
	}
	source := func(v string) Source {
		return Source{Type: "http", Version: v, Path: "payload", URL: url + "/" + v, Hash: Sum([]byte(v))}
	}
	r.Projects[0].Source = source("shared")
	owner := r.Projects[0]
	owner.ID = "other"
	r.Projects = append(r.Projects, owner)
	a.Projects = append(a.Projects, owner.ID)
	r.Nodes[0].Projects = append(r.Nodes[0].Projects, owner.ID)
	publish := func() { _, e := p.Publish(r); must(t, e); must(t, a.Sync()) }
	publish()
	r.Projects[1].Enabled = false
	r.Projects[0].Source = source("new")
	publish()
	assertFile(t, a, "/projects/demo/shared/payload", 404, "")
	assertFile(t, a, "/projects/other/shared/payload", 200, "shared")
	if !valid(filepath.Join(a.Data, "cache", Sum([]byte("shared"))), Sum([]byte("shared")), 6) {
		t.Fatal("lost shared cache")
	}
	r.Projects[0].Keep = new(0)
	r.Projects[0].Source = source("later")
	publish()
	// Interrupted after the atomic detach, before cache removal.
	dest := filepath.Join(a.retired(), "demo", "new")
	must(t, os.MkdirAll(filepath.Dir(dest), 0755))
	must(t, os.Rename(a.public("projects/demo/new"), dest))
	must(t, os.Remove(filepath.Join(dest, "payload")))
	reboot, e := New(a.Config)
	must(t, e)
	must(t, reboot.Sync())
	if _, e = os.Stat(dest); !os.IsNotExist(e) {
		t.Fatal("pending purge", e)
	}
	assertFile(t, reboot, "/projects/demo/later/payload", 200, "later")
	assertFile(t, reboot, "/projects/other/shared/payload", 200, "shared")
}

func TestRetentionArchive(t *testing.T) {
	p, r, a, mux, url := fixture(t)
	raw := zipped("folder/a")
	mux.HandleFunc("/archive", func(w http.ResponseWriter, _ *http.Request) { w.Write(raw) })
	r.Projects[0].Source = Source{Type: "http", Version: "v1", Path: "data.zip", URL: url + "/archive", Hash: Sum(raw)}
	r.Projects[0].Rules = []Rule{{Match: "*.zip", Unzip: true, To: "data"}}
	for _, v := range []string{"v1", "v2"} {
		r.Projects[0].Source.Version = v
		_, e := p.Publish(r)
		must(t, e)
		must(t, a.Sync())
	}
	for _, b := range [][]byte{raw, []byte("hello")} {
		if !valid(filepath.Join(a.Data, "cache", Sum(b)), Sum(b), int64(len(b))) {
			t.Fatal("lost archive/member")
		}
	}
	if _, e := os.Stat(a.public("projects/demo/v1")); !os.IsNotExist(e) {
		t.Fatal(e)
	}
}
func TestBucketRetention(t *testing.T) {
	p, r, _, mux, url := fixture(t)
	mux.HandleFunc("/file", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("same")) })
	mem := s3mem.New()
	must(t, mem.CreateBucket("test-bucket"))
	srv := httptest.NewServer(gofakes3.New(mem).Server())
	defer srv.Close()
	target := Target{srv.URL, "test-bucket", "edge/", "us-east-1", "test", "test"}
	b := bucket{target.client(), target, context.Background()}
	for _, v := range []string{"v1", "v2", "v3"} {
		r.Projects[0].Source = Source{Type: "http", Version: v, Path: "data", URL: url + "/file", Hash: Sum([]byte("same"))}
		if v == "v2" {
			r.Projects[0].Keep = new(0)
		} else {
			r.Projects[0].Keep = nil
		}
		idx, e := p.Publish(r)
		must(t, e)
		must(t, p.pushNode(idx, r.Nodes[0], target))
		for _, name := range []string{"data", "manifest.json"} {
			for _, old := range []string{"v1", "v2", "v3"} {
				if old > v {
					continue
				}
				obj, e := b.read("projects/demo/" + old + "/" + name)
				if v == "v3" && old != v {
					if !os.IsNotExist(e) {
						t.Fatal("old object remains", old, name, e)
					}
				} else {
					must(t, e)
					obj.Close()
				}
			}
		}
	}
}
