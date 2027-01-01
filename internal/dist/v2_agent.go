package dist

import (
	"bytes"
	"distributor/schemas"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

const v2API = "api/v2/"

func parallelV2[T any](items []T, limit int, fn func(T) error) error {
	var wg sync.WaitGroup
	jobs := make(chan T)
	errs := make(chan error, 1)
	for range min(max(1, limit), len(items)) {
		wg.Go(func() {
			for item := range jobs {
				if e := fn(item); e != nil {
					select {
					case errs <- e:
					default:
					}
					return
				}
			}
		})
	}
	for _, item := range items {
		select {
		case jobs <- item:
		case e := <-errs:
			close(jobs)
			wg.Wait()
			return e
		}
	}
	close(jobs)
	wg.Wait()
	close(errs)
	return <-errs
}

type v2Snapshot struct {
	release  v2Release
	manifest Manifest
}
type v2Set struct {
	catalog   v2Catalog
	files     map[string][]byte
	snapshots map[string]v2Snapshot
}

// Verify the entire metadata graph before making the new catalog visible.
func loadV2(raw []byte, keys []string, read v2Read) (v2Set, error) {
	cat, e := parseV2Catalog(raw, keys)
	set := v2Set{cat, map[string][]byte{}, map[string]v2Snapshot{}}
	if e != nil {
		return set, e
	}
	capture := func(name string) ([]byte, error) {
		b, e := read(name)
		if e == nil {
			set.files[name] = b
		}
		return b, e
	}
	for _, c := range cat.Projects {
		hist, e := capture(v2Hist(c.ID))
		if e != nil {
			return set, e
		}
		h, e := parseV2History(hist, keys, c.ID)
		if e != nil || Sum(JSON(h)) != c.HistoryHash || h.Versions[len(h.Versions)-1] != *c.Latest {
			return set, corrupt
		}
		r, m, e := readV2(*c.Latest, keys, nil, capture)
		if e != nil {
			return set, e
		}
		set.snapshots[c.ID] = v2Snapshot{r, m}
	}
	return set, nil
}

func selectV2(s v2Snapshot, groups []string, policy Policy) (Manifest, []string, error) {
	all := s.release.groups()
	if len(groups) == 0 {
		groups = all
	}
	for _, g := range groups {
		if !slices.Contains(all, g) {
			return Manifest{}, nil, errors.New("清单中缺少指定资源组")
		}
	}
	m := s.manifest
	m.Files = nil
	seen := map[string]bool{}
	for _, f := range s.manifest.Files {
		if !slices.Contains(groups, f.Group) || seen[f.Hash] {
			continue
		}
		seen[f.Hash] = true
		for _, url := range f.Sources {
			if policy.Allow(url) != nil {
				return m, nil, denied
			}
		}
		f.Path = v2Object(m.Project, f.Hash)
		m.Files = append(m.Files, f)
	}
	if len(m.Files) == 0 {
		return m, nil, corrupt
	}
	return m, groups, nil
}

func parseReady(b []byte, id, node string) (v2Ready, error) {
	var r v2Ready
	if json.Unmarshal(b, &r) != nil || r.Protocol != 2 || r.Node != node || !v2RefValid(id, r.Ref) || len(r.Groups) == 0 {
		return r, corrupt
	}
	return r, nil
}
func (r v2Ready) accept(next Ref) error {
	if r.Revision > next.Revision || r.Revision == next.Revision && r.Ref != next {
		return corrupt
	}
	return nil
}

func (a *Agent) localV2(name string) ([]byte, error) { return os.ReadFile(a.public(v2API + name)) }
func (a *Agent) exposeV2(files map[string]string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, v := range files {
		a.paths["/"+k] = v
	}
}
func (a *Agent) restoreV2() error {
	raw, e := a.localV2("catalog.json")
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	set, e := loadV2(raw, a.Keys, func(name string) ([]byte, error) {
		if strings.HasSuffix(name, "/history.json") {
			cat, err := parseV2Catalog(raw, a.Keys)
			if err != nil {
				return nil, err
			}
			for _, card := range cat.Projects {
				if v2Hist(card.ID) == name {
					return os.ReadFile(filepath.Join(a.Data, "v2-history", card.HistoryHash))
				}
			}
		}
		return a.localV2(name)
	})
	if e != nil {
		return e
	}
	paths := map[string]string{v2API + "catalog.json": ""}
	for name, b := range set.files {
		if strings.HasSuffix(name, "/history.json") {
			if err := atomic(a.public(v2API+name), b); err != nil {
				return err
			}
		}
		paths[v2API+name] = ""
	}
	entries, e := os.ReadDir(a.public("v2/ready"))
	if e != nil && !os.IsNotExist(e) {
		return e
	}
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok || !idRE.MatchString(id) || !Safe(id) {
			continue
		}
		b, e := os.ReadFile(a.public(v2Pointer(id)))
		if e != nil {
			return e
		}
		ready, e := parseReady(b, id, a.ID)
		if e != nil {
			return e
		}
		r, m, e := readV2(ready.Ref, a.Keys, nil, func(name string) ([]byte, error) {
			paths[v2API+name] = ""
			return a.localV2(name)
		})
		if e != nil {
			return e
		}
		objects, _, e := selectV2(v2Snapshot{r, m}, ready.Groups, a.policy())
		if e != nil {
			return e
		}
		for _, f := range objects.Files {
			if !valid(a.public(f.Path), f.Hash, f.Size) {
				return corrupt
			}
			paths[f.Path] = f.Hash
		}
		// A previous activation may be partially retired after an interrupted
		// cleanup. Restore only intact, signed objects, never a directory listing.
		for _, prior := range ready.Previous {
			if prior.Project != id || prior.Revision >= ready.Revision {
				return corrupt
			}
			_, old, err := readV2(prior.Ref, a.Keys, nil, a.localV2)
			if err != nil {
				continue
			}
			for _, f := range old.Files {
				path := v2Object(id, f.Hash)
				if paths[path] == "" && slices.Contains(prior.Groups, f.Group) && valid(a.public(path), f.Hash, f.Size) {
					paths[path] = f.Hash
				}
			}
		}
		paths[v2Pointer(id)] = ""
	}
	a.exposeV2(paths)
	return nil
}

func (a *Agent) syncV2() error {
	var best v2Catalog
	cached, e := a.localV2("catalog.json")
	if e == nil {
		best, e = parseV2Catalog(cached, a.Keys)
		if e != nil {
			return e
		}
	} else if !os.IsNotExist(e) {
		return e
	}
	var raw []byte
	var roots []string
	var invalid bool
	for _, root := range a.Roots {
		base := strings.TrimRight(root, "/") + "/" + v2API
		b, e := a.policy().Read(base + "catalog.json")
		if e != nil {
			continue
		}
		cat, e := parseV2Catalog(b, a.Keys)
		if e != nil {
			invalid = true
			continue
		}
		if cat.Revision < best.Revision {
			continue
		}
		if e = advanceV2(best, cat); e != nil {
			return e
		}
		if cat.Revision > best.Revision {
			roots = nil
		}
		roots = append(roots, base)
		raw, best = b, cat
	}
	if raw == nil {
		if best.Revision > 0 || a.RequireV2 || invalid {
			return errors.New("没有可信且足够新的 v2 目录")
		}
		return nil // legacy-only site
	}
	same := bytes.Equal(raw, cached)
	read := func(name string) ([]byte, error) {
		if same || !strings.HasSuffix(name, "/history.json") {
			if b, e := a.localV2(name); e == nil {
				if !strings.Contains(name, "/index/") || strings.HasSuffix(name, "/"+Sum(b)+".json") {
					return b, nil
				}
			}
		}
		for _, base := range roots {
			if b, e := a.policy().Read(base + name); e == nil {
				return b, nil
			}
		}
		return nil, errors.New("无法获取 v2 元数据")
	}
	// Fetch immutable shards with the node's concurrency limit. Authenticate
	// the release and bound the aggregate size before scheduling any requests.
	fetched := map[string][]byte{}
	for _, card := range best.Projects {
		ref := *card.Latest
		data, err := read(ref.Path)
		if err != nil {
			return err
		}
		var release v2Release
		if h, err := decode(data, a.Keys, &release, false); err != nil || h != ref.Hash || release.ref() != ref || schemas.Validate("release", JSON(release)) != nil {
			return corrupt
		}
		fetched[ref.Path] = data
		parts := slices.Clone(release.Sources)
		for _, g := range release.Groups {
			parts = append(parts, g.Indexes...)
		}
		budget := maxMeta
		for _, i := range parts {
			budget -= i.Size
			if budget < 0 {
				return corrupt
			}
		}
		var mu sync.Mutex
		if err = parallelV2(parts, a.Concurrency, func(i v2Index) error {
			name := v2Part(card.ID, i.Hash)
			b, e := read(name)
			if e != nil || len(b) != i.Size || Sum(b) != i.Hash {
				return corrupt
			}
			mu.Lock()
			fetched[name] = b
			mu.Unlock()
			return nil
		}); err != nil {
			return err
		}
	}
	set, e := loadV2(raw, a.Keys, func(name string) ([]byte, error) {
		if b, ok := fetched[name]; ok {
			return b, nil
		}
		return read(name)
	})
	if e != nil {
		return e
	}
	paths := map[string]string{v2API + "catalog.json": ""}
	for _, card := range best.Projects {
		if err := atomic(filepath.Join(a.Data, "v2-history", card.HistoryHash), set.files[v2Hist(card.ID)]); err != nil {
			return err
		}
	}
	for name, b := range set.files {
		if e = atomic(a.public(v2API+name), b); e != nil {
			return e
		}
		paths[v2API+name] = ""
	}
	if e = atomic(a.public(v2API+"catalog.json"), raw); e != nil {
		return e
	}
	a.exposeV2(paths)
	allowed := a.allowedProjects(Nodes{Nodes: best.Nodes})
	var remote map[string][]string
	for _, n := range best.Nodes {
		if n.ID == a.ID && !a.Private {
			remote = n.V2Groups
		}
	}
	var errs []error
	for _, card := range best.Projects {
		if slices.Contains(allowed, card.ID) {
			groups := remote[card.ID]
			if local, ok := a.V2Groups[card.ID]; ok {
				if len(groups) == 0 {
					groups = local
				} else {
					groups = slices.DeleteFunc(slices.Clone(groups), func(g string) bool { return !slices.Contains(local, g) })
				}
				if len(groups) == 0 {
					errs = append(errs, fmt.Errorf("%s 未授权任何 v2 资源组", card.ID))
					continue
				}
			}
			if e := a.installV2(set.snapshots[card.ID], groups, best.Nodes); e != nil {
				errs = append(errs, fmt.Errorf("%s: %w", card.ID, e))
			}
		}
	}
	return errors.Join(errs...)
}

func (a *Agent) installV2(s v2Snapshot, requested []string, nodes []Node) error {
	ref := s.release.ref()
	id := ref.Project
	objects, groups, e := selectV2(s, requested, a.policy())
	if e != nil {
		return e
	}
	name := v2Pointer(id)
	var prev v2Ready
	if b, e := os.ReadFile(a.public(name)); e == nil {
		prev, e = parseReady(b, id, a.ID)
		if e != nil || prev.accept(ref) != nil {
			return corrupt
		}
	} else if !os.IsNotExist(e) {
		return e
	}
	need := objects
	need.Files = nil
	paths := map[string]string{name: ""}
	for _, f := range objects.Files {
		paths[f.Path] = f.Hash
		if !valid(a.public(f.Path), f.Hash, f.Size) {
			need.Files = append(need.Files, f)
		}
	}
	if len(need.Files) == 0 && prev.Ref == ref && slices.Equal(prev.Groups, groups) {
		return nil
	}
	if e = a.space(need); e != nil {
		return e
	}
	tmp, e := os.MkdirTemp(a.Data, ".v2-stage-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(tmp)
	if e = a.materializeV2(need, tmp, ref, nodes, a.ID); e != nil {
		return e
	}
	for _, f := range need.Files {
		dst := a.public(f.Path)
		if e = os.MkdirAll(filepath.Dir(dst), 0755); e != nil {
			return e
		}
		if e = os.Link(filepath.Join(tmp, f.Path), dst); e != nil && (!os.IsExist(e) || !valid(dst, f.Hash, f.Size)) {
			return corrupt
		}
	}
	ready := readyV2(a.ID, ref, groups, "", objects, need, prev)
	if e = atomic(a.public(name), JSON(ready)); e != nil {
		return e
	}
	a.exposeV2(paths)
	fmt.Fprintf(os.Stderr, "%s v2 %s 就绪，新增 %d，复用 %d\n", id, ref.Version, len(need.Files), len(objects.Files)-len(need.Files))
	return nil
}
