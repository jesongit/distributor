package dist

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
)

// We use ETags to detect changes to previously verified immutable objects.
// An ETag alone never establishes the SHA-256 of a new or unknown object.
type v2Stored struct {
	Size int64
	ETag string
}
type v2Inventory map[string]v2Stored

func (b bucket) inventoryV2(id string) (v2Inventory, error) {
	prefix := b.t.Prefix + "v2/objects/" + id + "/sha256/"
	pages := s3.NewListObjectsV2Paginator(b.c, &s3.ListObjectsV2Input{Bucket: &b.t.Bucket, Prefix: &prefix})
	inventory := v2Inventory{}
	for pages.HasMorePages() {
		page, e := pages.NextPage(b.ctx)
		if e != nil {
			return nil, errors.New("无法列举 v2 资源，请检查存储读取权限")
		}
		for _, obj := range page.Contents {
			key := aws.ToString(obj.Key)
			h := filepath.Base(key)
			if !digestRE.MatchString(h) || key != b.t.Prefix+v2Object(id, h) {
				continue
			}
			inventory[h] = v2Stored{aws.ToInt64(obj.Size), aws.ToString(obj.ETag)}
		}
	}
	return inventory, nil
}
func (inv v2Inventory) fingerprint(m Manifest) string {
	entries := v2Inventory{}
	for _, f := range m.Files {
		item, ok := inv[f.Hash]
		if !ok || item.Size != f.Size || item.ETag == "" {
			return ""
		}
		entries[f.Hash] = item
	}
	return Sum(JSON(entries))
}

func (b bucket) readPointer(name string) ([]byte, string, error) {
	obj, e := b.c.GetObject(b.ctx, &s3.GetObjectInput{Bucket: &b.t.Bucket, Key: aws.String(b.t.Prefix + name)})
	if e != nil {
		var api smithy.APIError
		if errors.As(e, &api) && api.ErrorCode() == "NoSuchKey" {
			return nil, "", nil
		}
		return nil, "", errors.New("读取 v2 入口失败")
	}
	defer obj.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(obj.Body, maxMeta+1))
	if e != nil || len(raw) > maxMeta || aws.ToString(obj.ETag) == "" {
		return nil, "", corrupt
	}
	return raw, *obj.ETag, nil
}
func (b bucket) commitPointer(name, etag string, data []byte) error {
	input := &s3.PutObjectInput{Bucket: &b.t.Bucket, Key: aws.String(b.t.Prefix + name), Body: bytes.NewReader(data), ContentType: aws.String("application/json"), CacheControl: aws.String("no-cache")}
	if etag == "" {
		input.IfNoneMatch = aws.String("*")
	} else {
		input.IfMatch = &etag
	}
	if _, e := b.c.PutObject(b.ctx, input); e != nil {
		return errors.New("v2 入口写入失败或已被其他任务更新")
	}
	got, _, e := b.readPointer(name)
	if e != nil || !bytes.Equal(data, got) {
		return corrupt
	}
	return nil
}

func (p Publisher) pushV2(b bucket, n Node, a *Agent) error {
	raw, e := p.readV2("catalog.json")
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	set, e := loadV2(raw, p.Keys, p.readV2)
	if e != nil {
		return e
	}
	i := slices.IndexFunc(set.catalog.Nodes, func(x Node) bool { return x.ID == n.ID })
	if i < 0 {
		return nil
	}
	binding := set.catalog.Nodes[i]
	if binding.Type != "s3" || binding.Target != n.Target {
		return denied
	}
	key := v2API + "catalog.json"
	old, tag, e := b.readPointer(key)
	if e != nil {
		return e
	}
	if old != nil {
		prev, e := parseV2Catalog(old, p.Keys)
		if e != nil || advanceV2(prev, set.catalog) != nil {
			return corrupt
		}
	}
	if !p.SkipCurrent || !bytes.Equal(old, raw) {
		var paths []string
		for path := range set.files {
			if !strings.HasSuffix(path, "/history.json") {
				paths = append(paths, path)
			}
		}
		if err := parallelV2(paths, 16, func(name string) error {
			data := set.files[name]
			return b.put(v2API+name, bytes.NewReader(data), Sum(data), true)
		}); err != nil {
			return err
		}
		for _, card := range set.catalog.Projects {
			name := v2Hist(card.ID)
			prior, token, err := b.readPointer(v2API + name)
			if err != nil {
				return err
			}
			if bytes.Equal(prior, set.files[name]) {
				continue
			}
			if prior != nil {
				h, err := parseV2History(prior, p.Keys, card.ID)
				if err != nil {
					return err
				}
				next, err := p.historyV2(card.ID)
				if err != nil || len(next.Versions) < len(h.Versions) || !slices.Equal(next.Versions[:len(h.Versions)], h.Versions) {
					return corrupt
				}
			}
			if err = b.commitPointer(v2API+name, token, set.files[name]); err != nil {
				return err
			}
		}
		if !bytes.Equal(old, raw) {
			if e = b.commitPointer(key, tag, raw); e != nil {
				return e
			}
		}
	}
	var failures []error
	for _, id := range binding.Projects {
		if p.Only != "" && p.Only != id {
			continue
		}
		if err := p.pushObjectsV2(b, a, n.ID, set.snapshots[id], binding.V2Groups[id], set.catalog.Nodes); err != nil {
			failures = append(failures, fmt.Errorf("v2 %s: %w", id, err))
		}
	}
	return errors.Join(failures...)
}

func (b bucket) verifyObjects(files []File) error {
	return parallelV2(files, 32, func(f File) error {
		obj, e := b.read(f.Path)
		if e != nil {
			return e
		}
		defer obj.Close()
		h, n, e := Hash(io.LimitReader(obj, f.Size+1))
		if e != nil || h != f.Hash || n != f.Size {
			return corrupt
		}
		return nil
	})
}

func (p Publisher) pushObjectsV2(b bucket, a *Agent, node string, s v2Snapshot, requested []string, nodes []Node) error {
	ref := s.release.ref()
	id := ref.Project
	all, groups, e := selectV2(s, requested, p.Policy)
	if e != nil {
		return e
	}
	name := v2Pointer(id)
	raw, tag, e := b.readPointer(name)
	if e != nil {
		return e
	}
	var previous v2Ready
	if raw != nil {
		previous, e = parseReady(raw, id, node)
		if e != nil || previous.accept(ref) != nil {
			return corrupt
		}
	}
	inv, e := b.inventoryV2(id)
	if e != nil {
		return e
	}
	trusted := map[string]bool{}
	if p.SkipCurrent && previous.Inventory != "" {
		h, err := p.historyV2(id)
		if err != nil || previous.Revision > int64(len(h.Versions)) || h.Versions[previous.Revision-1] != previous.Ref {
			return corrupt
		}
		old := s.manifest
		if previous.Ref != ref {
			_, old, e = readV2(previous.Ref, p.Keys, nil, p.readV2)
			if e != nil {
				return e
			}
		}
		old.Files = slices.DeleteFunc(slices.Clone(old.Files), func(f File) bool { return !slices.Contains(previous.Groups, f.Group) })
		if inv.fingerprint(old) == previous.Inventory {
			for _, f := range old.Files {
				trusted[f.Hash] = true
			}
		}
	}
	need := all
	need.Files = nil
	var verify []File
	for _, f := range all.Files {
		if item, ok := inv[f.Hash]; !ok {
			need.Files = append(need.Files, f)
		} else if item.Size != f.Size {
			return corrupt
		} else if !trusted[f.Hash] {
			verify = append(verify, f)
		}
	}
	if len(need.Files) == 0 && len(verify) == 0 && previous.Ref == ref && slices.Equal(previous.Groups, groups) {
		return nil
	}
	if e = b.verifyObjects(verify); e != nil {
		return e
	}
	if len(need.Files) > 0 {
		// Rebuild missing members from a verified archive already on this target.
		for _, f := range need.Files {
			ar := f.Archive
			if ar == nil {
				continue
			}
			if _, ok := inv[ar.Hash]; !ok {
				continue
			}
			path := filepath.Join(a.Data, "cache", ar.Hash)
			if valid(path, ar.Hash, ar.Size) {
				continue
			}
			if e = os.MkdirAll(filepath.Dir(path), 0755); e != nil {
				return e
			}
			obj, err := b.read(v2Object(id, ar.Hash))
			if err != nil {
				return err
			}
			file, err := os.Create(path)
			if err == nil {
				_, err = io.Copy(file, io.LimitReader(obj, ar.Size+1))
				file.Close()
			}
			obj.Close()
			if err != nil || !valid(path, ar.Hash, ar.Size) {
				return corrupt
			}
		}
		stage := filepath.Join(a.Data, "v2-stage", id)
		if e = a.materializeV2(need, stage, ref, nodes, node); e != nil {
			return e
		}
		if e = b.upload(stage, "", need.Files); e != nil {
			return e
		}
		after, e := b.inventoryV2(id)
		if e != nil {
			return e
		}
		for _, f := range all.Files {
			if item, ok := inv[f.Hash]; ok && item != after[f.Hash] {
				return corrupt
			}
		}
		inv = after
	}
	fingerprint := inv.fingerprint(all)
	if fingerprint == "" {
		return corrupt
	}
	ready := readyV2(node, ref, groups, fingerprint, all, need, previous)
	if e = b.commitPointer(name, tag, JSON(ready)); e != nil {
		return e
	}
	fmt.Fprintf(os.Stderr, "%s v2 %s 就绪，上传 %d，复用 %d，回读已有对象 %d\n", id, ref.Version, len(need.Files), len(all.Files)-len(need.Files), len(verify))
	return nil
}
