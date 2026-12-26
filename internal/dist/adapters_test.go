package dist

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestAdapters(t *testing.T) {
	p, reg, a, mux, url := fixture(t)
	var scene struct {
		Sequence                    int
		SchemaVersion, Reuse, Image string
		Assets                      []string
	}
	data, e := os.ReadFile("../../tests/fixtures/planet-data/scenario.json")
	must(t, e)
	must(t, json.Unmarshal(data, &scene))
	base := url + "/download/"
	assets := map[string][]byte{}
	asset := func(tag, name string, b []byte) attachment {
		assets["/download/"+tag+"/"+name] = b
		return attachment{name, tag, int64(len(b)), Sum(b)}
	}
	key := "a/" + Sum([]byte("hello")) + ".webp"
	zip := asset(scene.Reuse, scene.Image, zipped(key))
	images := JSON(map[string]any{"files": map[string]any{"a" + Sum([]byte("test"))[1:]: map[string]string{"standard": key, "thumb": key, "hd": key}}})
	packed, catalog := catalogArchive(t, scene.SchemaVersion, images)
	pack := asset("data-8", "data.zip", packed)
	parts := map[string]attachment{zip.Name: zip, pack.Name: pack}
	for _, tier := range []string{"thumb", "hd"} {
		name := "images-" + tier + "-a.zip"
		parts[name] = asset(scene.Reuse, name, zipped(key))
	}
	index := asset("data-8", "index-packages.json", JSON(map[string]any{"files": parts}))
	rows := []any{}
	for i := 1; i <= scene.Sequence; i++ {
		rows = append(rows, map[string]any{"sequence": i, "tag": fmt.Sprint("data-", i)})
	}
	history := asset("data-8", "history.json", JSON(map[string]any{"releases": rows}))
	asset("data-8", "planet-data.json", Sign(p.Private, map[string]any{"sequence": scene.Sequence, "schemaVersion": scene.SchemaVersion, "history": history, "packages": index, "branches": map[string]any{"data": map[string]string{"index": "manifest.json", "sha256": Sum(catalog)}}}))
	mux.HandleFunc("/download/", func(w http.ResponseWriter, r *http.Request) {
		if b, ok := assets[r.URL.Path]; ok {
			w.Write(b)
		} else {
			http.NotFound(w, r)
		}
	})
	x := &reg.Projects[0]
	x.Source.Adapter = "planet-data"
	x.Source.PublicKey = p.Keys[0]
	x.Source.Tiers = []string{"standard"}
	x.Source.Extract = true
	mux.HandleFunc("/repos/example/demo/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		v := release{Tag: "data-8"}
		for _, name := range scene.Assets {
			f := assets["/download/data-8/"+name]
			var item struct {
				Name   string
				Size   int64
				URL    string `json:"browser_download_url"`
				Digest string
			}
			item.Name = name
			item.Size = int64(len(f))
			item.URL = base + "data-8/" + name
			v.Assets = append(v.Assets, item)
		}
		w.Write(JSON(v))
	})
	_, e = p.Publish(reg)
	must(t, e)
	must(t, a.Sync())
	if !valid(a.public("projects/demo/data-8/images-standard/"+key), Sum([]byte("hello")), 5) {
		t.Fatal("缺历史分片")
	}
	x.Source.Tiers = []string{"standard", "hd", "thumb"}
	x.Source.ExtractJSON = true
	bucket := testTargetV2(t, &reg)
	idx, e := p.Publish(reg)
	must(t, e)
	if idx.Projects[0].Latest.Revision != 2 {
		t.Fatal("没有新增修订")
	}
	p.Protocol = ""
	_, e = p.Publish(reg)
	must(t, e)
	must(t, a.Sync())
	p.SkipCurrent = true
	must(t, p.PushSigned("bucket"))
	assertFile(t, a, "/"+v2Object("demo", Sum([]byte("hello"))), 200, "hello")
	// The fixture has identical bytes in all three image groups. Neither a
	// follow-up signed check nor incremental R2 sync needs the image ZIPs.
	for _, tier := range x.Source.Tiers {
		delete(assets, "/download/"+scene.Reuse+"/images-"+tier+"-a.zip")
	}
	bucket.puts.Store(0)
	_, e = p.Publish(reg)
	must(t, e)
	must(t, p.PushSigned("bucket"))
	if bucket.puts.Load() != 0 {
		t.Fatal("unchanged image written again")
	}
	a, e = New(a.Config)
	must(t, e)
	for _, tier := range x.Source.Tiers {
		assertFile(t, a, "/projects/demo/data-8/images-"+tier+"/"+key, 200, "hello")
	}
	assertFile(t, a, "/projects/demo/data-8/json/manifest.json", 200, string(catalog))
	assertFile(t, a, "/projects/demo/data-8/json/assets/images.json", 200, string(images))
	x.Source.Tiers = []string{"standard"}
	if _, err := p.Publish(reg); err == nil {
		t.Fatal("同版删除已发布文件")
	}
	var tool struct{ Version, Asset, Bytes string }
	data, e = os.ReadFile("../../tests/fixtures/toolbox/scenario.json")
	must(t, e)
	must(t, json.Unmarshal(data, &tool))
	ver := "v" + tool.Version
	exe := asset(ver, tool.Asset, []byte(tool.Bytes))
	raw := Sign(p.Private, map[string]any{"version": tool.Version, "url": base + ver + "/" + tool.Asset, "sha256": exe.SHA256, "size": exe.Size})
	asset(ver, "update.json", raw)
	m, e := p.business(Manifest{1, "tool", ver, 1, nil}, Source{Adapter: "toolbox", PublicKey: p.Keys[0]}, nil)
	must(t, e)
	must(t, a.Install(m.Ref(), Sign(p.Private, m)))
	got, e := os.ReadFile(filepath.Join(a.Data, "public", "projects", "tool", ver, "update.json"))
	must(t, e)
	if !bytes.Equal(raw, got) {
		t.Fatal("签名原文被改写")
	}
}

func catalogArchive(t *testing.T, schema string, images []byte) ([]byte, []byte) {
	catalog := JSON(map[string]any{"schemaVersion": schema, "files": map[string]any{"assets/images.json": map[string]any{"size": len(images), "sha256": Sum(images)}}})
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, body := range map[string][]byte{"manifest.json": catalog, "assets/images.json": images} {
		f, err := w.Create(name)
		must(t, err)
		_, err = f.Write(body)
		must(t, err)
	}
	must(t, w.Close())
	return buf.Bytes(), catalog
}

func TestCatalogValidation(t *testing.T) {
	for _, body := range []string{"{}", "invalid"} {
		data, manifest := catalogArchive(t, "1.2.0", []byte(body))
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		must(t, err)
		if (checkCatalog(z, Sum(manifest), "1.2.0") == nil) != (body == "{}") {
			t.Fatal("JSON 校验异常")
		}
		if checkCatalog(z, Sum([]byte("wrong")), "1.2.0") == nil || checkCatalog(z, Sum(manifest), "1.0.0") == nil {
			t.Fatal("接受错误清单")
		}
	}
}
