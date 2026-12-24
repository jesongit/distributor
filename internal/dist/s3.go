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
		}
	}
	return nil
}
