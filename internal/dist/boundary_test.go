package dist

import (
	"bytes"

	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestBandwidth(t *testing.T) {
	a := &Agent{slots: make(chan struct{}, 2), limit: limiter(1048576)}
	var wg sync.WaitGroup
	start := time.Now()
	for range 2 {
		wg.Go(func() {
			w := httptest.NewRecorder()
			a.ServeHTTP(w, httptest.NewRequest("GET", "/probe.bin", nil))
			if w.Body.Len() != 65536 || w.Code != 200 {
				t.Error(w.Code)
			}
		})
	}
	wg.Wait()
	if elapsed := time.Since(start); elapsed < 700*time.Millisecond || elapsed > 5*time.Second {
		t.Fatal("总预算未生效", elapsed)
	}
}
func TestRevisionsAndReplay(t *testing.T) {
	p, r, a, mux, url := fixture(t)
	data := []byte("reused")
	for _, u := range []string{"/a", "/b", "/c"} {
		mux.HandleFunc(u, func(w http.ResponseWriter, _ *http.Request) { w.Write(data) })
	}
	r.Projects[0].Source = Source{Type: "http", URL: url + "/a", Path: "data", Hash: Sum(data), Version: "1"}
	p.Dry = true
	_, e := p.Publish(r)
	must(t, e)
	if _, e = os.Stat(p.Root); !os.IsNotExist(e) {
		t.Fatal("预演发生写入")
	}
	p.Dry = false
	first, e := p.Publish(r)
	must(t, e)
	must(t, a.Sync())
	old := *first.Projects[0].Latest
	raw, e := os.ReadFile(filepath.Join(p.Root, old.Path))
	must(t, e)
	// 同版修改地址，旧修订仍可验证。
	for i, u := range []string{"/b", "/c"} {
		r.Projects[0].Source.URL = url + u
		idx, e := p.Publish(r)
		must(t, e)
		if idx.Projects[0].Latest.Revision != int64(i+2) {
			t.Fatal(idx)
		}
		must(t, a.Sync())
		a, e = New(a.Config)
		must(t, e)
	}
	if a.Install(old, raw) == nil {
		t.Fatal("接受了旧修订")
	}
	conflict := Manifest{1, "demo", "1", 3, []File{{"data", int64(len(data)), Sum(data), []string{url + "/b"}, nil, ""}}}
	if a.Install(conflict.Ref(), Sign(p.Private, conflict)) == nil {
		t.Fatal("接受同序号不同清单")
	}
	original, e := os.ReadFile(filepath.Join(p.Root, "projects.json"))
	must(t, e)
	must(t, atomic(filepath.Join(p.Root, "projects.json"), Sign(p.Private, first)))
	if a.Sync() == nil || a.Status().Projects["demo"].Revision != 3 {
		t.Fatal("接受落后镜像")
	}
	must(t, atomic(filepath.Join(p.Root, "projects.json"), original))
	r.Projects[0].Keep = new(20)
	i, e := p.Publish(r)
	must(t, e)
	if i.Revision != 4 || i.Projects[0].Latest.Revision != 3 {
		t.Fatal("配置与内容修订混淆")
	}
	r.Projects = append(r.Projects, Project{Basic: Basic{ID: "bad", Name: "失败", Enabled: true}, Source: Source{Type: "http", URL: url + "/x", Hash: Sum(data), Path: "a", Version: "v1"}})
	r.Projects[0].Source.Version = "2"
	i, e = p.Publish(r)
	if e == nil || i.Projects[0].Latest.Version != "2" || i.Projects[1].Latest != nil {
		t.Fatal("未隔离失败项目")
	}
	_, e = p.Verify()
	must(t, e)
	r.Projects = r.Projects[:1]
	r.Projects[0].Source.Version = "1"
	if _, e = p.Publish(r); e == nil {
		t.Fatal("回退")
	}
}
func TestBoundaries(t *testing.T) {
	p, _, _, _, url := fixture(t)
	for _, u := range []string{"file:///etc/passwd", "http://169.254.169.254/", "https://example.com/a", "https://127.0.0.1", "http://127.0.0.1@invalid.example.com"} {
		if p.Allow(u) == nil {
			t.Fatal(u)
		}
	}
	for _, paths := range [][]string{{"A", "a"}, {"a", "a/f"}, {"x", "manifest.json"}, {"a", "../x"}, {"a", "e\u0301"}} {
		var f []File
		for _, path := range paths {
			f = append(f, File{path, 0, Sum(nil), []string{url}, nil, ""})
		}
		if (Manifest{1, "demo", "v1", 1, f}).Check(p.Policy) == nil {
			t.Fatal(paths)
		}
	}
	for _, adapter := range []string{"toolbox", "planet-data"} {
		old := Ref{Version: "v2.0.0"}
		m := Manifest{Version: "v1.0.0"}
		if adapter == "planet-data" {
			old.Version = "data-8"
			m.Version = "data-7"
		}
		if checkSequence(Source{Adapter: adapter}, old, m) == nil {
			t.Fatal(adapter)
		}
	}
	for _, file := range []string{"id: x\nname: ok\nenabled: false\nsource: {type: github-release, repo: example/demo}\ncmd: bad", "id: x\nname: ok\nenabled: false\nsource: {type: github-release, repo: example/demo}\n---\ncommand: test"} {
		dir := t.TempDir()
		must(t, atomic(filepath.Join(dir, "projects/x.yaml"), []byte(file)))
		must(t, os.Mkdir(filepath.Join(dir, "nodes"), 0755))
		if _, e := Load(dir, p.Policy); e == nil {
			t.Fatal("未拒绝注入")
		}
	}
}
func TestInterruptionAndMissingParts(t *testing.T) {
	p, _, _, mux, url := fixture(t)
	count := 0
	mux.HandleFunc("/resume", func(w http.ResponseWriter, r *http.Request) {
		count++
		w.Header().Set("ETag", `"a"`)
		if r.Header.Get("Range") == "" {
			w.Header().Set("Content-Length", "5")
			w.Write([]byte("he"))
			return
		}
		if !strings.HasPrefix(r.Header.Get("Range"), "bytes=2-") {
			t.Error("断点错误")
		}
		w.Header().Set("Content-Range", "bytes 2-4/5")
		w.WriteHeader(206)
		w.Write([]byte("llo"))
	})
	tmp := filepath.Join(t.TempDir(), "download")
	if p.download(url+"/resume", tmp, Sum([]byte("hello")), 5) == nil {
		t.Fatal("中断未检测")
	}
	must(t, p.download(url+"/resume", tmp, Sum([]byte("hello")), 5))
	got, e := os.ReadFile(tmp)
	must(t, e)
	if count != 2 || !bytes.Equal(got, []byte("hello")) {
		t.Fatal("续传失败")
	}
}
func TestFamilies(t *testing.T) {
	p, r, _, _, url := fixture(t)
	r.Projects[0].Enabled = false
	r.Nodes[0].Endpoints = map[string]string{"ipv4": url, "ipv6": url + "/6", "dual": url + "/dual"}
	_, e := p.Publish(r)
	must(t, e)
	for _, key := range []string{"ipv4", "ipv6"} {
		var ns Nodes
		must(t, p.read("nodes/"+key+".json", &ns))
		if len(ns.Nodes) != 1 || len(ns.Nodes[0].Endpoints) != 1 || ns.Nodes[0].Endpoints[key] == "" || len(ns.Nodes[0].Projects) != 0 {
			t.Fatal(string(JSON(ns)))
		}
	}

}
