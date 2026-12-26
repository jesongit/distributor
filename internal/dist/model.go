package dist

import (
	"crypto/ed25519"
	"crypto/sha256"
	"distributor/schemas"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/text/unicode/norm"
	"gopkg.in/yaml.v3"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type Source struct {
	Type        string   `json:"type"`
	URL         string   `json:"url,omitempty"`
	Repo        string   `json:"repo,omitempty"`
	Tag         string   `json:"tag,omitempty"`
	Version     string   `json:"version,omitempty"`
	Hash        string   `json:"sha256,omitempty"`
	Path        string   `json:"path,omitempty"`
	Adapter     string   `json:"adapter,omitempty"`
	PublicKey   string   `json:"public_key,omitempty"`
	Tiers       []string `json:"tiers,omitempty"`
	Extract     bool     `json:"extract_images,omitempty"`
	ExtractJSON bool     `json:"extract_json,omitempty"`
}
type Rule struct {
	Match  string `json:"match"`
	To     string `json:"to,omitempty"`
	Unzip  bool   `json:"unzip,omitempty"`
	Member string `json:"member,omitempty"`
}
type Basic struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Enabled     bool   `json:"enabled"`
}
type Project struct {
	Basic
	Source   Source `json:"source"`
	Rules    []Rule `json:"rules,omitempty"`
	Archived bool   `json:"archived,omitempty"`
	Keep     *int   `json:"keep,omitempty"`
}
type Defaults struct {
	Bandwidth   int `json:"bandwidth_mbps,omitempty"`
	Request     int `json:"request_mbps,omitempty"`
	Storage     int `json:"storage_gib,omitempty"`
	Concurrency int `json:"concurrency,omitempty"`
	Interval    int `json:"interval_seconds,omitempty"`
}
type Node struct {
	Basic
	V2Groups  map[string][]string `json:"v2_groups,omitempty"`
	Defaults  *Defaults           `json:"defaults,omitempty"`
	Type      string              `json:"type"`
	Projects  []string            `json:"projects"`
	Endpoints map[string]string   `json:"endpoints"`
	Priority  int                 `json:"priority"`
	Region    string              `json:"region,omitempty"`
	Target    string              `json:"target,omitempty"`
}
type Registry struct {
	Projects []Project
	Nodes    []Node
}
type Archive struct {
	Hash   string `json:"sha256"`
	Size   int64  `json:"size"`
	Member string `json:"member"`
}
type File struct {
	Path    string   `json:"path"`
	Size    int64    `json:"size"`
	Hash    string   `json:"sha256"`
	Sources []string `json:"sources"`
	Archive *Archive `json:"archive,omitempty"`
	Group   string   `json:"group,omitempty"`
}
type Manifest struct {
	Schema   int    `json:"schema_version"`
	Project  string `json:"project"`
	Version  string `json:"version"`
	Revision int64  `json:"revision"`
	Files    []File `json:"files"`
}
type Ref struct {
	Project  string `json:"project"`
	Version  string `json:"version"`
	Revision int64  `json:"revision"`
	Hash     string `json:"sha256"`
	Path     string `json:"path"`
}
type History struct {
	Project  string `json:"project"`
	Versions []Ref  `json:"versions"`
}
type Card struct {
	Basic
	Type   string `json:"type"`
	Latest *Ref   `json:"latest,omitempty"`
	Keep   *int   `json:"keep,omitempty"`
}
type Index struct {
	ConfigHash string `json:"config_sha256"`
	Revision   int64  `json:"revision"`
	Projects   []Card `json:"projects"`
	NodesHash  string `json:"nodes_sha256"`
}
type Nodes struct {
	Revision int64  `json:"revision"`
	Family   string `json:"family"`
	Nodes    []Node `json:"nodes"`
}
type Envelope struct {
	Key       string `json:"key_id,omitempty"`
	Payload   []byte `json:"payload"`
	Signature []byte `json:"signature"`
}

func JSON(x any) []byte {
	b, e := json.Marshal(x)
	if e != nil {
		panic(e)
	}
	return b
}
func Sum(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func Hash(r io.Reader) (string, int64, error) {
	h := sha256.New()
	n, e := io.Copy(h, r)
	return fmt.Sprintf("%x", h.Sum(nil)), n, e
}
func Key(s string) []byte { b, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(s)); return b }
func Sign(k ed25519.PrivateKey, v any) []byte {
	b := JSON(v)
	return JSON(Envelope{Sum(k[32:])[:16], b, ed25519.Sign(k, b)})
}
func decode(b []byte, keys []string, out any, upstream bool) (string, error) {
	var env Envelope
	if json.Unmarshal(b, &env) == nil {
		for _, s := range keys {
			k := Key(s)
			if len(k) == 32 && (upstream || env.Key == Sum(k)[:16]) && ed25519.Verify(k, env.Payload, env.Signature) {
				return Sum(env.Payload), json.Unmarshal(env.Payload, out)
			}
		}
	}
	return "", errors.New("签名不可信")
}

var idRE = regexp.MustCompile("^[a-z][a-z0-9-]{0,47}$")
var simple = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._+-]{0,95}$")
var device = regexp.MustCompile("(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9])([.]|$)")

func Safe(s string) bool {
	if len(s) > 800 || !norm.NFC.IsNormalString(s) || strings.ContainsAny(s, "\\:%?#*<>|\"") || !filepath.IsLocal(s) {
		return false
	}
	for _, p := range strings.Split(s, "/") {
		if p == "" || len(p) > 240 || p[0] == '.' || strings.TrimSpace(p) != p || strings.HasSuffix(p, ".") || device.MatchString(p) || strings.IndexFunc(p, func(r rune) bool { return r < 32 || r == 127 }) >= 0 {
			return false
		}
	}
	return true
}
func Slug(v string) string {
	if simple.MatchString(v) && Safe(v) && strings.ToLower(v) == v && v != "latest.json" && v != "versions.json" {
		return v
	}
	return "~" + Sum([]byte(v))
}
func Dir(id, v string) string { return "projects/" + id + "/" + Slug(v) }
func (m Manifest) Ref() Ref {
	return Ref{m.Project, m.Version, m.Revision, Sum(JSON(m)), fmt.Sprintf("%s/r%d.json", Dir(m.Project, m.Version), m.Revision)}
}
func (m Manifest) Check(p Policy) error {
	return m.validate(&p)
}
func (m Manifest) validate(p *Policy) error {
	if err := schemas.Validate("manifest", JSON(m)); err != nil || len(JSON(m)) > 17<<20 {
		return errors.New("清单字段不合法")
	}
	seen := map[string]bool{"manifest.json": true}
	for _, f := range m.Files {
		name := strings.ToLower(f.Path)
		if !Safe(name) || !Safe(f.Path) || seen[name] || f.Size > maxFile {
			return errors.New("路径或大小冲突 " + f.Path)
		}
		seen[name] = true
		if a := f.Archive; a != nil && (!Safe(a.Member) || a.Size > maxFile) {
			return errors.New("非法归档")
		}
		for _, u := range f.Sources {
			if p != nil && p.Allow(u) != nil {
				return denied
			}
		}
	}
	for n := range seen {
		for d := path.Dir(n); d != "."; d = path.Dir(d) {
			if seen[d] {
				return errors.New("文件与目录冲突")
			}
		}
	}
	return nil
}
func Load(root string, p Policy) (Registry, error) {
	var r Registry
	ids := map[string]bool{}
	for _, kind := range []string{"project", "node"} {
		dir := filepath.Join(root, kind+"s")
		files, e := os.ReadDir(dir)
		if e != nil {
			return r, e
		}
		for _, f := range files {
			if f.Name() == ".gitkeep" {
				continue
			}
			id := strings.TrimSuffix(f.Name(), ".yaml")
			if f.Type()&os.ModeSymlink != 0 || id == f.Name() || !idRE.MatchString(id) || !Safe(id) {
				return r, errors.New("非法配置文件名")
			}
			b, e := os.ReadFile(filepath.Join(dir, f.Name()))
			if e != nil {
				return r, e
			}
			var obj map[string]any
			d := yaml.NewDecoder(strings.NewReader(string(b)))
			if len(b) > 65536 || d.Decode(&obj) != nil || d.Decode(new(any)) != io.EOF || obj["id"] != id {
				return r, fmt.Errorf("%s YAML 或 id 无效", id)
			}
			b = JSON(obj)
			if e = schemas.Validate(kind, b); e != nil {
				return r, fmt.Errorf("%s 字段校验失败", id)
			}
			if kind == "project" {
				var x Project
				if json.Unmarshal(b, &x) != nil || ids[id] || x.Archived && x.Enabled {
					return r, errors.New("项目状态冲突")
				}
				s := x.Source
				if s.ExtractJSON && s.Adapter != "planet-data" {
					return r, errors.New("只有资料适配器可展开业务 JSON")
				}
				if s.URL != "" {
					if e = p.Allow(s.URL); e != nil {
						return r, e
					}
				}
				if s.Path != "" && !Safe(s.Path) || s.Repo != "" && !Safe(s.Repo) || s.Tag != "" && !simple.MatchString(s.Tag) || (s.Adapter != "" || s.Type == "manifest") && len(Key(s.PublicKey)) != 32 || s.Adapter != "" && s.Type != "github-release" {
					return r, errors.New("来源参数无效")
				}
				for _, rule := range x.Rules {
					for _, glob := range []string{rule.Match, rule.Member} {
						if _, e = path.Match(glob, ""); e != nil || strings.Contains(glob, "..") || strings.ContainsAny(glob, "\\:") {
							return r, errors.New("筛选表达式无效")
						}
					}
					if rule.To != "" && !Safe(strings.TrimSuffix(rule.To, "/")) {
						return r, errors.New("映射路径无效")
					}
				}
				r.Projects = append(r.Projects, x)
				ids[id] = true
			} else {
				var n Node
				if json.Unmarshal(b, &n) != nil {
					return r, errors.New("节点无效")
				}
				// Expand only in the registry. Signed v1 snapshots and upload
				// workers continue to receive a deterministic list of real IDs.
				allProjects := len(n.Projects) == 1 && n.Projects[0] == "*"
				if allProjects {
					n.Projects = make([]string, 0, len(r.Projects))
					for _, project := range r.Projects {
						if project.Enabled && !project.Archived {
							n.Projects = append(n.Projects, project.ID)
						}
					}
				}
				for _, id := range n.Projects {
					if !ids[id] {
						return r, errors.New("项目未登记 " + id)
					}
				}
				for id := range n.V2Groups {
					if !ids[id] || !allProjects && !slices.Contains(n.Projects, id) {
						return r, errors.New("v2 资源组未绑定项目 " + id)
					}
				}
				for family, u := range n.Endpoints {
					if e = p.nodeEndpoint(n.Type, family, u); e != nil {
						return r, e
					}
				}
				if slices.ContainsFunc(r.Nodes, func(v Node) bool { return v.ID == id }) {
					return r, errors.New("重复节点")
				}
				r.Nodes = append(r.Nodes, n)
			}
		}
	}
	return r, nil
}
