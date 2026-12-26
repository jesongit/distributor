package dist

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/mod/semver"
	"io"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type attachment struct {
	Name, Tag string
	Size      int64
	SHA256    string
}

var dataTag = regexp.MustCompile("^data-[1-9][0-9]*$")
var imageZip = regexp.MustCompile("^images-(thumb|standard|hd|original)-[0-9a-f][.]zip$")

func (p Policy) business(m Manifest, s Source, assets []File) (Manifest, error) {
	base := "https://github.com/" + s.Repo + "/releases/download/"
	if p.Local && p.API != "" {
		base = p.API + "/download/"
	}
	get := func(a attachment) (File, []byte, error) {
		f := File{a.Name, a.Size, a.SHA256, []string{base + a.Tag + "/" + a.Name}, nil, "metadata"}
		if !dataTag.MatchString(a.Tag) || !Safe(a.Name) {
			return f, nil, corrupt
		}
		b, e := p.Read(f.Sources[0])
		if e != nil || int64(len(b)) != a.Size || Sum(b) != a.SHA256 {
			return f, nil, corrupt
		}
		return f, b, nil
	}
	entry := "update.json"
	if s.Adapter == "planet-data" {
		entry = "planet-data.json"
	}
	url := base + m.Version + "/" + entry
	b, e := p.Read(url)
	if e != nil {
		return m, e
	}
	var meta struct {
		Sequence             int
		SchemaVersion        string
		Packages, History    attachment
		Version, URL, SHA256 string
		Size                 int64
		Branches             map[string]struct{ Index, SHA256 string }
	}
	if _, e = decode(b, []string{s.PublicKey}, &meta, true); e != nil {
		return m, e
	}
	m.Files = []File{{entry, int64(len(b)), Sum(b), []string{url}, nil, "metadata"}}
	if s.Adapter == "toolbox" {
		if "v"+meta.Version != m.Version || meta.URL != base+m.Version+"/toolbox.exe" {
			return m, corrupt
		}
		f := File{"toolbox.exe", meta.Size, meta.SHA256, []string{meta.URL}, nil, "installer"}
		if _, e = p.inspect(&f, Rule{}); e != nil {
			return m, e
		}
		m.Files = append(m.Files, f)
		return finish(m, p)
	}
	if fmt.Sprintf("data-%d", meta.Sequence) != m.Version || !strings.HasPrefix(meta.SchemaVersion, "1.") || meta.Packages.Name != "index-packages.json" || meta.History.Name != "history.json" || meta.Packages.Tag != m.Version || meta.History.Tag != m.Version {
		return m, corrupt
	}
	index, b, e := get(meta.Packages)
	if e != nil {
		return m, e
	}
	var pack struct{ Files map[string]attachment }
	if json.Unmarshal(b, &pack) != nil || pack.Files["data.zip"].Name != "data.zip" {
		return m, corrupt
	}
	hist, b, e := get(meta.History)
	if e != nil {
		return m, e
	}
	var history struct {
		Releases []struct {
			Sequence int
			Tag      string
		}
	}
	if json.Unmarshal(b, &history) != nil || len(history.Releases) != meta.Sequence {
		return m, corrupt
	}
	tags := map[string]bool{}
	for i, row := range history.Releases {
		if row.Sequence != i+1 || row.Tag != fmt.Sprintf("data-%d", i+1) {
			return m, corrupt
		}
		tags[row.Tag] = true
	}
	m.Files = append(m.Files, index, hist)
	expected := map[string]bool{}
	data := pack.Files["data.zip"]
	if !tags[data.Tag] {
		return m, corrupt
	}
	dataFile := File{data.Name, data.Size, data.SHA256, []string{base + data.Tag + "/data.zip"}, nil, "offline"}
	jsonFiles, e := p.inspectWith(&dataFile, Rule{Unzip: s.ExtractJSON, To: "json"}, func(z *zip.Reader) error {
		if s.ExtractJSON {
			branch := meta.Branches["data"]
			if branch.Index != "manifest.json" {
				return corrupt
			}
			if err := checkCatalog(z, branch.SHA256, meta.SchemaVersion); err != nil {
				return err
			}
		}
		if !s.Extract {
			return nil
		}
		for _, member := range z.File {
			if member.Name != "assets/images.json" {
				continue
			}
			if member.UncompressedSize64 > maxMeta {
				return corrupt
			}
			rc, e := member.Open()
			if e != nil {
				return e
			}
			defer rc.Close()
			raw, e := io.ReadAll(io.LimitReader(rc, maxMeta+1))
			if e != nil {
				return e
			}
			var doc struct{ Files map[string]map[string]string }
			if json.Unmarshal(raw, &doc) != nil || doc.Files == nil {
				return corrupt
			}
			identPattern := regexp.MustCompile("^[a-f0-9]{64}$")
			imagePattern := regexp.MustCompile("^[a-f0-9]/[a-f0-9]{64}[.](webp|png|jpe?g)$")
			for ident, variants := range doc.Files {
				if !identPattern.MatchString(ident) {
					return corrupt
				}
				for _, tier := range s.Tiers {
					if tier == "original" {
						continue
					}
					key := variants[tier]
					if !imagePattern.MatchString(key) || key[0] != ident[0] {
						return corrupt
					}
					expected["images-"+tier+"/"+key] = true
				}
			}
			return nil
		}
		return corrupt
	})
	if e != nil {
		return m, e
	}
	m.Files = append(m.Files, dataFile)
	if s.ExtractJSON {
		for i := range jsonFiles {
			jsonFiles[i].Group = "online-json"
		}
		m.Files = append(m.Files, jsonFiles...)
	}
	for name, a := range pack.Files {
		if name == "data.zip" {
			continue
		}
		if a.Name != name || !tags[a.Tag] {
			return m, corrupt
		}
		tier := ""
		if name != "data.zip" {
			match := imageZip.FindStringSubmatch(name)
			if match == nil {
				return m, errors.New("不支持的分片名称")
			}
			tier = match[1]
			if !slices.Contains(s.Tiers, tier) {
				continue
			}
		}
		f := File{name, a.Size, a.SHA256, []string{base + a.Tag + "/" + name}, nil, "offline"}
		expand := tier != "" && tier != "original" && s.Extract
		// The signed package index binds this exact ZIP. Recheck all cached
		// member paths and hashes against the current business index below.
		var entries []File
		known := false
		for _, old := range p.previous {
			if old.Path == name && old.Hash == f.Hash && old.Size == f.Size && old.Group == "offline" {
				known = true
			}
			if ar := old.Archive; expand && ar != nil && ar.Hash == f.Hash && ar.Size == f.Size && old.Path == "images-"+tier+"/"+ar.Member {
				old.Sources = f.Sources
				entries = append(entries, old)
			}
		}
		if !known || expand && len(entries) == 0 {
			entries, e = p.inspectWith(&f, Rule{Unzip: expand, To: "images-" + tier}, func(*zip.Reader) error { return nil })
			if e != nil {
				return m, e
			}
		}
		m.Files = append(m.Files, f)
		if expand {
			for _, file := range entries {
				if !expected[file.Path] || strings.TrimSuffix(path.Base(file.Path), path.Ext(file.Path)) != file.Hash || file.Archive.Member[0] != name[len(name)-5] {
					return m, corrupt
				}
				delete(expected, file.Path)
				file.Group = "online-" + tier
				m.Files = append(m.Files, file)
			}
		}
	}
	if len(expected) != 0 {
		return m, errors.New("索引图片缺失")
	}
	return finish(m, p)
}

// The business manifest stays under json/ so it cannot shadow the node manifest.
func checkCatalog(z *zip.Reader, digest, schema string) error {
	var catalog struct {
		SchemaVersion string
		Files         map[string]struct {
			SHA256 string
			Size   int64
		}
	}
	safeName := regexp.MustCompile(`^(?:[a-z0-9_-]+/)*[a-z0-9_-]+\.json$`)
	read := func(f *zip.File) ([]byte, error) {
		if f.UncompressedSize64 > maxMeta || !safeName.MatchString(f.Name) || !f.Mode().IsRegular() {
			return nil, corrupt
		}
		r, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer r.Close()
		b, err := io.ReadAll(io.LimitReader(r, maxMeta+1))
		if err != nil || len(b) > maxMeta || !json.Valid(b) {
			return nil, corrupt
		}
		return b, nil
	}
	for _, f := range z.File {
		if f.Name == "manifest.json" {
			b, err := read(f)
			if err != nil || Sum(b) != digest || json.Unmarshal(b, &catalog) != nil || catalog.SchemaVersion != schema {
				return corrupt
			}
			break
		}
	}
	if len(catalog.Files) == 0 || len(catalog.Files)+1 != len(z.File) {
		return corrupt
	}
	for _, f := range z.File {
		if f.Name == "manifest.json" {
			continue
		}
		item, ok := catalog.Files[f.Name]
		if !ok || item.Size != int64(f.UncompressedSize64) {
			return corrupt
		}
		b, err := read(f)
		if err != nil || Sum(b) != item.SHA256 {
			return corrupt
		}
	}
	return nil
}

func checkSequence(s Source, old Ref, next Manifest) error {
	switch s.Adapter {
	case "planet-data":
		before, _ := strconv.ParseInt(strings.TrimPrefix(old.Version, "data-"), 10, 64)
		after, e := strconv.ParseInt(strings.TrimPrefix(next.Version, "data-"), 10, 64)
		if e != nil || after < before {
			return errors.New("资料序号回退")
		}
	case "toolbox":
		if !semver.IsValid(next.Version) || semver.Compare(next.Version, old.Version) < 0 {
			return errors.New("软件版本回退")
		}
	}
	return nil
}
