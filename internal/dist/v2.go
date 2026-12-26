package dist

import (
	"bytes"
	"distributor/schemas"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// V2 signs a complete snapshot. The source index is separate so that changes
// in archive URLs do not invalidate the logical file indexes.
type v2Catalog struct {
	Protocol int      `json:"protocol"`
	Kind     string   `json:"kind"`
	Revision int64    `json:"revision"`
	Projects []v2Card `json:"projects"`
	Nodes    []Node   `json:"nodes"`
}
type v2Card struct {
	Card
	HistoryHash string `json:"history_sha256"`
}
type v2History struct {
	Protocol int    `json:"protocol"`
	Kind     string `json:"kind"`
	History
}
type v2Index struct {
	Prefix string `json:"prefix"`
	Hash   string `json:"sha256"`
	Size   int    `json:"size"`
}
type v2Group struct {
	ID      string    `json:"id"`
	Indexes []v2Index `json:"indexes"`
}
type v2Release struct {
	Protocol int       `json:"protocol"`
	Kind     string    `json:"kind"`
	Project  string    `json:"project"`
	Version  string    `json:"version"`
	Revision int64     `json:"revision"`
	Groups   []v2Group `json:"groups"`
	Sources  []v2Index `json:"sources"`
}
type v2File struct {
	Path string `json:"path"`
	Hash string `json:"sha256"`
	Size int64  `json:"size"`
}
type v2Source struct {
	Hash    string   `json:"sha256"`
	Sources []string `json:"sources"`
	Archive *Archive `json:"archive,omitempty"`
}
type v2Ready struct {
	Protocol int    `json:"protocol"`
	Node     string `json:"node"`
	Ready
	Groups    []string     `json:"groups"`
	Inventory string       `json:"inventory_sha256,omitempty"`
	Added     int          `json:"added_objects"`
	Reused    int          `json:"reused_objects"`
	Bytes     int64        `json:"added_bytes"`
	Previous  []v2Previous `json:"previous,omitempty"`
}

func readyV2(node string, ref Ref, groups []string, inventory string, all, need Manifest, prior v2Ready) v2Ready {
	r := v2Ready{Protocol: 2, Node: node, Ready: Ready{ref, time.Now().UTC()}, Groups: groups, Inventory: inventory, Added: len(need.Files), Reused: len(all.Files) - len(need.Files)}
	r.Previous = prior.Previous
	if prior.Revision > 0 && prior.Ref != ref {
		r.Previous = append([]v2Previous{{prior.Ref, prior.Groups, r.Time}}, r.Previous...)
	}
	for _, f := range need.Files {
		r.Bytes += f.Size
	}
	return r
}

type v2Read func(string) ([]byte, error)

var digestRE = regexp.MustCompile("^[0-9a-f]{64}$")

func v2Object(id, h string) string       { return "v2/objects/" + id + "/sha256/" + h[:2] + "/" + h }
func v2Pointer(id string) string         { return "v2/ready/" + id + ".json" }
func v2Part(id, h string) string         { return "projects/" + id + "/index/" + h + ".json" }
func v2Hist(id string) string            { return "projects/" + id + "/history.json" }
func v2Path(id string, rev int64) string { return fmt.Sprintf("projects/%s/releases/%d.json", id, rev) }
func (r v2Release) ref() Ref {
	return Ref{r.Project, r.Version, r.Revision, Sum(JSON(r)), v2Path(r.Project, r.Revision)}
}
func (r v2Release) groups() []string {
	out := make([]string, 0, len(r.Groups))
	for _, g := range r.Groups {
		out = append(out, g.ID)
	}
	return out
}
func v2RefValid(id string, r Ref) bool {
	return r.Project == id && idRE.MatchString(id) && Safe(id) && r.Version != "" && r.Revision > 0 && r.Revision <= 1<<53-1 && digestRE.MatchString(r.Hash) && r.Path == v2Path(id, r.Revision)
}

func parseV2Catalog(raw []byte, keys []string) (v2Catalog, error) {
	var c v2Catalog
	hash, e := decode(raw, keys, &c, false)
	if e != nil || hash != Sum(JSON(c)) || c.Kind != "catalog" || c.Protocol != 2 || c.Revision < 1 || c.Revision > 1<<53-1 {
		return c, corrupt
	}
	seen := map[string]bool{}
	for _, x := range c.Projects {
		if !x.Enabled || seen[x.ID] || x.Latest == nil || !v2RefValid(x.ID, *x.Latest) || !digestRE.MatchString(x.HistoryHash) || retention(x.Keep) < 0 {
			return c, corrupt
		}
		seen[x.ID] = true
	}
	nodes := map[string]bool{}
	for _, n := range c.Nodes {
		if !n.Enabled || nodes[n.ID] || !idRE.MatchString(n.ID) || !Safe(n.ID) {
			return c, corrupt
		}
		nodes[n.ID] = true
		for _, id := range n.Projects {
			if !seen[id] {
				return c, corrupt
			}
		}
	}
	return c, nil
}
func advanceV2(old, next v2Catalog) error {
	if next.Revision < old.Revision || next.Revision == old.Revision && !bytes.Equal(JSON(old), JSON(next)) {
		return corrupt
	}
	for _, x := range next.Projects {
		for _, p := range old.Projects {
			if p.ID == x.ID && (x.Latest.Revision < p.Latest.Revision || x.Latest.Revision == p.Latest.Revision && (*x.Latest != *p.Latest || x.HistoryHash != p.HistoryHash)) {
				return corrupt
			}
		}
	}
	return nil
}

// Partition by stable hash prefixes, not by offset in a sorted array.
func splitV2[T any](id, prefix string, items []T, key func(T) string, parts map[string][]byte) ([]v2Index, error) {
	raw := JSON(items)
	if len(items) <= 1024 && len(raw) <= 512<<10 {
		h := Sum(raw)
		parts[v2Part(id, h)] = raw
		return []v2Index{{prefix, h, len(raw)}}, nil
	}
	if len(prefix) >= 64 || len(items) < 2 {
		return nil, corrupt
	}
	groups := map[byte][]T{}
	for _, item := range items {
		k := key(item)[len(prefix)]
		groups[k] = append(groups[k], item)
	}
	var out []v2Index
	for _, k := range []byte("0123456789abcdef") {
		if len(groups[k]) == 0 {
			continue
		}
		refs, e := splitV2(id, prefix+string(k), groups[k], key, parts)
		if e != nil {
			return nil, e
		}
		out = append(out, refs...)
	}
	return out, nil
}

func buildV2(m Manifest) (v2Release, map[string][]byte, error) {
	r := v2Release{Protocol: 2, Kind: "release", Project: m.Project, Version: m.Version, Revision: m.Revision}
	parts := map[string][]byte{}
	byGroup := map[string][]v2File{}
	sources := map[string]v2Source{}
	var names []string
	for _, f := range m.Files {
		group := f.Group
		if group == "" {
			group = "default"
		}
		if _, ok := byGroup[group]; !ok {
			names = append(names, group)
		}
		byGroup[group] = append(byGroup[group], v2File{f.Path, f.Hash, f.Size})
		if prev, ok := sources[f.Hash]; !ok || prev.Archive != nil && f.Archive == nil {
			sources[f.Hash] = v2Source{f.Hash, f.Sources, f.Archive}
		}
	}
	slices.Sort(names)
	for _, name := range names {
		refs, e := splitV2(m.Project, "", byGroup[name], func(f v2File) string { return Sum([]byte(f.Path)) }, parts)
		if e != nil {
			return r, nil, e
		}
		r.Groups = append(r.Groups, v2Group{name, refs})
	}
	recipes := make([]v2Source, 0, len(sources))
	for _, s := range sources {
		recipes = append(recipes, s)
	}
	slices.SortFunc(recipes, func(a, b v2Source) int { return strings.Compare(a.Hash, b.Hash) })
	var e error
	r.Sources, e = splitV2(m.Project, "", recipes, func(s v2Source) string { return s.Hash }, parts)
	if len(JSON(r)) > 17<<20 {
		return r, nil, corrupt
	}
	return r, parts, e
}

// Always derive storage keys locally. Only signed references can select a
// release, and only hash-checked index bytes can select data objects.
func readV2(ref Ref, keys []string, policy *Policy, read v2Read) (v2Release, Manifest, error) {
	var r v2Release
	var m Manifest
	if !v2RefValid(ref.Project, ref) {
		return r, m, corrupt
	}
	b, e := read(ref.Path)
	if e != nil {
		return r, m, e
	}
	if h, e := decode(b, keys, &r, false); e != nil || h != ref.Hash || r.ref() != ref || r.Protocol != 2 || r.Kind != "release" {
		return r, m, corrupt
	}
	if e = schemas.Validate("release", JSON(r)); e != nil {
		return r, m, corrupt
	}
	budget := maxMeta
	part := func(i v2Index, out any) error {
		if i.Size < 1 || i.Size > 512<<10 || i.Size > budget || !digestRE.MatchString(i.Hash) {
			return corrupt
		}
		budget -= i.Size
		b, e := read(v2Part(ref.Project, i.Hash))
		if e != nil {
			return e
		}
		if len(b) != i.Size || Sum(b) != i.Hash || json.Unmarshal(b, out) != nil {
			return corrupt
		}
		return nil
	}
	sources := map[string]v2Source{}
	for _, i := range r.Sources {
		var rows []v2Source
		if e = part(i, &rows); e != nil {
			return r, m, e
		}
		for _, s := range rows {
			sources[s.Hash] = s
		}
	}
	m = Manifest{Schema: 1, Project: r.Project, Version: r.Version, Revision: r.Revision}
	sizes := map[string]int64{}
	for _, g := range r.Groups {
		for _, i := range g.Indexes {
			var rows []v2File
			if e = part(i, &rows); e != nil {
				return r, m, e
			}
			for _, row := range rows {
				if size, ok := sizes[row.Hash]; ok && size != row.Size {
					return r, m, corrupt
				}
				sizes[row.Hash] = row.Size
				src, ok := sources[row.Hash]
				if !ok || len(m.Files) >= 50000 {
					return r, m, corrupt
				}
				m.Files = append(m.Files, File{row.Path, row.Size, row.Hash, src.Sources, src.Archive, g.ID})
			}
		}
	}
	slices.SortFunc(m.Files, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	if e = m.validate(policy); e != nil {
		return r, m, e
	}
	// Reject duplicate, omitted, reordered and incorrectly partitioned entries.
	check, _, e := buildV2(m)
	if e != nil || check.ref() != ref {
		return r, m, corrupt
	}
	return r, m, nil
}
