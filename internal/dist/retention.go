package dist

import (
	"cmp"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Omitted means latest only. Explicit zero preserves all installed versions.
func retention(n *int) int {
	if n == nil {
		return 1
	}
	return *n
}

// Only authenticated, installed business versions count. A new revision of
// the same version replaces its manifest without consuming another slot.
func expired(versions []Manifest, current Ref, keep int) ([]Manifest, error) {
	if keep < 0 {
		return nil, corrupt
	}
	if keep == 0 || len(versions) <= keep {
		return nil, nil
	}
	slices.SortFunc(versions, func(a, b Manifest) int { return cmp.Compare(b.Revision, a.Revision) })
	if versions[0].Ref() != current {
		return nil, corrupt
	}
	for i, m := range versions {
		if m.Project != current.Project || i > 0 && versions[i-1].Revision == m.Revision {
			return nil, corrupt
		}
	}
	return versions[keep:], nil
}

func (a *Agent) inventory(root string) ([]Manifest, error) {
	if st, err := os.Lstat(root); err == nil && !st.IsDir() {
		return nil, denied
	}
	ids, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Manifest
	for _, id := range ids {
		if !id.IsDir() || !idRE.MatchString(id.Name()) || !Safe(id.Name()) {
			return nil, corrupt
		}
		parent := filepath.Join(root, id.Name())
		dirs, err := os.ReadDir(parent)
		if err != nil {
			return nil, err
		}
		for _, v := range dirs {
			if v.Type()&os.ModeSymlink != 0 {
				return nil, denied
			}
			if !v.IsDir() {
				continue
			}
			dir := filepath.Join(parent, v.Name())
			path := filepath.Join(dir, "manifest.json")
			info, err := os.Lstat(path)
			if os.IsNotExist(err) && root == a.retired() {
				// A crash after the final unlink can only leave an empty directory.
				if items, e := os.ReadDir(dir); e != nil || len(items) > 0 {
					return nil, corrupt
				}
				continue
			}
			if err != nil || !info.Mode().IsRegular() || info.Size() > 25<<20 {
				return nil, corrupt
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return nil, err
			}
			var m Manifest
			h, err := decode(raw, a.Keys, &m, false)
			if err != nil || h != m.Ref().Hash || m.Project != id.Name() || Slug(m.Version) != v.Name() || m.Check(a.policy()) != nil {
				return nil, corrupt
			}
			out = append(out, m)
		}
	}
	return out, nil
}

func (a *Agent) retired() string { return filepath.Join(a.Data, ".retired") }

func references(m Manifest, set map[string]bool) {
	for _, f := range m.Files {
		set[f.Hash] = true
		if f.Archive != nil {
			set[f.Archive.Hash] = true
		}
	}
}

func (a *Agent) prune(idx Index, allowed []string) error {
	return a.retire(idx, allowed, nil)
}

func (a *Agent) retire(idx Index, allowed []string, preview *[]string) error {
	active, err := a.inventory(a.public("projects"))
	if err != nil {
		return err
	}
	pending, err := a.inventory(a.retired())
	if err != nil {
		return err
	}
	status := a.Status()
	remove := map[string]bool{}
	for _, c := range idx.Projects {
		if !c.Enabled || c.Latest == nil || !slices.Contains(allowed, c.ID) || status.Projects[c.ID].Ref != *c.Latest {
			continue
		}
		var group []Manifest
		for _, m := range active {
			if m.Project == c.ID && m.Revision <= c.Latest.Revision {
				group = append(group, m)
			}
		}
		old, err := expired(group, *c.Latest, retention(c.Keep))
		if err != nil {
			return err
		}
		if len(old) == 0 {
			continue
		}
		// Never remove the fallback while the on-disk pointer or new files are bad.
		raw, err := os.ReadFile(a.public("projects/" + c.ID + "/latest.json"))
		var ready Ready
		if err != nil || json.Unmarshal(raw, &ready) != nil || ready.Ref != *c.Latest {
			return corrupt
		}
		for _, f := range group[0].Files {
			if !valid(filepath.Join(a.public(Dir(c.ID, c.Latest.Version)), f.Path), f.Hash, f.Size) {
				return corrupt
			}
		}
		for _, m := range old {
			remove[Dir(m.Project, m.Version)] = true
		}
	}
	if preview != nil {
		for path := range remove {
			*preview = append(*preview, path)
		}
		for _, m := range pending {
			*preview = append(*preview, Dir(m.Project, m.Version))
		}
		slices.Sort(*preview)
		return nil
	}
	if len(remove) == 0 && len(pending) == 0 {
		return nil
	}
	// Recheck after startup as a running node may share a mounted volume.
	for _, root := range []string{a.public(""), a.retired(), filepath.Join(a.Data, "cache")} {
		if err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if path == root && os.IsNotExist(err) {
				return nil
			}
			if err != nil {
				return err
			}
			if d.Type()&os.ModeSymlink != 0 {
				return denied
			}
			return nil
		}); err != nil {
			return err
		}
	}
	live := map[string]bool{}
	a.mu.RLock()
	for name, hash := range a.paths {
		if strings.HasPrefix(name, "/v2/objects/") {
			live[hash] = true
		}
	}
	a.mu.RUnlock()
	for _, m := range active {
		dir := Dir(m.Project, m.Version)
		if !remove[dir] {
			references(m, live)
			continue
		}
		// Move out of public atomically. Keep the signed manifest until the last
		// unlink so the next successful poll can resume after an interruption.
		dest := filepath.Join(a.retired(), m.Project, Slug(m.Version))
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			return err
		}
		if err := os.Rename(a.public(dir), dest); err != nil {
			return err
		}
		a.mu.Lock()
		for _, f := range m.Files {
			delete(a.paths, "/"+dir+"/"+f.Path)
		}
		delete(a.paths, "/"+dir+"/manifest.json")
		a.mu.Unlock()
		pending = append(pending, m)
	}
	for _, m := range pending {
		if err := a.purge(m, live); err != nil {
			return err
		}
	}
	return nil
}

func unlink(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (a *Agent) purge(m Manifest, live map[string]bool) error {
	dir := filepath.Join(a.retired(), m.Project, Slug(m.Version))
	dirs := map[string]bool{}
	for _, f := range m.Files {
		path := filepath.Join(dir, f.Path)
		if err := unlink(path); err != nil {
			return err
		}
		for d := filepath.Dir(path); d != dir; d = filepath.Dir(d) {
			dirs[d] = true
		}
	}
	var names []string
	for d := range dirs {
		names = append(names, d)
	}
	slices.SortFunc(names, func(x, y string) int { return strings.Compare(y, x) })
	for _, d := range names {
		if err := unlink(d); err != nil {
			return err
		}
	}
	// Only cache entries named by the retired manifest are eligible. Retain
	// source archives and shared blobs even across disabled/unbound projects.
	blobs := map[string]bool{}
	references(m, blobs)
	for hash := range blobs {
		if live[hash] {
			continue
		}
		if err := unlink(filepath.Join(a.Data, "cache", hash)); err != nil {
			return err
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) != 1 || entries[0].Name() != "manifest.json" {
		return errors.New("快照含有未登记的文件，已保留")
	}
	if err := unlink(filepath.Join(dir, "manifest.json")); err != nil {
		return err
	}
	return unlink(dir)
}
