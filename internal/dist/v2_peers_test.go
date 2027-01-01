package dist

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	atom "sync/atomic"
	"testing"
	"time"
)

func peerFixture(t *testing.T) (*Agent, Manifest, Ref, []byte) {
	t.Helper()
	_, _, a, _, url := fixture(t)
	b := []byte(strings.Repeat("object", 16384))
	m := Manifest{1, "demo", "one", 1, []File{{"package", int64(len(b)), Sum(b), []string{url + "/origin"}, nil, "core"}}}
	r, _, e := buildV2(m)
	must(t, e)
	return a, m, r.ref(), b
}

func servePeer(t *testing.T, id string, ref Ref, data []byte, handler func(http.ResponseWriter, *http.Request) bool) Node {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if handler != nil && handler(w, r) {
			return
		}
		switch r.URL.Path {
		case "/" + v2Pointer(ref.Project):
			w.Write(JSON(v2Ready{Protocol: 2, Node: id, Ready: Ready{Ref: ref}, Groups: []string{"core"}}))
		case "/" + v2Object(ref.Project, Sum(data)):
			http.ServeContent(w, r, "object", time.Time{}, strings.NewReader(string(data)))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return Node{Basic: Basic{ID: id, Enabled: true}, Type: "agent", Projects: []string{ref.Project}, Endpoints: map[string]string{"dual": srv.URL}}
}

func TestV2PeerSelection(t *testing.T) {
	a, m, ref, b := peerFixture(t)
	var slowGets, fastGets, excluded, staleGets, redirects atom.Int32
	slow := servePeer(t, "slow", ref, b, func(w http.ResponseWriter, r *http.Request) bool {
		if strings.Contains(r.URL.Path, "/objects/") {
			if r.Header.Get("Range") == "" {
				slowGets.Add(1)
			} else {
				time.Sleep(150 * time.Millisecond)
			}
		}
		return false
	})
	fast := servePeer(t, "fast", ref, b, func(w http.ResponseWriter, r *http.Request) bool {
		if strings.Contains(r.URL.Path, "/objects/") && r.Header.Get("Range") == "" {
			fastGets.Add(1)
		}
		return false
	})
	fast.Type = "s3"
	fast.Priority = 9
	forbidden := servePeer(t, "blocked", ref, b, func(http.ResponseWriter, *http.Request) bool { excluded.Add(1); return false })
	self, disabled, other := forbidden, forbidden, forbidden
	self.ID = a.ID
	disabled.Enabled = false
	other.Projects = []string{"other"}
	stale := ref
	stale.Hash = Sum([]byte("wrong"))
	wrong := servePeer(t, "stale", stale, b, func(w http.ResponseWriter, r *http.Request) bool {
		if strings.Contains(r.URL.Path, "/objects/") {
			staleGets.Add(1)
		}
		return false
	})
	redir := servePeer(t, "redirect", ref, b, func(w http.ResponseWriter, r *http.Request) bool {
		redirects.Add(1)
		http.Redirect(w, r, forbidden.Endpoints["dual"]+"/bad", http.StatusFound)
		return true
	})
	peers := a.peersV2(m, ref, []Node{slow, fast, self, disabled, other, wrong, redir}, a.ID)
	choices := peers.choices("core")
	if len(choices) != 2 || choices[0].node != "fast" || len(peers.choices("other")) != 0 {
		t.Fatal(choices)
	}
	f := m.Files[0]
	path, e := a.blobFrom(f.Hash, f.Size, nil, nil, peers)
	must(t, e)
	if !valid(path, f.Hash, f.Size) || fastGets.Load() != 1 || slowGets.Load() != 0 || staleGets.Load() != 0 || excluded.Load() != 0 || redirects.Load() != 1 {
		t.Fatal("unexpected peer traffic")
	}
	fast.V2Groups = map[string][]string{"demo": {"other"}}
	if len(a.peersV2(m, ref, []Node{fast}, a.ID).choices("core")) != 0 {
		t.Fatal("group not assigned")
	}
	a.Hosts = nil
	if a.peersV2(m, ref, []Node{fast}, a.ID) != nil {
		t.Fatal("unapproved endpoint")
	}
}

func TestV2PeerBadDataAndArchive(t *testing.T) {
	a, m, ref, b := peerFixture(t)
	f := m.Files[0]
	var attempts atom.Int32
	bad := servePeer(t, "bad", ref, b, func(w http.ResponseWriter, r *http.Request) bool {
		if strings.Contains(r.URL.Path, "/objects/") && r.Header.Get("Range") == "" {
			attempts.Add(1)
			w.Write(make([]byte, len(b)))
			return true
		}
		return false
	})
	var origin atom.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { origin.Add(1); w.Write(b) }))
	defer upstream.Close()
	p := a.peersV2(m, ref, []Node{bad}, a.ID)
	file, e := a.blobFrom(f.Hash, f.Size, []string{upstream.URL}, nil, p)
	must(t, e)
	if attempts.Load() != 1 || origin.Load() != 1 || !valid(file, f.Hash, f.Size) || len(p.choices("core")) != 0 {
		t.Fatal("corrupt peer not replaced by origin")
	}
	// A cold node can copy an extracted member without obtaining its archive.
	a.Data = t.TempDir()
	m.Files[0].Archive = &Archive{Sum([]byte("zip")), 3, "test"}
	good := servePeer(t, "good", ref, b, nil)
	stage := t.TempDir()
	must(t, a.materializeV2(m, stage, ref, []Node{good}, a.ID))
	if !valid(filepath.Join(stage, f.Path), f.Hash, f.Size) {
		t.Fatal("missing extracted object")
	}
}

func TestV2PeerBecomesReady(t *testing.T) {
	a, m, ref, b := peerFixture(t)
	var available atom.Bool
	peer := servePeer(t, "late", ref, b, func(w http.ResponseWriter, r *http.Request) bool {
		if !available.Load() {
			http.NotFound(w, r)
			return true
		}
		return false
	})
	stopped := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(b[:128])
		w.(http.Flusher).Flush()
		available.Store(true)
		select {
		case <-r.Context().Done():
			close(stopped)
		case <-time.After(4 * time.Second):
			t.Error("slow origin not cancelled")
		}
	}))
	defer slow.Close()
	p := a.peersV2(m, ref, []Node{peer}, a.ID)
	p.interval = 30 * time.Millisecond
	f := m.Files[0]
	file, e := a.blobFrom(f.Hash, f.Size, []string{slow.URL}, nil, p)
	must(t, e)
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("origin still active")
	}
	if !valid(file, f.Hash, f.Size) {
		t.Fatal("bad switched object")
	}
}

func TestV2PeerSignedAgentAndBucket(t *testing.T) {
	p, r, a, mux, url := fixture(t)
	bucket := testTargetV2(t, &r)
	p.Protocol = "v2"
	r.Nodes[1].Endpoints = map[string]string{"dual": url + "/bucket"}
	var pulls atom.Int32
	data := []byte("signed payload")
	mux.HandleFunc("/payload", func(w http.ResponseWriter, r *http.Request) {
		if pulls.Add(1) > 1 {
			http.Error(w, "offline", 503)
			return
		}
		w.Write(data)
	})
	r.Projects[0].Source = Source{Type: "http", URL: url + "/payload", Path: "package", Hash: Sum(data), Version: "one"}
	// The bucket can read the Agent, and a cold second Agent can read the bucket.
	var offline atom.Bool
	mux.HandleFunc("/v2/", func(w http.ResponseWriter, r *http.Request) {
		if offline.Load() {
			http.NotFound(w, r)
			return
		}
		a.ServeHTTP(w, r)
	})
	mux.HandleFunc("/bucket/v2/", func(w http.ResponseWriter, r *http.Request) {
		obj, e := bucket.b.read(strings.TrimPrefix(r.URL.Path, "/bucket/"))
		if e != nil {
			http.NotFound(w, r)
			return
		}
		defer obj.Close()
		io.Copy(w, obj)
	})
	second := r.Nodes[0]
	second.ID = "second"
	second.Endpoints = map[string]string{"dual": url + "/second"}
	r.Nodes = append(r.Nodes, second)
	_, err := p.Publish(r)
	must(t, err)
	// Only the first Agent has a locally verified copy.
	path := filepath.Join(a.Data, "cache", Sum(data))
	must(t, os.MkdirAll(filepath.Dir(path), 0755))
	must(t, os.WriteFile(path, data, 0644))
	must(t, a.Sync())
	must(t, p.PushSigned("bucket"))
	offline.Store(true)
	cfg := a.Config
	cfg.ID = "second"
	cfg.Data = t.TempDir()
	cold, err := New(cfg)
	must(t, err)
	must(t, cold.Sync())
	if pulls.Load() != 1 || !valid(cold.public(v2Object("demo", Sum(data))), Sum(data), int64(len(data))) {
		t.Fatal("unexpected origin request or missing peer data")
	}
}

func TestV2PeerSwitchCost(t *testing.T) {
	c := v2Peer{sampled: 64 << 10, elapsed: time.Second}
	if c.faster(1<<20, 1000000, 0, time.Minute) || !c.faster(1<<20, 1024, 0, time.Minute) || !c.faster(1<<20, 1024, 1024, time.Minute) {
		t.Fatal("unexpected cost comparison")
	}
}
