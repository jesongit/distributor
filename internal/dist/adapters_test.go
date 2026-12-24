package dist

import (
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
	pack := asset("data-8", "data.zip", zippedData("assets/images.json", JSON(map[string]any{"files": map[string]any{"a" + Sum([]byte("test"))[1:]: map[string]string{"standard": key}}})))
	index := asset("data-8", "index-packages.json", JSON(map[string]any{"files": map[string]attachment{zip.Name: zip, pack.Name: pack}}))
	rows := []any{}
	for i := 1; i <= scene.Sequence; i++ {
		rows = append(rows, map[string]any{"sequence": i, "tag": fmt.Sprint("data-", i)})
	}
	history := asset("data-8", "history.json", JSON(map[string]any{"releases": rows}))
	asset("data-8", "planet-data.json", Sign(p.Private, map[string]any{"sequence": scene.Sequence, "schemaVersion": scene.SchemaVersion, "history": history, "packages": index}))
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
