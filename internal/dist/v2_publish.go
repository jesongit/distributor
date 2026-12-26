package dist

import (
	"bytes"
	"crypto/ed25519"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func (p Publisher) resolveProject(x Project, h v2History) (Manifest, error) {
	if p.Protocol != "v1" && len(h.Versions) > 0 {
		_, m, e := readV2(h.Versions[len(h.Versions)-1], p.Keys, nil, p.readV2)
		if e != nil {
			return Manifest{}, e
		}
		p.previous = m.Files
	}
	return p.resolve(x)
}

// The existing CLI --out names api/v1. Never infer a sibling from an
// arbitrary output directory or write v2 metadata below the v1 tree.
func (p Publisher) v2Root() string {
	root := filepath.Clean(p.Root)
	if filepath.Base(root) == "v1" {
		return filepath.Join(filepath.Dir(root), "v2")
	}
	return root + ".v2"
}
func (p Publisher) readV2(name string) ([]byte, error) {
	return os.ReadFile(filepath.Join(p.v2Root(), name))
}
func (p Publisher) catalogV2() (v2Catalog, error) {
	b, e := p.readV2("catalog.json")
	if os.IsNotExist(e) {
		if _, err := os.Stat(p.v2Root()); os.IsNotExist(err) {
			return v2Catalog{}, nil
		}
		return v2Catalog{}, corrupt
	}
	if e != nil {
		return v2Catalog{}, e
	}
	return parseV2Catalog(b, p.Keys)
}
func parseV2History(raw []byte, keys []string, id string) (v2History, error) {
	var h v2History
	sum, e := decode(raw, keys, &h, false)
	if e != nil || sum != Sum(JSON(h)) || h.Protocol != 2 || h.Kind != "history" || h.Project != id || len(h.Versions) == 0 {
		return h, corrupt
	}
	for i, ref := range h.Versions {
		if !v2RefValid(id, ref) || ref.Revision != int64(i+1) {
			return h, corrupt
		}
	}
	return h, nil
}
func (p Publisher) historyV2(id string) (v2History, error) {
	b, e := p.readV2(v2Hist(id))
	if os.IsNotExist(e) {
		return v2History{2, "history", History{Project: id}}, nil
	}
	if e != nil {
		return v2History{}, e
	}
	return parseV2History(b, p.Keys, id)
}
func (p Publisher) verifyV2() error {
	cat, e := p.catalogV2()
	if e != nil {
		return e
	}
	marker := filepath.Join(p.Root, "v2.json")
	if cat.Revision == 0 {
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			return errors.New("v2 历史缺失")
		}
		return nil
	}
	var flag map[string]string
	if p.read("v2.json", &flag) != nil || flag["catalog"] != "/api/v2/catalog.json" {
		return corrupt
	}
	// Validate disabled projects too. Only metadata reached through a signed
	// history can be included in the static artifact.
	known := map[string]bool{"catalog.json": true}
	read := func(name string) ([]byte, error) { known[name] = true; return p.readV2(name) }
	for _, card := range cat.Projects {
		h, e := p.historyV2(card.ID)
		if e != nil || len(h.Versions) == 0 || h.Versions[len(h.Versions)-1] != *card.Latest || Sum(JSON(h)) != card.HistoryHash {
			return corrupt
		}
	}
	dirs, e := os.ReadDir(filepath.Join(p.v2Root(), "projects"))
	if e != nil && !os.IsNotExist(e) {
		return e
	}
	for _, dir := range dirs {
		id := dir.Name()
		if !dir.IsDir() || !idRE.MatchString(id) || !Safe(id) {
			return corrupt
		}
		h, e := p.historyV2(id)
		if e != nil || len(h.Versions) == 0 {
			return corrupt
		}
		known[v2Hist(id)] = true
		for _, ref := range h.Versions {
			if _, _, e := readV2(ref, p.Keys, nil, read); e != nil {
				return fmt.Errorf("v2 %s: %w", ref.Path, e)
			}
		}
	}
	return filepath.WalkDir(p.v2Root(), func(path string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.IsDir() {
			return nil
		}
		rel, e := filepath.Rel(p.v2Root(), path)
		if e != nil || !d.Type().IsRegular() || !known[filepath.ToSlash(rel)] {
			return corrupt
		}
		return nil
	})
}

type v2Batch struct {
	old, next v2Catalog
	immutable map[string][]byte
	histories map[string][]byte
}

func (p Publisher) batchV2() (*v2Batch, error) {
	old, e := p.catalogV2()
	return &v2Batch{old, v2Catalog{2, "catalog", old.Revision, []v2Card{}, []Node{}}, map[string][]byte{}, map[string][]byte{}}, e
}
func (p Publisher) stageV2(x Project, m Manifest, h v2History, batch *v2Batch) (v2History, error) {
	m.Revision = int64(len(h.Versions) + 1)
	for i, r := range h.Versions {
		if !strings.EqualFold(r.Version, m.Version) {
			continue
		}
		if i < len(h.Versions)-1 && h.Versions[i+1].Version == m.Version {
			continue
		}
		if i != len(h.Versions)-1 || m.Version != r.Version {
			return h, errors.New("v2 拒绝回退或版本冲突")
		}
		_, prev, e := readV2(r, p.Keys, nil, p.readV2)
		if e != nil {
			return h, e
		}
		if _, e = compatibleFiles(prev, m, false); e != nil {
			return h, e
		}
		m.Revision = r.Revision
		rel, _, e := buildV2(m)
		if e != nil || rel.ref() == r {
			return h, e
		}
		m.Revision++
	}
	if len(h.Versions) > 0 {
		if e := checkSequence(x.Source, h.Versions[len(h.Versions)-1], m); e != nil {
			return h, e
		}
	}
	rel, parts, e := buildV2(m)
	if e != nil {
		return h, e
	}
	ref := rel.ref()
	if _, e = p.readV2(ref.Path); !os.IsNotExist(e) {
		return h, corrupt
	}
	h.Versions = append(h.Versions, ref)
	if !p.Dry {
		if len(p.Private) != ed25519.PrivateKeySize {
			return h, errors.New("缺少发布密钥")
		}
		for k, b := range parts {
			batch.immutable[k] = b
		}
		batch.immutable[ref.Path] = Sign(p.Private, rel)
		batch.histories[v2Hist(x.ID)] = Sign(p.Private, h)
	}
	return h, nil
}
func (p Publisher) commitV2(batch *v2Batch, reg Registry) error {
	cat := &batch.next
	if len(cat.Projects) == 0 && cat.Revision == 0 {
		return nil
	}
	active := map[string]bool{}
	for _, c := range cat.Projects {
		active[c.ID] = true
	}
	for _, n := range reg.Nodes {
		if !n.Enabled {
			continue
		}
		n.Projects = slices.DeleteFunc(slices.Clone(n.Projects), func(id string) bool { return !active[id] })
		cat.Nodes = append(cat.Nodes, n)
	}
	if bytes.Equal(JSON(cat), JSON(batch.old)) {
		return nil
	}
	cat.Revision++
	if e := advanceV2(batch.old, *cat); e != nil {
		return e
	}
	if p.Dry {
		return nil
	}
	if len(p.Private) != ed25519.PrivateKeySize {
		return errors.New("缺少发布密钥")
	}
	raw := Sign(p.Private, cat)
	if _, e := parseV2Catalog(raw, p.Keys); e != nil {
		return e
	}
	// Preflight reconstruction before writing a single shard.
	if _, e := loadV2(raw, p.Keys, func(name string) ([]byte, error) {
		if b, ok := batch.immutable[name]; ok {
			return b, nil
		}
		if b, ok := batch.histories[name]; ok {
			return b, nil
		}
		return p.readV2(name)
	}); e != nil {
		return e
	}
	for name, b := range batch.immutable {
		old, e := p.readV2(name)
		if e == nil && !bytes.Equal(old, b) || e != nil && !os.IsNotExist(e) {
			return corrupt
		}
		if e = atomic(filepath.Join(p.v2Root(), name), b); e != nil {
			return e
		}
	}
	for name, b := range batch.histories {
		if e := atomic(filepath.Join(p.v2Root(), name), b); e != nil {
			return e
		}
	}
	if e := atomic(filepath.Join(p.v2Root(), "catalog.json"), raw); e != nil {
		return e
	}
	return atomic(filepath.Join(p.Root, "v2.json"), Sign(p.Private, map[string]string{"catalog": "/api/v2/catalog.json"}))
}
