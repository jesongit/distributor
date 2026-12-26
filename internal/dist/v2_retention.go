package dist

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// Previous installations are recorded on successful activation only. Absence
// from today's upstream release is never sufficient evidence for deletion.
type v2Previous struct {
	Ref
	Groups   []string  `json:"groups"`
	Replaced time.Time `json:"replaced_at"`
}
type V2Cleanup struct {
	Node    string   `json:"node"`
	Current Ref      `json:"current"`
	Objects []string `json:"objects"`
	Confirm string   `json:"confirm,omitempty"`
	Applied bool     `json:"applied"`
}

func (p Publisher) planV2(card v2Card, r v2Ready, now time.Time) (V2Cleanup, v2Ready, error) {
	plan := V2Cleanup{Node: r.Node, Current: r.Ref, Objects: []string{}}
	if card.Latest == nil || *card.Latest != r.Ref || card.ID != r.Project {
		return plan, r, corrupt
	}
	h, e := p.historyV2(card.ID)
	if e != nil || Sum(JSON(h)) != card.HistoryHash {
		return plan, r, corrupt
	}
	keep := retention(card.Keep)
	live, expired := map[string]bool{}, map[string]bool{}
	versions := map[string]bool{r.Version: true}
	next := r
	next.Previous = nil
	last := r.Revision + 1
	for _, item := range append([]v2Previous{{r.Ref, r.Groups, now}}, r.Previous...) {
		if item.Revision < 1 || item.Revision >= last || item.Revision > int64(len(h.Versions)) || h.Versions[item.Revision-1] != item.Ref || item.Replaced.IsZero() || len(item.Groups) == 0 {
			return plan, r, corrupt
		}
		last = item.Revision
		rel, m, e := readV2(item.Ref, p.Keys, nil, p.readV2)
		if e != nil {
			return plan, r, e
		}
		for _, g := range item.Groups {
			if !slices.Contains(rel.groups(), g) {
				return plan, r, corrupt
			}
		}
		if keep == 0 || len(versions) < keep {
			versions[item.Version] = true
		}
		retain := versions[item.Version] || item.Replaced.After(now.Add(-24*time.Hour))
		if retain && item.Ref != r.Ref {
			next.Previous = append(next.Previous, item)
		}
		for _, f := range m.Files {
			if retain {
				live[f.Hash] = true
			} else if slices.Contains(item.Groups, f.Group) {
				expired[f.Hash] = true
			}
		}
	}
	for hash := range expired {
		if !live[hash] {
			plan.Objects = append(plan.Objects, v2Object(card.ID, hash))
		}
	}
	slices.Sort(plan.Objects)
	if len(next.Previous) < len(r.Previous) {
		plan.Confirm = Sum(JSON([]any{card, r, plan.Objects}))
	}
	return plan, next, nil
}

// CleanupV2 runs offline against the same signed dist snapshot as the target.
// The caller must serialize R2 maintenance with all other writers.
func (p Publisher) CleanupV2(node string, a *Agent, confirm string) (V2Cleanup, error) {
	var empty V2Cleanup
	if _, e := p.Verify(); e != nil {
		return empty, e
	}
	cat, e := p.catalogV2()
	if e != nil {
		return empty, e
	}
	i := slices.IndexFunc(cat.Projects, func(c v2Card) bool { return c.ID == p.Only })
	if i < 0 {
		return empty, errors.New("需要指定已发布的 v2 项目")
	}
	card := cat.Projects[i]
	name := v2Pointer(card.ID)
	var read func(string) ([]byte, string, error)
	var drop func(string) error
	var save func(string, []byte) error
	var verify func([]File) error
	if a != nil {
		release, e := lock(filepath.Join(a.Data, "snapshots.lock"))
		if e != nil {
			return empty, e
		}
		defer release()
		node = a.ID
		verify = func(files []File) error {
			for _, f := range files {
				if !valid(a.public(f.Path), f.Hash, f.Size) {
					return corrupt
				}
			}
			return nil
		}
		read = func(key string) ([]byte, string, error) { raw, err := os.ReadFile(a.public(key)); return raw, "", err }
		drop = func(key string) error { return unlink(a.public(key)) }
		save = func(_ string, b []byte) error { return atomic(a.public(name), b) }
	} else {
		j := slices.IndexFunc(cat.Nodes, func(n Node) bool { return n.ID == node && n.Type == "s3" && slices.Contains(n.Projects, card.ID) })
		if j < 0 {
			return empty, denied
		}
		var targets map[string]Target
		if json.Unmarshal([]byte(os.Getenv("DIST_TARGETS")), &targets) != nil {
			return empty, denied
		}
		t, ok := targets[cat.Nodes[j].Target]
		if !ok || t.Bucket == "" || t.Secret == "" || t.Access == "" || !p.Local && !strings.HasPrefix(t.Endpoint, "https://") {
			return empty, denied
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
		defer cancel()
		b := bucket{t.client(), t, ctx}
		verify = b.verifyObjects
		read = b.readPointer
		drop = func(key string) error {
			if _, err := b.c.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &t.Bucket, Key: aws.String(t.Prefix + key)}); err != nil {
				return errors.New("v2 旧对象删除失败")
			}
			return nil
		}
		save = func(tag string, data []byte) error { return b.commitPointer(name, tag, data) }
	}
	check := func() ([]byte, string, error) {
		raw, _, err := read(v2API + "catalog.json")
		if err != nil {
			return nil, "", err
		}
		dest, err := parseV2Catalog(raw, p.Keys)
		if err != nil || !bytes.Equal(JSON(cat), JSON(dest)) {
			return nil, "", errors.New("目标与本地签名目录不一致")
		}
		return read(name)
	}
	raw, _, e := check()
	if e != nil {
		return empty, e
	}
	current, e := parseReady(raw, card.ID, node)
	if e != nil {
		return empty, e
	}
	plan, next, e := p.planV2(card, current, time.Now().UTC())
	if e != nil || confirm == "" || p.Dry {
		return plan, e
	}
	if plan.Confirm != confirm {
		return plan, errors.New("清理范围已变化，请重新预演")
	}
	// Do not retire a fallback if the active installation is incomplete.
	_, m, err := readV2(current.Ref, p.Keys, nil, p.readV2)
	if err != nil {
		return empty, err
	}
	var files []File
	for _, f := range m.Files {
		if slices.Contains(current.Groups, f.Group) {
			f.Path = v2Object(card.ID, f.Hash)
			files = append(files, f)
		}
	}
	if err = verify(files); err != nil {
		return empty, err
	}
	for _, old := range current.Previous {
		data, _, err := read(v2API + old.Path)
		var rel v2Release
		if err != nil {
			return empty, err
		}
		if h, err := decode(data, p.Keys, &rel, false); err != nil || h != old.Hash || rel.ref() != old.Ref {
			return empty, corrupt
		}
	}
	remaining := plan.Objects
	for len(remaining) > 0 {
		before, _, err := check()
		if err != nil || !bytes.Equal(before, raw) {
			return empty, corrupt
		}
		count := min(100, len(remaining))
		if err = parallelV2(remaining[:count], 8, drop); err != nil {
			return empty, err
		}
		remaining = remaining[count:]
	}
	before, tag, err := check()
	if err != nil || !bytes.Equal(before, raw) {
		return empty, corrupt
	}
	if err = save(tag, JSON(next)); err != nil {
		return empty, err
	}
	if a != nil {
		protected := map[string]bool{}
		for _, root := range []string{a.public("projects"), a.retired()} {
			snapshots, err := a.inventory(root)
			if err != nil {
				return empty, err
			}
			for _, m := range snapshots {
				references(m, protected)
			}
		}
		a.mu.Lock()
		for _, key := range plan.Objects {
			delete(a.paths, "/"+key)
		}
		for _, hash := range a.paths {
			protected[hash] = true
		}
		a.mu.Unlock()
		for _, key := range plan.Objects {
			h := filepath.Base(key)
			if !protected[h] {
				if err = unlink(filepath.Join(a.Data, "cache", h)); err != nil {
					return empty, err
				}
			}
		}
	}
	plan.Applied = true
	return plan, nil
}
