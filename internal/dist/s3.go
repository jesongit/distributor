package dist

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Target struct{ Endpoint, Bucket, Prefix, Region, Access, Secret string }

func (t Target) client() *s3.Client {
	return s3.New(s3.Options{Region: t.Region, BaseEndpoint: &t.Endpoint, UsePathStyle: true, Credentials: credentials.NewStaticCredentialsProvider(t.Access, t.Secret, ""), RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired})
}

type bucket struct {
	c   *s3.Client
	t   Target
	ctx context.Context
}

func (b bucket) read(name string) (io.ReadCloser, error) {
	v, e := b.c.GetObject(b.ctx, &s3.GetObjectInput{Bucket: &b.t.Bucket, Key: aws.String(b.t.Prefix + name)})
	if e != nil {
		var api smithy.APIError
		if errors.As(e, &api) && api.ErrorCode() == "NoSuchKey" {
			return nil, os.ErrNotExist
		}
		return nil, errors.New("存储读取失败")
	}
	return v.Body, nil
}
func (b bucket) put(name string, r io.ReadSeeker, h string, immutable bool) error {
	input := &s3.PutObjectInput{Bucket: &b.t.Bucket, Key: aws.String(b.t.Prefix + name), Body: r, CacheControl: aws.String("no-cache"), ContentType: aws.String("application/json")}
	if immutable {
		input.IfNoneMatch = aws.String("*")
		input.CacheControl = aws.String("public,max-age=31536000,immutable")
		input.ContentType = aws.String("application/octet-stream")
		old, e := b.read(name)
		if e == nil {
			defer old.Close()
			got, _, e := Hash(old)
			if e != nil || got != h {
				return corrupt
			}
			return nil
		}
		if !os.IsNotExist(e) {
			return e
		}
	}
	if _, e := b.c.PutObject(b.ctx, input); e != nil {
		return errors.New("存储写入失败")
	}
	obj, e := b.read(name)
	if e != nil {
		return e
	}
	defer obj.Close()
	got, _, e := Hash(obj)
	if e != nil || got != h {
		return corrupt
	}
	return nil
}
func (b bucket) meta(path string, data []byte) error {
	return b.put(path, bytes.NewReader(data), Sum(data), false)
}
func (p Publisher) Push(reg Registry) error {
	idx, e := p.Verify()
	if e != nil {
		return e
	}
	var targets map[string]Target
	var failures []error
	for _, n := range reg.Nodes {
		if n.Enabled && n.Type == "s3" {
			if json.Unmarshal([]byte(os.Getenv("DIST_TARGETS")), &targets) != nil {
				return errors.New("存储环境未配置")
			}
			t, ok := targets[n.Target]
			if !ok || !p.Local && !strings.HasPrefix(t.Endpoint, "https://") {
				return denied
			}
			if p.Dry {
				continue
			}
			if e = p.pushNode(idx, n, t); e != nil {
				failures = append(failures, e)
			}
		}
	}
	return errors.Join(failures...)
}
func (p Publisher) pushNode(idx Index, n Node, t Target) error {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Hour)
	defer cancel()
	b := bucket{t.client(), t, ctx}
	dir, e := os.MkdirTemp("", "dist-s3-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	a := Agent{Config: Config{Data: dir, Hosts: p.Hosts, Local: p.Local, Concurrency: 4}}
	status := Status{n.ID, map[string]Ready{}}
	if obj, e := b.read("status.json"); e == nil {
		defer obj.Close()
		if json.NewDecoder(io.LimitReader(obj, maxMeta)).Decode(&status) != nil || status.ID != n.ID || status.Projects == nil {
			return corrupt
		}
	} else if !os.IsNotExist(e) {
		return e
	}
	for _, id := range n.Projects {
		if p.Only != "" && id != p.Only {
			continue
		}
		for _, c := range idx.Projects {
			if c.ID != id || c.Latest == nil {
				continue
			}
			r := *c.Latest
			old := status.Projects[id]
			if old.Revision > r.Revision || old.Revision == r.Revision && old.Ref != r {
				return corrupt
			}
			var m Manifest
			raw, e := os.ReadFile(filepath.Join(p.Root, r.Path))
			if e != nil {
				return e
			}
			if h, e := decode(raw, p.Keys, &m, false); e != nil || h != r.Hash || m.Check(p.Policy) != nil {
				return corrupt
			}
			if e = a.materialize(m, filepath.Join(dir, id)); e != nil {
				return e
			}
			base := Dir(id, m.Version) + "/"
			for _, item := range m.Files {
				f, e := os.Open(filepath.Join(dir, id, item.Path))
				if e != nil {
					return e
				}
				e = b.put(base+item.Path, f, item.Hash, true)
				f.Close()
				if e != nil {
					return e
				}
			}
			if e = b.meta(base+"manifest.json", raw); e != nil {
				return e
			}
			ready := Ready{r, time.Now().UTC()}
			if e = b.meta("projects/"+id+"/latest.json", JSON(ready)); e != nil {
				return e
			}
			status.Projects[id] = ready
			if e = b.meta("status.json", JSON(status)); e != nil {
				return e
			}
			if e = p.pruneBucket(b, c, m); e != nil {
				return e
			}
		}
	}
	return nil
}

// Use only manifests signed by this publisher and present on this target.
// Never infer ownership from a key prefix. Remove each manifest last so a
// failed deletion can be retried by sync without losing the inventory.
func (p Publisher) pruneBucket(b bucket, c Card, current Manifest) error {
	keep := retention(c.Keep)
	if keep == 0 || current.Revision <= int64(keep) {
		return nil
	}
	if c.Latest == nil || current.Ref() != *c.Latest {
		return corrupt
	}
	h, err := p.history(c.ID)
	if err != nil {
		return err
	}
	group := []Manifest{current}
	seen := map[string]bool{current.Version: true}
	for _, r := range h.Versions {
		if seen[r.Version] {
			continue
		}
		seen[r.Version] = true
		obj, err := b.read(Dir(c.ID, r.Version) + "/manifest.json")
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		raw, err := io.ReadAll(io.LimitReader(obj, maxMeta))
		obj.Close()
		if err != nil {
			return err
		}
		var m Manifest
		digest, err := decode(raw, p.Keys, &m, false)
		if err != nil || m.Version != r.Version || m.Project != c.ID || m.Check(p.Policy) != nil || digest != m.Ref().Hash ||
			m.Revision >= current.Revision || m.Revision > int64(len(h.Versions)) || h.Versions[m.Revision-1] != m.Ref() {
			return corrupt
		}
		group = append(group, m)
	}
	old, err := expired(group, *c.Latest, keep)
	if err != nil {
		return err
	}
	for _, m := range old {
		base := b.t.Prefix + Dir(c.ID, m.Version) + "/"
		drop := func(path string) error {
			_, err := b.c.DeleteObject(b.ctx, &s3.DeleteObjectInput{Bucket: &b.t.Bucket, Key: aws.String(base + path)})
			if err != nil {
				return errors.New("旧版本清理失败，请检查对象删除权限并重试同步")
			}
			return nil
		}
		for _, f := range m.Files {
			if err := drop(f.Path); err != nil {
				return err
			}
		}
		if err := drop("manifest.json"); err != nil {
			return err
		}
	}
	return nil
}
