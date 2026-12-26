package dist

import (
	"bytes"
	"crypto/ed25519"
	"errors"
	"fmt"
	"github.com/gofrs/flock"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func atomic(file string, b []byte) error {
	if prev, e := os.ReadFile(file); e == nil && bytes.Equal(prev, b) {
		return nil
	}
	dir := filepath.Dir(file)
	if e := os.MkdirAll(dir, 0755); e != nil {
		return e
	}
	f, e := os.CreateTemp(dir, ".tmp-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(b)
	if e == nil {
		e = f.Sync()
	}
	if err := f.Close(); e == nil {
		e = err
	}
	if e != nil {
		return e
	}
	if e = os.Chmod(f.Name(), 0644); e != nil {
		return e
	}
	return os.Rename(f.Name(), file)
}
func lock(file string) (func(), error) {
	if e := os.MkdirAll(filepath.Dir(file), 0755); e != nil {
		return nil, e
	}
	f := flock.New(file)
	ok, e := f.TryLock()
	if e != nil {
		return nil, fmt.Errorf("无法打开锁文件，请检查数据卷写入权限: %w", e)
	}
	if !ok {
		return nil, errors.New("任务已锁定")
	}
	return func() { f.Unlock() }, nil
}

type Publisher struct {
	Protocol   string // Empty selects v2. Only an explicit v1 request advances legacy releases.
	Repository string
	Policy
	Root        string
	Keys        []string
	Private     ed25519.PrivateKey
	Init, Dry   bool
	Only        string
	SkipCurrent bool
}

func (p Publisher) read(name string, v any) error {
	b, e := os.ReadFile(filepath.Join(p.Root, name))
	if e != nil {
		return e
	}
	_, e = decode(b, p.Keys, v, false)
	return e
}
func (p Publisher) history(id string) (History, error) {
	h := History{Project: id}
	e := p.read("projects/"+id+"/versions.json", &h)
	if e != nil {
		return h, e
	}
	if h.Project != id || len(h.Versions) == 0 {
		return h, corrupt
	}
	for i, r := range h.Versions {
		if r.Project != id || r.Revision != int64(i+1) || r.Path != fmt.Sprintf("%s/r%d.json", Dir(id, r.Version), r.Revision) {
			return h, corrupt
		}
		var m Manifest
		if e = p.read(r.Path, &m); e != nil || m.Ref() != r {
			return h, corrupt
		}
	}
	return h, nil
}
func (p Publisher) Verify() (Index, error) {
	var idx Index
	if e := p.read("projects.json", &idx); e != nil {
		return idx, e
	}
	// dist 只能包含带有有效签名的静态元数据，拒绝附带其它内容。
	if err := filepath.WalkDir(p.Root, func(name string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() || !strings.HasSuffix(name, ".json") {
			return corrupt
		}
		info, e := d.Info()
		if e != nil || info.Size() > 25<<20 {
			return corrupt
		}
		rel, e := filepath.Rel(p.Root, name)
		if e != nil {
			return e
		}
		var v map[string]any
		return p.read(rel, &v)
	}); err != nil {
		return idx, err
	}
	var ns Nodes
	if p.read("nodes.json", &ns) != nil || Sum(JSON(ns)) != idx.NodesHash || idx.Revision != ns.Revision {
		return idx, corrupt
	}
	for _, family := range []string{"ipv4", "ipv6"} {
		var subset Nodes
		if p.read("nodes/"+family+".json", &subset) != nil || subset.Revision != idx.Revision || subset.Family != family {
			return idx, corrupt
		}
	}
	for _, c := range idx.Projects {
		if !idRE.MatchString(c.ID) || !c.Enabled || retention(c.Keep) < 0 {
			return idx, corrupt
		}
		if c.Latest == nil {
			continue
		}
		h, e := p.history(c.ID)
		if e != nil {
			return idx, e
		}
		var last Ref
		if p.read("projects/"+c.ID+"/latest.json", &last) != nil || last != *c.Latest || last != h.Versions[len(h.Versions)-1] {
			return idx, corrupt
		}
		for _, r := range h.Versions {
			var m Manifest
			if p.read(Dir(c.ID, r.Version)+"/manifest.json", &m) != nil || m.Version != r.Version || m.Revision < r.Revision || m.Revision > int64(len(h.Versions)) || h.Versions[m.Revision-1] != m.Ref() {
				return idx, corrupt
			}
		}
	}
	return idx, p.verifyV2()
}
func (p Publisher) Publish(reg Registry) (Index, error) {
	return p.publish(reg, nil)
}

// PublishCatalog returns the selected protocol's catalog, including for dry runs.
func (p Publisher) PublishCatalog(reg Registry) (any, error) {
	if p.Protocol == "v1" {
		return p.Publish(reg)
	}
	var catalog v2Catalog
	_, err := p.publish(reg, &catalog)
	return catalog, err
}

func (p Publisher) publish(reg Registry, report *v2Catalog) (Index, error) {
	if p.Protocol != "" && p.Protocol != "v1" && p.Protocol != "v2" {
		return Index{}, errors.New("发布协议仅支持 v1 或 v2")
	}
	manualV1 := p.Protocol == "v1"
	if !p.Dry {
		unlock, e := lock(p.Root + ".lock")
		if e != nil {
			return Index{}, e
		}
		defer unlock()
	}
	batch, e := p.batchV2()
	if e != nil {
		return Index{}, e
	}
	old, e := p.Verify()
	if e != nil {
		if !p.Init || !os.IsNotExist(e) || batch.old.Revision != 0 {
			return old, fmt.Errorf("历史不可用: %w", e)
		}
		entries, err := os.ReadDir(p.Root)
		if len(entries) > 0 || err != nil && !os.IsNotExist(err) {
			return old, errors.New("拒绝覆盖已有历史")
		}
		old = Index{}
	}
	idx := Index{Revision: old.Revision, Projects: []Card{}, ConfigHash: Sum(JSON(reg))}
	ns := Nodes{Revision: old.Revision, Family: "all", Nodes: []Node{}}
	var failures []error
	pending := map[string]any{}
	active := map[string]bool{}
	legacy := map[string]bool{}
	for _, x := range reg.Projects {
		if !x.Enabled || x.Archived {
			continue
		}
		active[x.ID] = true
		if retention(x.Keep) < 0 || !idRE.MatchString(x.ID) || !Safe(x.ID) {
			return old, corrupt
		}
		card := Card{Basic: x.Basic, Type: x.Source.Type, Keep: new(retention(x.Keep))}
		h, e := p.history(x.ID)
		if e != nil && !os.IsNotExist(e) {
			return old, e
		}
		if len(h.Versions) > 0 {
			card.Latest = &h.Versions[len(h.Versions)-1]
		}
		h2, err := p.historyV2(x.ID)
		if err != nil {
			return old, err
		}
		if p.Only == "" || p.Only == x.ID {
			m, e := p.resolveProject(x, h2)
			if e == nil && card.Latest != nil && (manualV1 || len(h2.Versions) == 0) {
				e = checkSequence(x.Source, *card.Latest, m)
			}
			next := card
			files := map[string]any{}
			if e == nil && manualV1 {
				e = p.stage(m, h, &next, files, x.Source.Adapter == "planet-data" && x.Source.ExtractJSON)
			}
			if e == nil && !manualV1 {
				var updated v2History
				updated, e = p.stageV2(x, m, h2, batch)
				if e == nil {
					h2 = updated
				}
			}
			if e != nil {
				failures = append(failures, fmt.Errorf("%s: %w", x.ID, e))
			} else {
				card = next
				for path, value := range files {
					pending[path] = value
				}
			}
		}
		if !manualV1 && len(h2.Versions) > 0 {
			c := card
			c.Latest = &h2.Versions[len(h2.Versions)-1]
			batch.next.Projects = append(batch.next.Projects, v2Card{c, Sum(JSON(h2))})
		}
		if card.Latest != nil || manualV1 && (p.Only == "" || p.Only == x.ID) {
			legacy[x.ID] = true
			idx.Projects = append(idx.Projects, card)
		}
	}
	if p.Only != "" && !active[p.Only] {
		return old, errors.New("未启用项目")
	}
	for _, n := range reg.Nodes {
		if n.Enabled {
			n.V2Groups = nil
			n.Projects = slices.DeleteFunc(slices.Clone(n.Projects), func(id string) bool { return !legacy[id] })
			ns.Nodes = append(ns.Nodes, n)
		}
	}
	if github := githubSource(p.Repository, idx); github != nil {
		ns.Nodes = append(ns.Nodes, *github)
	}
	idx.NodesHash = Sum(JSON(ns))
	if !manualV1 {
		if e := p.commitV2(batch, reg); e != nil {
			return old, e
		}
		if report != nil {
			*report = batch.next
		}
	}
	if bytes.Equal(JSON(old), JSON(idx)) {
		if !p.Dry && len(batch.histories) > 0 {
			failures = append(failures, p.verifyV2())
		}
		return idx, errors.Join(failures...)
	}
	idx.Revision++
	ns.Revision++
	idx.NodesHash = Sum(JSON(ns))
	for _, fam := range []string{"ipv4", "ipv6"} {
		part := Nodes{ns.Revision, fam, []Node{}}
		for _, n := range ns.Nodes {
			if u := n.Endpoints[fam]; u != "" {
				n.Endpoints = map[string]string{fam: u}
				part.Nodes = append(part.Nodes, n)
			}
		}
		pending["nodes/"+fam+".json"] = part
	}
	if !p.Dry {
		if len(p.Private) != ed25519.PrivateKeySize {
			return old, errors.New("缺少发布密钥")
		}
		// 先写不可变修订，入口最后更新。
		for name, v := range pending {
			if strings.HasPrefix(filepath.Base(name), "r") {
				if e := atomic(filepath.Join(p.Root, name), Sign(p.Private, v)); e != nil {
					return old, e
				}
				delete(pending, name)
			}
		}
		for name, v := range pending {
			if e := atomic(filepath.Join(p.Root, name), Sign(p.Private, v)); e != nil {
				return old, e
			}
		}
		if e := atomic(filepath.Join(p.Root, "nodes.json"), Sign(p.Private, ns)); e != nil {
			return old, e
		}
		if e := atomic(filepath.Join(p.Root, "projects.json"), Sign(p.Private, idx)); e != nil {
			return old, e
		}
		if _, e := p.Verify(); e != nil {
			return old, e
		}
	}
	return idx, errors.Join(failures...)
}

// @github cannot collide with operator IDs. Its raw endpoint serves signed
// metadata only. Each Release URL comes from the exact signed file entry.
func githubSource(repo string, idx Index) *Node {
	n := Node{Basic: Basic{ID: "@github", Name: "GitHub Releases", Enabled: true}, Type: "github", Priority: 1000000, Endpoints: map[string]string{}}
	if validRepo(repo) {
		n.Endpoints["raw"] = "https://raw.githubusercontent.com/" + repo + "/dist"
	}
	for _, c := range idx.Projects {
		if c.Enabled && c.Latest != nil && c.Type == "github-release" {
			n.Projects = append(n.Projects, c.ID)
		}
	}
	if len(n.Projects) == 0 {
		return nil
	}
	return &n
}

// A revised manifest must preserve the bytes of every published path.
func compatibleFiles(prev, next Manifest, allowAdd bool) (map[string]bool, error) {
	if prev.Project != next.Project || prev.Version != next.Version || (!allowAdd && len(prev.Files) != len(next.Files)) {
		return nil, corrupt
	}
	files := make(map[string]File, len(next.Files))
	for _, f := range next.Files {
		files[f.Path] = f
	}
	old := make(map[string]bool, len(prev.Files))
	for _, f := range prev.Files {
		v, ok := files[f.Path]
		if !ok || v.Hash != f.Hash || v.Size != f.Size {
			return nil, errors.New("拒绝移除或覆盖同版文件")
		}
		old[f.Path] = true
	}
	return old, nil
}

func (p Publisher) stage(m Manifest, h History, card *Card, pending map[string]any, allowAdd bool) error {
	for i, r := range h.Versions {
		if !strings.EqualFold(r.Version, m.Version) {
			continue
		}
		if i != len(h.Versions)-1 && h.Versions[i+1].Version == m.Version {
			continue
		}
		if i != len(h.Versions)-1 || m.Version != r.Version {
			return errors.New("拒绝回退或版本冲突")
		}
		var prev Manifest
		if p.read(r.Path, &prev) != nil {
			return corrupt
		}
		if _, err := compatibleFiles(prev, m, allowAdd); err != nil {
			return err
		}
		m.Revision = r.Revision
		if m.Ref() == r {
			return nil
		}
	}
	m.Revision = int64(len(h.Versions) + 1)
	ref := m.Ref()
	card.Latest = &ref
	if _, e := os.Stat(filepath.Join(p.Root, ref.Path)); !os.IsNotExist(e) {
		return errors.New("历史修订已存在")
	}
	h.Versions = append(h.Versions, ref)
	pending[ref.Path] = m
	pending[Dir(m.Project, m.Version)+"/manifest.json"] = m
	pending["projects/"+m.Project+"/versions.json"] = h
	pending["projects/"+m.Project+"/latest.json"] = ref
	return nil
}
