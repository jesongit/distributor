package dist

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"

	"github.com/johannesboyne/gofakes3"
	"github.com/johannesboyne/gofakes3/backend/s3mem"
)

func TestAllProjectsSignedUpload(t *testing.T) {
	p, _, _, mux, url := fixture(t)
	mux.HandleFunc("/asset", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("download"))
	})
	root := t.TempDir()
	write := func(path string, body any) {
		must(t, atomic(filepath.Join(root, path+".yaml"), JSON(body)))
	}
	add := func(id string, enabled, archived bool) {
		write("projects/"+id, Project{
			Basic: Basic{ID: id, Name: id, Enabled: enabled}, Archived: archived,
			Source: Source{Type: "http", Version: "v1", Path: "asset.bin", URL: url + "/asset", Hash: Sum([]byte("download"))},
		})
	}
	add("first", true, false)
	add("disabled", false, false)
	add("archived", false, true)
	node := Node{Basic: Basic{ID: "mirror", Name: "Mirror", Enabled: true}, Type: "s3", Target: "store", Endpoints: map[string]string{"dual": url}, Projects: []string{"*"}}
	write("nodes/mirror", node)
	write("nodes/edge", Node{Basic: Basic{ID: "edge", Name: "Edge", Enabled: true}, Type: "agent", Endpoints: map[string]string{"ipv4": url}, Projects: []string{"first"}})
	publish := func(want ...string) {
		t.Helper()
		reg, err := Load(root, p.Policy)
		must(t, err)
		_, err = p.Publish(reg)
		must(t, err)
		var ns Nodes
		must(t, p.read("nodes.json", &ns))
		if len(ns.Nodes) != 2 || !slices.Equal(ns.Nodes[1].Projects, want) {
			t.Fatalf("unexpected signed bindings: %+v", ns.Nodes)
		}
		for _, id := range ns.Nodes[0].Projects {
			if id != "first" {
				t.Fatalf("explicit binding changed: %v", ns.Nodes[0])
			}
		}
	}
	publish("first")
	add("second", true, false)
	add("third", true, false)
	publish("first", "second", "third")

	mem := s3mem.New()
	must(t, mem.CreateBucket("test-bucket"))
	srv := httptest.NewServer(gofakes3.New(mem).Server())
	defer srv.Close()
	target := Target{srv.URL, "test-bucket", "", "us-east-1", "test", "test"}
	t.Setenv("DIST_TARGETS", string(JSON(map[string]Target{"store": target})))
	must(t, p.PushSigned("mirror"))
	b := bucket{target.client(), target, context.Background()}
	status, err := b.read("status.json")
	must(t, err)
	var ready Status
	must(t, json.NewDecoder(status).Decode(&ready))
	status.Close()
	if len(ready.Projects) != 3 {
		t.Fatal(ready)
	}
	for _, id := range []string{"first", "second", "third"} {
		if ready.Projects[id].Version != "v1" {
			t.Fatal(ready)
		}
		obj, err := b.read("projects/" + id + "/v1/asset.bin")
		must(t, err)
		obj.Close()
	}
	add("first", false, false)
	add("second", false, true)
	publish("third")
	add("third", false, false)
	publish()
	node.Projects = []string{"*", "first"}
	write("nodes/mirror", node)
	if _, err := Load(root, p.Policy); err == nil {
		t.Fatal("accepted mixed wildcard and IDs")
	}
}
