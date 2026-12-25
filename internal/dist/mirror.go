package dist

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Only current, verified public metadata is mirrored. Never expose an upstream
// directory, the local binding or a file selected by a request parameter.
type mirror struct {
	slot   string
	digest string
	paths  map[string]string
}

func copyCatalog(keys []string, idx Index, read func(string) ([]byte, error), put func(string, []byte) error) error {
	// Publish the directory pair last. Fixed revision manifests can be large,
	// so verify and write one project at a time.
	for _, c := range idx.Projects {
		if c.Latest == nil {
			continue
		}
		r := *c.Latest
		if !c.Enabled || !idRE.MatchString(c.ID) || r.Project != c.ID || r.Revision < 1 || r.Path != fmt.Sprintf("%s/r%d.json", Dir(c.ID, r.Version), r.Revision) {
			return corrupt
		}
		raw, err := read(r.Path)
		if err != nil {
			return err
		}
		var m Manifest
		if h, e := decode(raw, keys, &m, false); e != nil || h != r.Hash || m.Ref() != r {
			return corrupt
		}
		if err = put(r.Path, raw); err != nil {
			return err
		}
		name := "projects/" + c.ID + "/latest.json"
		raw, err = read(name)
		if err != nil {
			return err
		}
		var ref Ref
		if _, e := decode(raw, keys, &ref, false); e != nil || ref != r {
			return corrupt
		}
		if err = put(name, raw); err != nil {
			return err
		}
	}
	raw, err := read("nodes.json")
	if err != nil {
		return err
	}
	var ns Nodes
	if h, e := decode(raw, keys, &ns, false); e != nil || h != idx.NodesHash || ns.Revision != idx.Revision || ns.Family != "all" {
		return corrupt
	}
	if err = put("nodes.json", raw); err != nil {
		return err
	}
	raw, err = read("projects.json")
	if err != nil {
		return err
	}
	var check Index
	if _, e := decode(raw, keys, &check, false); e != nil || !bytes.Equal(JSON(check), JSON(idx)) {
		return corrupt
	}
	return put("projects.json", raw)
}

func (a *Agent) mirrorDir(slot string) string {
	return filepath.Join(a.Data, ".distributor-catalog", slot)
}
func (a *Agent) restoreMirror() error {
	data, err := os.ReadFile(a.mirrorDir("active"))
	if os.IsNotExist(err) {
		return nil
	}
	slot := string(data)
	if err != nil || (slot != "a" && slot != "b") {
		return corrupt
	}
	read := func(name string) ([]byte, error) { return os.ReadFile(filepath.Join(a.mirrorDir(slot), name)) }
	raw, err := read("projects.json")
	if err != nil {
		return err
	}
	var idx Index
	if _, err = decode(raw, a.Keys, &idx, false); err != nil {
		return err
	}
	next := mirror{slot, Sum(JSON(idx)), map[string]string{}}
	if err = copyCatalog(a.Keys, idx, read, func(name string, b []byte) error {
		next.paths[name] = Sum(b)
		return nil
	}); err != nil {
		return err
	}
	a.mirror = next
	return nil
}

func (a *Agent) syncMirror(cat catalog) error {
	digest := Sum(JSON(cat.best))
	if a.mirror.digest == digest {
		return nil
	}
	slot := "a"
	if a.mirror.slot == "a" {
		slot = "b"
	}
	next := mirror{slot, digest, map[string]string{}}
	dir := a.mirrorDir(slot)
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	local := map[string]string{}
	status := a.Status()
	for _, c := range cat.best.Projects {
		if c.Latest != nil && status.Projects[c.ID].Ref == *c.Latest {
			local[c.Latest.Path] = a.public(Dir(c.ID, c.Latest.Version) + "/manifest.json")
		}
	}
	read := func(name string) ([]byte, error) {
		switch name {
		case "projects.json":
			return cat.raw, nil
		case "nodes.json":
			return cat.signedNodes, nil
		}
		// Reuse signed manifests from the verified local installation, including
		// cold starts from release bundles. No need to download them again.
		if file, ok := local[name]; ok {
			if b, e := os.ReadFile(file); e == nil {
				return b, nil
			}
		}
		if hash, ok := a.mirror.paths[name]; ok && !strings.HasSuffix(name, "/latest.json") {
			if b, e := os.ReadFile(filepath.Join(a.mirrorDir(a.mirror.slot), name)); e == nil && Sum(b) == hash {
				return b, nil
			}
		}
		seen := map[string]bool{}
		var last error
		for _, base := range append([]string{cat.origin}, a.Roots...) {
			if base != cat.origin {
				base = strings.TrimRight(base, "/") + "/api/v1/"
			}
			if seen[base] {
				continue
			}
			seen[base] = true
			b, e := a.policy().Read(base + name)
			if e == nil {
				return b, nil
			}
			last = e
		}
		return nil, fmt.Errorf("%s: %w", name, last)
	}
	if err := copyCatalog(a.Keys, cat.best, read, func(name string, b []byte) error {
		next.paths[name] = Sum(b)
		return atomic(filepath.Join(dir, name), b)
	}); err != nil {
		return err
	}
	if err := atomic(a.mirrorDir("active"), []byte(slot)); err != nil {
		return err
	}
	a.mu.Lock()
	a.mirror = next
	a.mu.Unlock()
	return nil
}

func (p Publisher) pushCatalog(b bucket, idx Index) error {
	const prefix = "api/v1/"
	obj, err := b.read(prefix + "projects.json")
	if err == nil {
		old, e := io.ReadAll(io.LimitReader(obj, maxMeta+1))
		obj.Close()
		var prev Index
		if e != nil || len(old) > maxMeta {
			return corrupt
		}
		if _, e = decode(old, p.Keys, &prev, false); e != nil || prev.Revision > idx.Revision {
			return corrupt
		}
		if prev.Revision == idx.Revision {
			if !bytes.Equal(JSON(prev), JSON(idx)) {
				return corrupt
			}
			if p.SkipCurrent {
				return nil
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return copyCatalog(p.Keys, idx, func(name string) ([]byte, error) {
		return os.ReadFile(filepath.Join(p.Root, name))
	}, func(name string, raw []byte) error {
		if strings.HasPrefix(name, "projects/") && !strings.HasSuffix(name, "/latest.json") {
			return b.put(prefix+name, bytes.NewReader(raw), Sum(raw), true)
		}
		return b.meta(prefix+name, raw)
	})
}
