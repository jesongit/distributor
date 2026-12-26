package dist

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"github.com/johannesboyne/gofakes3"
	"github.com/johannesboyne/gofakes3/backend/s3mem"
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

func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func fixture(t *testing.T) (Publisher, Registry, *Agent, *http.ServeMux, string) {
	t.Helper()
	key, priv, e := ed25519.GenerateKey(nil)
	must(t, e)
	mux := http.NewServeMux()
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	root := t.TempDir()
	mux.Handle("/api/", http.FileServer(http.Dir(root)))
	p := Publisher{Protocol: "v1", Policy: Policy{Hosts: []string{"127.0.0.1"}, Local: true, API: s.URL}, Root: filepath.Join(root, "api", "v1"), Init: true, Keys: []string{base64.StdEncoding.EncodeToString(key)}, Private: priv}
	a, e := New(Config{ID: "edge", Roots: []string{s.URL}, Keys: p.Keys, Hosts: p.Hosts, Projects: []string{"demo"}, Local: true, Data: t.TempDir(), Concurrency: 4})
	must(t, e)
	r := Registry{[]Project{{Basic: Basic{"demo", "样例", "", true}, Source: Source{Type: "github-release", Repo: "example/demo"}}}, []Node{{Basic: Basic{"edge", "本地", "", true}, Projects: []string{"demo"}, Type: "agent", Endpoints: map[string]string{"ipv4": s.URL}}}}
	return p, r, a, mux, s.URL
}
func TestReleaseAndBucket(t *testing.T) {
	p, r, a, mux, url := fixture(t)
	p.Repository = "org/distributor"
	data := []byte("download")
	mux.HandleFunc("/repos/example/demo/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"tag_name":"v1","assets":[{"name":"file","size":8,"browser_download_url":"` + url + `/file"}]}`))
	})
	mux.HandleFunc("/file", func(w http.ResponseWriter, r *http.Request) { w.Write(data) })
	i, e := p.Publish(r)
	must(t, e)
	if i.Revision != 1 {
		t.Fatal(i)
	}
	must(t, a.Sync())
	var public Nodes
	must(t, p.read("nodes.json", &public))
	if len(public.Nodes) != 2 || public.Nodes[1].Type != "github" || public.Nodes[1].ID != "@github" || public.Nodes[1].Endpoints["raw"] != "https://raw.githubusercontent.com/org/distributor/dist" || len(public.Nodes[1].Projects) != 1 || public.Nodes[1].Projects[0] != "demo" {
		t.Fatal(public)
	}
	assertFile(t, a, "/api/v1/nodes.json", 200, string(Sign(p.Private, public)))
	check := func(method, path, ran string, code int, body string) {
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Range", ran)
		w := httptest.NewRecorder()
		a.ServeHTTP(w, req)
		if w.Code != code || body != "" && w.Body.String() != body {
			t.Fatal(w.Code, w.Body.String())
		}
		if code < 300 && (w.Header().Get("ETag") == "" || w.Header().Get("Content-Length") == "") {
			t.Fatal(w.Header())
		}
	}
	path := "/projects/demo/v1/file"
	check("GET", path, "bytes=1-3", 206, "own")
	check("HEAD", path, "", 200, "")
	check("POST", path, "", 405, "")
	check("GET", "/../cache", "", 404, "")
	check("GET", path, "bytes=15-", 416, "")
	mem := s3mem.New()
	must(t, mem.CreateBucket("local-bucket"))
	srv := httptest.NewServer(gofakes3.New(mem).Server())
	defer srv.Close()
	target := Target{srv.URL, "local-bucket", "mirror/", "us-east-1", "test", "test"}
	node := r.Nodes[0]
	node.Type = "s3"
	node.Target = "test"
	for range 2 {
		must(t, p.pushNode(i, node, target))
	}
	bucket := bucket{target.client(), target, context.Background()}
	for _, k := range []string{"status.json", "projects/demo/latest.json", path[1:]} {
		obj, e := bucket.read(k)
		must(t, e)
		b, e := io.ReadAll(obj)
		obj.Close()
		must(t, e)
		if k == path[1:] && !bytes.Equal(b, data) {
			t.Fatal(k)
		}
	}
	data = []byte("conflict")
	if _, e := p.Publish(r); e == nil {
		t.Fatal("同版覆盖")
	}
	check("GET", path, "", 200, "download")
}
func TestDemo(t *testing.T) {
	p, r, a, mux, url := fixture(t)
	type row struct {
		Version string
		Expect  []struct {
			Target, Source, SHA256 string
			Bytes                  int64
		}
	}
	var versions []row
	dir := "../../tests/fixtures/distributor-demo/"
	b, e := os.ReadFile(dir + "expected.json")
	must(t, e)
	must(t, json.Unmarshal(b, &versions))
	var broken atom.Bool
	var stars atom.Int32
	mux.HandleFunc("/upstream/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "star.svg") {
			stars.Add(1)
		}
		if broken.Load() && r.URL.Path == "/upstream/r2/catalog.json" {
			w.Write([]byte("x"))
			return
		}
		http.ServeFile(w, r, dir+r.URL.Path[1:])
	})
	var entry atom.Value
	mux.HandleFunc("/index", func(w http.ResponseWriter, r *http.Request) { w.Write(entry.Load().([]byte)) })
	r.Projects[0].Source = Source{Type: "manifest", URL: url + "/index", PublicKey: p.Keys[0]}
	release := func(v row) Index {
		m := Manifest{1, "demo", v.Version, 1, nil}
		for _, f := range v.Expect {
			m.Files = append(m.Files, File{f.Target, f.Bytes, f.SHA256, []string{url + "/" + f.Source}, nil, ""})
		}
		entry.Store(Sign(p.Private, m))
		idx, e := p.Publish(r)
		must(t, e)
		return idx
	}
	if release(versions[0]).Revision != 1 || release(versions[0]).Revision != 1 {
		t.Fatal("空轮询")
	}
	must(t, a.Sync())
	i := release(versions[1])
	a.MaxBytes = 1
	if a.Sync() == nil {
		t.Fatal("空间不足")
	}
	a.MaxBytes = 0
	stars.Store(0)
	broken.Store(true)
	if a.Sync() == nil || a.Status().Projects["demo"].Version != "r1" {
		t.Fatal("错误激活")
	}
	broken.Store(false)
	must(t, a.Sync())
	if stars.Load() != 0 {
		t.Fatal("重复取图")
	}
	if a.Status().Projects["demo"].Version != "r2" {
		t.Fatal(a.Status())
	}
	c := a.Config
	c.Data = t.TempDir()
	c.Roots = []string{"http://127.0.0.1:1", url}
	cold, e := New(c)
	must(t, e)
	must(t, cold.Sync())
	if stars.Load() != 1 {
		t.Fatal("冷启动未回源")
	}
	_, e = Cleanup(c, true)
	must(t, e)
	c.Roots = c.Roots[:1]
	reboot, e := New(c)
	must(t, e)
	if reboot.Sync() == nil || reboot.Status().Projects["demo"].Version != "r2" {
		t.Fatal("断网恢复")
	}
	w := httptest.NewRecorder()
	reboot.ServeHTTP(w, httptest.NewRequest("GET", "/projects/demo/r2/star.svg", nil))
	if Sum(w.Body.Bytes()) != versions[1].Expect[1].SHA256 {
		t.Fatal("摘要")
	}
	r.Nodes[0].Enabled = false
	_, e = p.Publish(r)
	must(t, e)
	var ns Nodes
	must(t, p.read("nodes.json", &ns))
	if len(ns.Nodes) != 0 {
		t.Fatal("停用节点仍公开")
	}
	ref := *i.Projects[0].Latest
	raw, e := os.ReadFile(filepath.Join(p.Root, ref.Path))
	must(t, e)
	raw[20] ^= 1
	if a.Install(ref, raw) == nil {
		t.Fatal("签名篡改")
	}
	unlock, e := lock(p.Root + ".lock")
	must(t, e)
	defer unlock()
	if _, e = p.Publish(r); e == nil {
		t.Fatal("并发锁")
	}
}
func zipped(name string) []byte { return zippedData(name, []byte("hello")) }
func zippedData(name string, data []byte) []byte {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, _ := z.Create(name)
	w.Write(data)
	z.Close()
	return buf.Bytes()
}
func TestZipAndResume(t *testing.T) {
	p, r, a, mux, url := fixture(t)
	var calls atom.Int32
	b := zipped("src/a.txt")
	mux.HandleFunc("/zip", func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.Write(b) })
	r.Projects[0].Source = Source{Type: "http", URL: url + "/zip", Hash: Sum(b), Path: "data.zip", Version: "汉字/标签"}
	r.Projects[0].Rules = []Rule{{Match: "*.zip", Unzip: true, To: "data"}}
	_, e := p.Publish(r)
	must(t, e)
	must(t, a.Sync())
	if calls.Load() != 2 {
		t.Fatal(calls.Load())
	}
	for _, bad := range []string{"../a", "D:/x", "/file", "dir/../f", "CON", "foo\\a"} {
		b = zipped(bad)
		f := File{Sources: []string{url + "/zip"}, Size: -1}
		if _, e = p.inspect(&f, Rule{Unzip: true}); e == nil {
			t.Fatal(bad)
		}
	}
	for _, mode := range []string{"resume", "ignored", "changed", "416"} {
		mux.HandleFunc("/"+mode, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("ETag", `"a"`)
			if r.Header.Get("Range") == "bytes=2-" && mode != "ignored" {
				if mode == "416" {
					w.WriteHeader(416)
					return
				}
				if mode == "changed" {
					w.Header().Set("ETag", "new")
				}
				w.Header().Set("Content-Range", "bytes 2-4/5")
				w.WriteHeader(206)
				w.Write([]byte("llo"))
				return
			}
			w.Write([]byte("hello"))
		})
		name := filepath.Join(t.TempDir(), "a.part")
		must(t, atomic(name, []byte("he")))
		must(t, atomic(name+".etag", []byte(`"a"`)))
		must(t, p.Policy.download(url+"/"+mode, name, Sum([]byte("hello")), 5))
	}
	p.Timeout = 10 * time.Millisecond
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) { time.Sleep(80 * time.Millisecond) })
	if _, e = p.Read(url + "/slow"); e == nil {
		t.Fatal("超时")
	}
}
