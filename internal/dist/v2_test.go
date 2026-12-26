package dist

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	atom "sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/johannesboyne/gofakes3"
	"github.com/johannesboyne/gofakes3/backend/s3mem"
)

type v2BucketTest struct {
	b          bucket
	puts, gets atom.Int32
	fail       atom.Bool
}

func testTargetV2(t *testing.T, r *Registry) *v2BucketTest {
	mem := s3mem.New()
	must(t, mem.CreateBucket("test-bucket"))
	store := gofakes3.New(mem).Server()
	test := &v2BucketTest{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.Contains(req.URL.Path, "/v2/objects/") {
			if req.Method == "PUT" {
				test.puts.Add(1)
				if test.fail.Load() {
					http.Error(w, "rejected", 403)
					return
				}
			} else if req.Method == "GET" {
				test.gets.Add(1)
			}
		}
		store.ServeHTTP(w, req)
	}))
	t.Cleanup(srv.Close)
	n := r.Nodes[0]
	n.ID, n.Type, n.Target = "bucket", "s3", "xdata"
	r.Nodes = append(r.Nodes, n)
	target := Target{srv.URL, "test-bucket", "edge/", "us-east-1", "test", "test"}
	t.Setenv("DIST_TARGETS", string(JSON(map[string]Target{"xdata": target})))
	test.b = bucket{target.client(), target, context.Background()}
	return test
}
func TestV2UpgradeAndIncremental(t *testing.T) {
	p, r, a, mux, url := fixture(t)
	b := testTargetV2(t, &r)
	p.SkipCurrent = true
	var manifest atom.Value
	var pulls atom.Int32
	var unavailable atom.Bool
	mux.HandleFunc("/index", func(w http.ResponseWriter, _ *http.Request) { w.Write(manifest.Load().([]byte)) })
	mux.HandleFunc("/files/", func(w http.ResponseWriter, r *http.Request) {
		pulls.Add(1)
		if unavailable.Load() {
			http.Error(w, "offline", 404)
			return
		}
		io.WriteString(w, strings.TrimPrefix(r.URL.Path, "/files/"))
	})
	x := &r.Projects[0]
	x.Source = Source{Type: "manifest", URL: url + "/index", PublicKey: p.Keys[0]}
	set := func(version, content, path string) {
		m := Manifest{1, "demo", version, 1, nil}
		for _, v := range [][3]string{{path, "fixed", "images"}, {"update.json", content, "core"}} {
			m.Files = append(m.Files, File{v[0], int64(len(v[1])), Sum([]byte(v[1])), []string{url + "/files/" + v[1]}, nil, v[2]})
		}
		manifest.Store(Sign(p.Private, m))
	}
	publish := func() {
		_, err := p.Publish(r)
		must(t, err)
		_, err = p.Verify()
		must(t, err)
	}
	check := func(v string) {
		t.Helper()
		name := v2Pointer("demo")
		for _, which := range []string{"edge", "bucket"} {
			raw, _, err := b.b.readPointer(name)
			if which == "edge" {
				raw, err = os.ReadFile(a.public(name))
			}
			must(t, err)
			ready, err := parseReady(raw, "demo", which)
			must(t, err)
			if ready.Version != v {
				t.Fatal(which, ready, v)
			}
		}
	}
	set("one", "old", "cover")
	publish()
	must(t, a.Sync())
	must(t, p.PushSigned("bucket"))
	for _, invalid := range []string{"dual", "bridge", "v3"} {
		p.Protocol = invalid
		if _, e := p.Publish(r); e == nil {
			t.Fatal("accepted", invalid)
		}
	}
	p.Protocol = ""
	set("two", "upgrade", "cover")
	publish()
	before, e := p.readV2("catalog.json")
	must(t, e)
	idx, e := p.Verify()
	must(t, e)
	if idx.Projects[0].Latest.Version != "one" {
		t.Fatal("default publish advanced v1")
	}
	p.Protocol = "v1"
	p.Only = "demo"
	publish()
	after, e := p.readV2("catalog.json")
	must(t, e)
	if string(before) != string(after) {
		t.Fatal("manual v1 changed v2")
	}
	p.Protocol = ""
	pulls.Store(0)
	must(t, a.Sync())
	if pulls.Load() != 1 {
		t.Fatal("legacy cache missed", pulls.Load())
	}
	must(t, p.PushSigned("bucket"))
	check("two")
	if b.puts.Load() != 2 {
		t.Fatal("cold PUT", b.puts.Load())
	}
	oldCatalog, e := p.readV2("catalog.json")
	must(t, e)
	set("four", "next", "renamed")
	pulls.Store(0)
	publish()
	if pulls.Load() != 1 {
		t.Fatal("publisher redownloaded existing file", pulls.Load())
	}
	pulls.Store(0)
	b.puts.Store(0)
	b.gets.Store(0)
	unavailable.Store(true)
	if a.Sync() == nil {
		t.Fatal("installed unavailable file")
	}
	unavailable.Store(false)
	b.fail.Store(true)
	if p.PushSigned("bucket") == nil {
		t.Fatal("PUT error ignored")
	}
	check("two")
	b.fail.Store(false)
	b.puts.Store(0)
	b.gets.Store(0)
	pulls.Store(0)
	must(t, a.Sync())
	must(t, p.PushSigned("bucket"))
	check("four")
	if pulls.Load() != 2 || b.puts.Load() != 1 || b.gets.Load() != 2 {
		t.Fatal("expected one changed object per target", pulls.Load(), b.puts.Load(), b.gets.Load())
	}
	assertFile(t, a, "/projects/demo/two/update.json", 200, "upgrade")
	assertFile(t, a, "/"+v2Object("demo", Sum([]byte("next"))), 200, "next")
	assertFile(t, a, "/projects/demo/four/update.json", 404, "")
	assertFile(t, a, "/v2/objects/demo/sha256/xx/evil", 404, "")
	if a.Status().Projects["demo"].Version != "two" {
		t.Fatal("legacy pointer moved")
	}
	raw, _, err := b.b.readPointer("projects/demo/two/update.json")
	must(t, err)
	if string(raw) != "upgrade" {
		t.Fatal("lost legacy R2 update")
	}
	pulls.Store(0)
	b.gets.Store(0)
	b.puts.Store(0)
	publish()
	must(t, a.Sync())
	must(t, p.PushSigned("bucket"))
	if pulls.Load()+b.gets.Load()+b.puts.Load() != 0 {
		t.Fatal("no-op transferred files")
	}
	// New metadata can change without changing the bytes.
	set("five", "next", "renamed-again")
	publish()
	must(t, a.Sync())
	must(t, p.PushSigned("bucket"))
	check("five")
	if pulls.Load()+b.gets.Load()+b.puts.Load() != 0 {
		t.Fatal("rename transferred files")
	}
	key := v2Object("demo", Sum([]byte("fixed")))
	_, err = b.b.c.DeleteObject(b.b.ctx, &s3.DeleteObjectInput{Bucket: &b.b.t.Bucket, Key: aws.String(b.b.t.Prefix + key)})
	must(t, err)
	must(t, p.PushSigned("bucket"))
	if b.puts.Load() != 1 || pulls.Load() != 1 {
		t.Fatal("missing object was not repaired incrementally")
	}
	must(t, os.Remove(a.public(key)))
	must(t, a.Sync())
	if pulls.Load() != 1 {
		t.Fatal("failed to use local cache")
	}
	a, e = New(a.Config)
	must(t, e)
	assertFile(t, a, "/"+v2Object("demo", Sum([]byte("fixed"))), 200, "fixed")
	assertFile(t, a, "/projects/demo/two/update.json", 200, "upgrade")
	p.SkipCurrent = false
	p.Only = "demo"
	for _, local := range []*Agent{a, nil} {
		plan, err := p.CleanupV2("bucket", local, "")
		must(t, err)
		if plan.Confirm != "" || len(plan.Objects) != 0 {
			t.Fatal("retired within grace period")
		}
		name := v2Pointer("demo")
		data, _, err := b.b.readPointer(name)
		if local != nil {
			data, err = os.ReadFile(local.public(name))
		}
		must(t, err)
		var ready v2Ready
		must(t, json.Unmarshal(data, &ready))
		for i := range ready.Previous {
			ready.Previous[i].Replaced = time.Now().Add(-25 * time.Hour)
		}
		if local != nil {
			must(t, atomic(local.public(name), JSON(ready)))
		} else {
			must(t, b.b.meta(name, JSON(ready)))
		}
		plan, err = p.CleanupV2("bucket", local, "")
		must(t, err)
		if len(plan.Objects) != 1 || plan.Objects[0] != v2Object("demo", Sum([]byte("upgrade"))) || plan.Applied || plan.Confirm == "" {
			t.Fatal(plan)
		}
		if _, err = p.CleanupV2("bucket", local, "stale"); err == nil {
			t.Fatal("accepted stale plan")
		}
		done, err := p.CleanupV2("bucket", local, plan.Confirm)
		must(t, err)
		if !done.Applied {
			t.Fatal("not applied")
		}
		if local != nil {
			assertFile(t, a, "/"+plan.Objects[0], 404, "")
			assertFile(t, a, "/projects/demo/two/update.json", 200, "upgrade")
			assertFile(t, a, "/"+key, 200, "fixed")
		} else {
			if _, err = b.b.read(plan.Objects[0]); !os.IsNotExist(err) {
				t.Fatal("not removed", err)
			}
			raw, _, err := b.b.readPointer("projects/demo/two/update.json")
			must(t, err)
			if string(raw) != "upgrade" {
				t.Fatal("deleted legacy upgrade")
			}
		}
	}
	// Full R2 verification must detect same-size corruption.
	must(t, b.b.meta(key, []byte("fault")))
	if p.PushSigned("bucket") == nil {
		t.Fatal("corrupt existing object accepted")
	}
	must(t, b.b.meta(key, []byte("fixed")))
	must(t, atomic(filepath.Join(p.v2Root(), "catalog.json"), oldCatalog))
	if a.Sync() == nil {
		t.Fatal("rollback accepted")
	}
	check("five")
}

func TestV2Shards(t *testing.T) {
	p, _, _, _, url := fixture(t)
	m := Manifest{1, "demo", "one", 1, nil}
	for i := range 1300 {
		name := fmt.Sprintf("img/%04d", i)
		m.Files = append(m.Files, File{name, 8, Sum([]byte(name)), []string{url + "/" + name}, nil, "images"})
	}
	rel, files, e := buildV2(m)
	must(t, e)
	if len(rel.Groups[0].Indexes) < 2 {
		t.Fatal("not split")
	}
	files[rel.ref().Path] = Sign(p.Private, rel)
	read := func(name string) ([]byte, error) { return files[name], nil }
	_, got, e := readV2(rel.ref(), p.Keys, &p.Policy, read)
	must(t, e)
	if !bytes.Equal(JSON(got), JSON(m)) {
		t.Fatal("round trip")
	}
	m.Files[0].Sources[0] = url + "/alternate"
	next, _, e := buildV2(m)
	must(t, e)
	if !bytes.Equal(JSON(next.Groups), JSON(rel.Groups)) || next.ref() == rel.ref() {
		t.Fatal("source metadata leaked into file index")
	}
	part := v2Part("demo", rel.Groups[0].Indexes[0].Hash)
	files[part][0] ^= 1
	if _, _, e = readV2(rel.ref(), p.Keys, nil, read); e == nil {
		t.Fatal("altered shard")
	}
}

// Optional read-only replay. No real credentials or release bytes are needed.
func TestV2Replay(t *testing.T) {
	root := os.Getenv("DIST_TEST_SNAPSHOT")
	if root == "" {
		t.Skip("未指定离线签名快照")
	}
	p, _, _, _, _ := fixture(t)
	trusted := Publisher{Root: root, Keys: strings.Fields(os.Getenv("DIST_TEST_PUBLIC_KEYS"))}
	_, err := trusted.Verify()
	must(t, err)
	h, err := trusted.history("data")
	must(t, err)
	prev := map[string]bool{}
	previousParts := map[string][]byte{}
	for _, ref := range h.Versions {
		var m Manifest
		must(t, trusted.read(ref.Path, &m))
		rel, parts, err := buildV2(m)
		must(t, err)
		n := 0
		for name := range parts {
			if _, ok := previousParts[name]; !ok {
				n++
			}
		}
		t.Logf("%s r%d 新增索引 %d/%d", ref.Version, ref.Revision, n, len(parts))
		previousParts = parts
		sig := Sign(p.Private, rel)
		_, decoded, err := readV2(rel.ref(), p.Keys, nil, func(name string) ([]byte, error) {
			if name == rel.ref().Path {
				return sig, nil
			}
			return parts[name], nil
		})
		must(t, err)
		var added, total int64
		next := map[string]bool{}
		for i, f := range decoded.Files {
			if f.Path != m.Files[i].Path || f.Hash != m.Files[i].Hash || f.Size != m.Files[i].Size {
				t.Fatal(i)
			}
			if !prev[f.Hash] && !next[f.Hash] {
				added++
				total += f.Size
			}
			next[f.Hash] = true
		}
		if len(m.Files) != len(decoded.Files) {
			t.Fatal("lost files")
		}
		t.Logf("%s r%d 共 %d 条路径，新增 %d 个对象，%d 字节", ref.Version, ref.Revision, len(m.Files), added, total)
		if ref.Version == "data-9" && ref.Revision == 3 && (added != 8 || total != 2849711) {
			t.Fatal("unexpected delta")
		}
		prev = next
	}
}

func TestV2OnlyAndGroups(t *testing.T) {
	p, r, a, mux, url := fixture(t)
	b := testTargetV2(t, &r)
	x := &r.Projects[0]
	p.Protocol = ""
	x.Source = Source{Type: "manifest", URL: url + "/manifest", PublicKey: p.Keys[0]}
	var head atom.Value
	mux.HandleFunc("/manifest", func(w http.ResponseWriter, _ *http.Request) { w.Write(head.Load().([]byte)) })
	mux.HandleFunc("/item/", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, strings.TrimPrefix(r.URL.Path, "/item/"))
	})
	var files []File
	for _, v := range []string{"core", "images"} {
		files = append(files, File{v, int64(len(v)), Sum([]byte(v)), []string{url + "/item/" + v}, nil, v})
	}
	head.Store(Sign(p.Private, Manifest{1, "demo", "test", 1, files}))
	idx, e := p.Publish(r)
	must(t, e)
	if len(idx.Projects) > 0 {
		t.Fatal("v2 leaked into v1")
	}
	a.V2Groups = map[string][]string{"demo": {"core"}}
	must(t, a.Sync())
	must(t, p.PushSigned("bucket"))
	if b.puts.Load() != 2 {
		t.Fatal("missing objects")
	}
	r.Nodes[1].V2Groups = map[string][]string{"demo": {"core"}}
	_, e = p.Publish(r)
	must(t, e)
	p.SkipCurrent = true
	must(t, p.PushSigned("bucket"))
	rawReady, _, e := b.b.readPointer(v2Pointer("demo"))
	must(t, e)
	ready, e := parseReady(rawReady, "demo", "bucket")
	must(t, e)
	if len(ready.Groups) != 1 || ready.Groups[0] != "core" || ready.Added != 0 || ready.Reused != 1 {
		t.Fatal("partial group declared complete", ready)
	}
	assertFile(t, a, "/"+v2Object("demo", files[0].Hash), 200, "core")
	assertFile(t, a, "/"+v2Object("demo", files[1].Hash), 404, "")
	a.V2Groups = nil
	must(t, a.Sync())
	assertFile(t, a, "/"+v2Object("demo", files[1].Hash), 200, "images")
	raw, e := a.localV2("catalog.json")
	must(t, e)
	var envelope Envelope
	must(t, json.Unmarshal(raw, &envelope))
	envelope.Signature[0] ^= 1
	must(t, atomic(filepath.Join(p.v2Root(), "catalog.json"), JSON(envelope)))
	if a.Sync() == nil {
		t.Fatal("bad signature")
	}
	if _, e = p.Verify(); e == nil {
		t.Fatal("verify-dist passed")
	}
	assertFile(t, a, "/api/v2/catalog.json", 200, string(raw))
}
