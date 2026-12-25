package dist

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/johannesboyne/gofakes3"
	"github.com/johannesboyne/gofakes3/backend/s3mem"
)

func TestCatalogMirrors(t *testing.T) {
	p, r, a, mux, url := fixture(t)
	mux.HandleFunc("/item", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("hello")) })
	r.Projects[0].Source = Source{Type: "http", Version: "v1", Path: "item", URL: url + "/item", Hash: Sum([]byte("hello"))}
	other := r.Projects[0]
	other.ID = "unbound"
	r.Projects = append(r.Projects, other)
	idx, err := p.Publish(r)
	must(t, err)
	must(t, a.Sync())

	mem := s3mem.New()
	must(t, mem.CreateBucket("test-bucket"))
	srv := httptest.NewServer(gofakes3.New(mem).Server())
	defer srv.Close()
	target := Target{srv.URL, "test-bucket", "dist/", "us-east-1", "test", "test"}
	b := bucket{target.client(), target, context.Background()}
	must(t, p.pushNode(idx, r.Nodes[0], target))
	// Even a node without this project's files must support discovery.
	const prefix = "api/v1/"
	for _, path := range []string{"projects.json", "nodes.json", "projects/demo/latest.json", "projects/demo/v1/r1.json", "projects/unbound/latest.json", "projects/unbound/v1/r1.json"} {
		want, e := os.ReadFile(filepath.Join(p.Root, path))
		must(t, e)
		assertFile(t, a, "/"+prefix+path, 200, string(want))
		obj, e := b.read(prefix + path)
		must(t, e)
		data, e := io.ReadAll(obj)
		obj.Close()
		must(t, e)
		if string(data) != string(want) {
			t.Fatal(path)
		}
	}
	for _, path := range []string{"projects/unbound/v1/item", "api/v1/active", "api/v1/../repository.json", "api/v1/projects/demo/v1/item"} {
		assertFile(t, a, "/"+path, 404, "")
		if _, e := b.read(path); !os.IsNotExist(e) {
			t.Fatal(path, e)
		}
	}
	// A fresh client can discover the whole catalog via this node alone.
	node := httptest.NewServer(a)
	defer node.Close()
	cfg := a.Config
	cfg.Data = t.TempDir()
	cfg.Roots = []string{node.URL}
	fresh, e := New(cfg)
	must(t, e)
	cat, e := fresh.discover()
	must(t, e)
	if cat.best.Revision != idx.Revision || len(cat.best.Projects) != 2 || len(cat.nodes.Nodes) != 1 {
		t.Fatal("incomplete snapshot")
	}
	// A stale but valid signature must not replace the previous complete snapshot.
	old, err := os.ReadFile(filepath.Join(p.Root, "projects.json"))
	must(t, err)
	r.Projects[1].Source.Version = "v2"
	idx2, err := p.Publish(r)
	must(t, err)
	latest := filepath.Join(p.Root, "projects/unbound/latest.json")
	good, err := os.ReadFile(latest)
	must(t, err)
	must(t, atomic(latest, Sign(p.Private, *idx.Projects[1].Latest)))
	if a.Sync() == nil {
		t.Fatal("accepted stale latest")
	}
	assertFile(t, a, "/api/v1/projects.json", 200, string(old))
	offline, err := New(a.Config)
	must(t, err)
	assertFile(t, offline, "/api/v1/projects.json", 200, string(old))
	assertFile(t, offline, "/projects/demo/v1/item", 200, "hello")
	must(t, atomic(latest, good))
	must(t, offline.Sync())
	now, err := os.ReadFile(filepath.Join(p.Root, "projects.json"))
	must(t, err)
	assertFile(t, offline, "/api/v1/projects.json", 200, string(now))
	assertFile(t, offline, "/api/v1/projects/unbound/v1/r1.json", 404, "")
	p.SkipCurrent = true
	must(t, p.pushNode(idx2, r.Nodes[0], target))
	if p.pushNode(idx, r.Nodes[0], target) == nil {
		t.Fatal("bucket rollback")
	}
}
