package dist

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"
)

var corrupt = errors.New("文件不完整或摘要不符")

func checkZip(z *zip.Reader) error {
	if len(z.File) > 50000 {
		return errors.New("ZIP 成员过多")
	}
	var total uint64
	seen := map[string]bool{}
	for _, f := range z.File {
		name := strings.TrimSuffix(f.Name, "/")
		key := strings.ToLower(name)
		if !Safe(name) || seen[key] || !f.Mode().IsRegular() && !f.Mode().IsDir() || f.UncompressedSize64 > 8<<30 || f.UncompressedSize64 > 200*(f.CompressedSize64+1) {
			return errors.New("ZIP 成员不安全")
		}
		total += f.UncompressedSize64
		if total > 16<<30 {
			return errors.New("ZIP 过大")
		}
		seen[key] = true
	}
	return nil
}
func (p Policy) inspect(f *File, rule Rule) ([]File, error) {
	return p.inspectWith(f, rule, nil)
}
func (p Policy) inspectWith(f *File, rule Rule, visit func(*zip.Reader) error) ([]File, error) {
	var r *http.Response
	for _, u := range f.Sources {
		var err error
		r, err = p.get(u, nil)
		if err == nil && r.StatusCode == 200 {
			break
		}
		if err == nil {
			r.Body.Close()
		}
		r = nil
	}
	if r == nil {
		return nil, corrupt
	}
	var e error
	if e != nil {
		return nil, e
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return nil, corrupt
	}
	var reader io.Reader = io.LimitReader(r.Body, maxFile+1)
	var tmp *os.File
	if rule.Unzip || visit != nil {
		tmp, e = os.CreateTemp("", "archive")
		if e != nil {
			return nil, e
		}
		defer os.Remove(tmp.Name())
		defer tmp.Close()
		reader = io.TeeReader(reader, tmp)
	}
	h, n, e := Hash(reader)
	if e != nil || n > maxFile || f.Hash != "" && f.Hash != h || f.Size >= 0 && n != f.Size {
		return nil, corrupt
	}
	f.Size = n
	f.Hash = h
	if !rule.Unzip && visit == nil {
		if rule.To != "" {
			if strings.HasSuffix(rule.To, "/") {
				f.Path = rule.To + path.Base(f.Path)
			} else {
				f.Path = rule.To
			}
		}
		return []File{*f}, nil
	}
	z, e := zip.NewReader(tmp, n)
	if e != nil {
		return nil, e
	}
	if e = checkZip(z); e != nil {
		return nil, e
	}
	if visit != nil {
		if e = visit(z); e != nil {
			return nil, e
		}
		if !rule.Unzip {
			return []File{*f}, nil
		}
	}
	var out []File
	for _, a := range z.File {
		if a.FileInfo().IsDir() {
			continue
		}
		if rule.Member != "" {
			if ok, _ := path.Match(rule.Member, a.Name); !ok {
				continue
			}
		}
		rc, e := a.Open()
		if e != nil {
			return nil, e
		}
		digest, size, e := Hash(rc)
		rc.Close()
		if e != nil {
			return nil, e
		}
		out = append(out, File{path.Join(rule.To, a.Name), size, digest, f.Sources, &Archive{h, n, a.Name}, f.Group})
	}
	if len(out) == 0 && visit == nil {
		return nil, errors.New("未命中任何成员")
	}
	return out, nil
}

type release struct {
	Tag        string `json:"tag_name"`
	Draft      bool
	Prerelease bool
	Assets     []struct {
		Name   string
		Size   int64
		URL    string `json:"browser_download_url"`
		Digest string
	}
}

func (p Policy) resolve(x Project) (Manifest, error) {
	s := x.Source
	m := Manifest{1, x.ID, s.Version, 1, nil}
	var files []File
	verified := map[string]int64{}
	for _, f := range p.previous {
		verified[f.Hash] = f.Size
	}
	switch s.Type {
	case "github-release":
		api := p.API
		if api == "" {
			api = "https://api.github.com"
		}
		target := "latest"
		if s.Tag != "" {
			target = "tags/" + s.Tag
		}
		b, e := p.Read(api + "/repos/" + s.Repo + "/releases/" + target)
		if e != nil {
			return m, e
		}
		var rel release
		if json.Unmarshal(b, &rel) != nil || rel.Draft || s.Tag == "" && rel.Prerelease || s.Tag != "" && s.Tag != rel.Tag || !simple.MatchString(rel.Tag) {
			return m, errors.New("Release 不可用")
		}
		m.Version = rel.Tag
		for _, a := range rel.Assets {
			if !Safe(a.Name) || a.Size < 0 {
				return m, corrupt
			}
			files = append(files, File{a.Name, a.Size, strings.TrimPrefix(a.Digest, "sha256:"), []string{a.URL}, nil, ""})
		}
		if s.Adapter != "" {
			return p.business(m, s, files)
		}
	case "http":
		files = []File{{s.Path, -1, s.Hash, []string{s.URL}, nil, ""}}
	case "manifest":
		b, e := p.Read(s.URL)
		if e != nil {
			return m, e
		}
		var ext Manifest
		if _, e = decode(b, []string{s.PublicKey}, &ext, true); e != nil {
			return m, e
		}
		if ext.Project != x.ID || ext.Check(p) != nil {
			return m, corrupt
		}
		m.Version = ext.Version
		files = ext.Files
	default:
		return m, errors.New("未知来源")
	}
	for _, f := range files {
		var rule Rule
		found := false
		for _, r := range x.Rules {
			if ok, _ := path.Match(r.Match, f.Path); ok {
				if found {
					return m, errors.New("筛选重叠")
				}
				found = true
				rule = r
			}
		}
		if len(x.Rules) > 0 && !found {
			continue
		}
		if f.Archive != nil {
			return m, errors.New("外部清单应提供原始文件")
		}
		if size, ok := verified[f.Hash]; ok && s.Type == "manifest" && size == f.Size && rule == (Rule{}) {
			m.Files = append(m.Files, f)
			continue
		}
		out, e := p.inspect(&f, rule)
		if e != nil {
			return m, fmt.Errorf("%s: %w", x.ID, e)
		}
		m.Files = append(m.Files, out...)
	}
	return finish(m, p)
}
func finish(m Manifest, p Policy) (Manifest, error) {
	slices.SortFunc(m.Files, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	return m, m.Check(p)
}
