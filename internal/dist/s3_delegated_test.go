package dist

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	atom "sync/atomic"
	"testing"

	"github.com/johannesboyne/gofakes3"
	"github.com/johannesboyne/gofakes3/backend/s3mem"
)

func TestDelegatedTarget(t *testing.T) {
	p, r, _, mux, url := fixture(t)
	var pulls atom.Int32
	mux.HandleFunc("/item", func(w http.ResponseWriter, _ *http.Request) {
		pulls.Add(1)
		w.Write([]byte("image"))
	})
	r.Projects[0].Source = Source{Type: "http", Version: "v1", Path: "item.webp", URL: url + "/item", Hash: Sum([]byte("image"))}
	n := &r.Nodes[0]
	n.Type = "s3"
	n.Target = "xdata"
	_, err := p.Publish(r)
	must(t, err)
	t.Setenv("DIST_TARGETS", "")
	t.Setenv("DIST_DELEGATED_NODES", "edge")
	must(t, p.Push(r))
	if p.PushSigned("edge") == nil || p.PushSigned("missing") == nil {
		t.Fatal("missing node or credentials")
	}
	t.Setenv("DIST_DELEGATED_NODES", "other")
	if p.Push(r) == nil {
		t.Fatal("unrelated node was skipped")
	}
	mem := s3mem.New()
	must(t, mem.CreateBucket("test-bucket"))
	srv := httptest.NewServer(gofakes3.New(mem).Server())
	defer srv.Close()
	target := Target{srv.URL, "test-bucket", "distributor/", "us-east-1", "test", "test"}
	t.Setenv("DIST_TARGETS", string(JSON(map[string]Target{"xdata": target})))
	must(t, p.PushSigned("edge"))
	b := bucket{target.client(), target, context.Background()}
	body, err := b.read("status.json")
	must(t, err)
	body.Close()
	if _, err = mem.GetObject("test-bucket", "status.json", nil); err == nil {
		t.Fatal("wrote outside prefix")
	}
	prev := pulls.Load()
	p.SkipCurrent = true
	must(t, p.PushSigned("edge"))
	if pulls.Load() != prev {
		t.Fatal("unchanged target downloaded again")
	}
	must(t, os.WriteFile(filepath.Join(p.Root, "nodes.json"), []byte("{}"), 0600))
	if p.PushSigned("edge") == nil {
		t.Fatal("accepted unsigned bindings")
	}
}

func TestParallelBucketUpload(t *testing.T) {
	mem := s3mem.New()
	must(t, mem.CreateBucket("test-bucket"))
	srv := httptest.NewServer(gofakes3.New(mem).Server())
	defer srv.Close()
	target := Target{srv.URL, "test-bucket", "distributor/", "us-east-1", "test", "test"}
	b := bucket{target.client(), target, context.Background()}
	dir := t.TempDir()
	files := []File{}
	for i := range 40 {
		body := []byte{byte(i)}
		file := File{Path: Sum(body) + ".webp", Hash: Sum(body), Size: 1}
		must(t, os.WriteFile(filepath.Join(dir, file.Path), body, 0600))
		files = append(files, file)
	}
	must(t, b.upload(dir, "images/", files))
	must(t, b.upload(dir, "images/", files))
	files[1].Hash = Sum([]byte("wrong"))
	if b.upload(dir, "images/", files) == nil {
		t.Fatal("immutable key conflict ignored")
	}
	if b.upload(dir, "new/", []File{{Path: "missing"}}) == nil {
		t.Fatal("missing source ignored")
	}
}
