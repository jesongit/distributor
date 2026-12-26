package schemas

import (
	"embed"
	"encoding/json"
	js "github.com/santhosh-tekuri/jsonschema/v6"
	"sync"
)

//go:embed *.v1.json *.v2.json
var files embed.FS
var cache sync.Map

func Validate(kind string, b []byte) error {
	name := kind + ".v1.json"
	if kind == "release" {
		name = "release.v2.json"
	}
	s, ok := cache.Load(name)
	if !ok {
		c := js.NewCompiler()
		raw, e := files.ReadFile(name)
		if e != nil {
			return e
		}
		var doc any
		if e = json.Unmarshal(raw, &doc); e != nil {
			return e
		}
		if e = c.AddResource(name, doc); e != nil {
			return e
		}
		s, e = c.Compile(name)
		if e != nil {
			return e
		}
		cache.Store(name, s)
	}
	var v any
	if e := json.Unmarshal(b, &v); e != nil {
		return e
	}
	return s.(*js.Schema).Validate(v)
}
