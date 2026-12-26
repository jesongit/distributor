package dist

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/time/rate"
	"gopkg.in/yaml.v3"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	atom "sync/atomic"
	"time"
)

type Config struct {
	RequireV2   bool                `yaml:"require_v2"`
	V2Groups    map[string][]string `yaml:"v2_groups"`
	GitHubProxy string              `yaml:"github_proxy"`
	BundleRepo  string              `yaml:"bundle_repo"`
	ID          string              `yaml:"id"`
	Roots       []string            `yaml:"roots"`
	Keys        []string            `yaml:"keys"`
	Hosts       []string            `yaml:"hosts"`
	Projects    []string            `yaml:"projects"`
	Private     bool                `yaml:"private"`
	Local       bool                `yaml:"test_loopback"`
	Data        string              `yaml:"data"`
	Listen4     string              `yaml:"listen4"`
	Listen6     string              `yaml:"listen6"`
	CORS        string              `yaml:"cors"`
	Interval    int                 `yaml:"interval_seconds"`
	MaxBytes    int64               `yaml:"max_bytes"`
	Concurrency int                 `yaml:"concurrency"`
	PerRequest  int                 `yaml:"request_bps"`
	Total       int                 `yaml:"total_bps"`
}
type Ready struct {
	Ref
	Time time.Time `json:"synced_at"`
}
type Status struct {
	ID       string           `json:"id"`
	Projects map[string]Ready `json:"projects"`
}
type Agent struct {
	proxyCooldown atom.Int64
	Config
	repository *repository
	pruned     int64
	// Domain changes are consumed only when the operator enabled HTTPS.
	domains chan string
	mu      sync.RWMutex
	mirror  mirror
	status  Status
	paths   map[string]string
	limit   *rate.Limiter
	slots   chan struct{}
}

func ReadConfig(file string) (Config, error) {
	b, e := os.ReadFile(file)
	if e != nil {
		return Config{}, e
	}
	var c Config
	d := yaml.NewDecoder(bytes.NewReader(b))
	d.KnownFields(true)
	if e = d.Decode(&c); e != nil {
		return c, errors.New("本地配置格式错误")
	}
	return c, nil
}
func (a *Agent) policy() Policy {
	return Policy{Hosts: a.Hosts, Local: a.Local, GitHubProxy: a.GitHubProxy, cooldown: &a.proxyCooldown}
}
func New(c Config) (*Agent, error) {
	c.GitHubProxy = strings.TrimSuffix(c.GitHubProxy, "/")
	if !validProxy(c.GitHubProxy) {
		return nil, errors.New("DIST_GITHUB_PROXY 必须是 HTTPS 域名根地址")
	}
	if c.BundleRepo != "" && !validRepo(c.BundleRepo) {
		return nil, errors.New("整包仓库需要 owner/repo")
	}
	if !idRE.MatchString(c.ID) || len(c.Roots) == 0 || len(c.Keys) == 0 || c.Data == "" || c.Concurrency < 0 || c.Concurrency > 128 || c.MaxBytes < 0 || c.Total < 0 || c.PerRequest < 0 {
		return nil, errors.New("节点配置不完整")
	}
	for _, k := range c.Keys {
		if len(Key(k)) != 32 {
			return nil, errors.New("无效公钥")
		}
	}
	for _, id := range c.Projects {
		if !idRE.MatchString(id) {
			return nil, denied
		}
	}
	a := &Agent{Config: c, status: Status{c.ID, map[string]Ready{}}, paths: map[string]string{}, slots: make(chan struct{}, max(1, c.Concurrency)), limit: limiter(c.Total)}
	for _, u := range c.Roots {
		if a.policy().Allow(u) != nil {
			return nil, denied
		}
	}
	abs, e := filepath.Abs(c.Data)
	if e != nil || filepath.Dir(abs) == abs {
		return nil, denied
	}
	a.Data = abs
	if e := os.MkdirAll(c.Data, 0755); e != nil {
		return nil, e
	}
	if e := a.recover(); e != nil {
		return nil, e
	}
	if e := a.restoreV2(); e != nil {
		return nil, fmt.Errorf("恢复 v2: %w", e)
	}
	if err := a.restoreMirror(); err != nil {
		fmt.Fprintf(os.Stderr, "全局目录缓存校验失败，等待重新同步: %v\n", err)
	}
	return a, nil
}
func (a *Agent) public(name string) string { return filepath.Join(a.Data, "public", name) }
func (a *Agent) Status() Status {
	a.mu.RLock()
	defer a.mu.RUnlock()
	s := Status{a.ID, map[string]Ready{}}
	for k, v := range a.status.Projects {
		s.Projects[k] = v
	}
	return s
}
func (a *Agent) record(m Manifest, r Ready) {
	a.mu.Lock()
	defer a.mu.Unlock()
	dir := Dir(m.Project, m.Version)
	for _, f := range m.Files {
		a.paths["/"+dir+"/"+f.Path] = f.Hash
	}
	a.paths["/"+dir+"/manifest.json"] = ""
	a.status.Projects[m.Project] = r
}
func (a *Agent) recover() error {
	if e := filepath.WalkDir(a.Data, func(_ string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.Type()&os.ModeSymlink != 0 {
			return denied
		}
		return nil
	}); e != nil {
		return e
	}
	return filepath.WalkDir(a.Data, func(name string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.Type()&os.ModeSymlink != 0 {
			return denied
		}
		if d.IsDir() || d.Name() != "latest.json" {
			return nil
		}
		id := filepath.Base(filepath.Dir(name))
		if !idRE.MatchString(id) || a.public("projects/"+id+"/latest.json") != name {
			return nil
		}
		var r Ready
		b, e := os.ReadFile(name)
		if e != nil || json.Unmarshal(b, &r) != nil || r.Project != id {
			return corrupt
		}
		dirs, _ := os.ReadDir(filepath.Dir(name))
		var found bool
		for _, dir := range dirs {
			if !dir.IsDir() {
				continue
			}
			root := filepath.Join(filepath.Dir(name), dir.Name())
			b, e = os.ReadFile(filepath.Join(root, "manifest.json"))
			if e != nil {
				return e
			}
			var m Manifest
			h, e := decode(b, a.Keys, &m, false)
			if e != nil || h != m.Ref().Hash || m.Check(a.policy()) != nil || m.Project != id || Slug(m.Version) != dir.Name() {
				return corrupt
			}
			if m.Revision > r.Revision {
				// 同版修订在替换 manifest 之后、提交 latest 之前断电，回到旧签名原文。
				if m.Version != r.Version {
					continue
				}
				backup, err := os.ReadFile(filepath.Join(a.Data, "records", id, fmt.Sprintf("%d.json", r.Revision)))
				if err != nil {
					return corrupt
				}
				var saved Manifest
				if digest, err := decode(backup, a.Keys, &saved, false); err != nil || digest != r.Hash || saved.Ref() != r.Ref || saved.Check(a.policy()) != nil {
					return corrupt
				}
				m = saved
				if err = atomic(filepath.Join(root, "manifest.json"), backup); err != nil {
					return err
				}
			}
			for _, f := range m.Files {
				if !valid(filepath.Join(root, f.Path), f.Hash, f.Size) {
					return corrupt
				}
			}
			if m.Ref() == r.Ref {
				found = true
			}
			a.record(m, r)
		}
		if !found {
			return corrupt
		}
		return nil
	})
}

type catalog struct {
	best             Index
	nodes            Nodes
	raw, signedNodes []byte
	origin           string
}

func (a *Agent) discover() (catalog, error) {
	var found catalog
	var best Index
	file := filepath.Join(a.Data, "index.json")
	if b, e := os.ReadFile(file); e == nil {
		if _, e = decode(b, a.Keys, &best, false); e != nil {
			return found, e
		}
	} else if !os.IsNotExist(e) {
		return found, e
	}
	for _, root := range a.Roots {
		base := strings.TrimRight(root, "/") + "/api/v1/"
		b, e := a.policy().Read(base + "projects.json")
		if e != nil {
			continue
		}
		var idx Index
		if _, e = decode(b, a.Keys, &idx, false); e != nil || idx.Revision < best.Revision || idx.Revision == best.Revision && !bytes.Equal(JSON(idx), JSON(best)) {
			continue
		}
		nb, e := a.policy().Read(base + "nodes.json")
		if e != nil {
			continue
		}
		var ns Nodes
		if h, e := decode(nb, a.Keys, &ns, false); e != nil || h != idx.NodesHash || ns.Revision != idx.Revision || ns.Family != "all" {
			continue
		}
		best = idx
		found = catalog{idx, ns, b, nb, base}
	}
	if found.origin == "" {
		return found, errors.New("没有可信且足够新的目录")
	}
	return found, nil
}

func (a *Agent) allowedProjects(nodes Nodes) []string {
	if a.repository == nil && a.Private {
		return a.Projects
	}
	var allowed []string
	for _, n := range nodes.Nodes {
		if n.ID == a.ID && n.Enabled && n.Type == "agent" {
			for _, id := range n.Projects {
				if a.repository != nil || slices.Contains(a.Projects, id) {
					allowed = append(allowed, id)
				}
			}
		}
	}
	return allowed
}

func (a *Agent) PreviewRetention() ([]string, error) {
	release, err := lock(filepath.Join(a.Data, "snapshots.lock"))
	if err != nil {
		return nil, err
	}
	defer release()
	cat, err := a.discover()
	if err != nil {
		return nil, err
	}
	list := []string{}
	err = a.retire(cat.best, a.allowedProjects(cat.nodes), &list)
	return list, err
}

func (a *Agent) Sync() error {
	// Pruning inspects all projects sharing the content cache.
	release, err := lock(filepath.Join(a.Data, "snapshots.lock"))
	if err != nil {
		return err
	}
	defer release()
	found, e := a.discover()
	if e != nil {
		return e
	}
	best, nodes, origin := found.best, found.nodes, found.origin
	if a.repository == nil {
		if e := a.pin(found); e != nil {
			return e
		}
	}
	if a.repository != nil {
		if e := a.applyCatalog(found); e != nil {
			return e
		}
	}
	allowed := a.allowedProjects(nodes)
	var errs []error
	for _, c := range best.Projects {
		if !slices.Contains(allowed, c.ID) || !c.Enabled || c.Latest == nil {
			continue
		}
		r := *c.Latest
		if retention(c.Keep) < 0 || r.Project != c.ID || r.Path != fmt.Sprintf("%s/r%d.json", Dir(c.ID, r.Version), r.Revision) {
			return corrupt
		}
		if a.Status().Projects[c.ID].Ref == r {
			continue
		}
		if err := a.syncProject(r, origin); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", c.ID, err))
		}
	}
	if err := a.syncMirror(found); err != nil {
		errs = append(errs, fmt.Errorf("同步全局目录: %w", err))
	}
	if err := a.syncV2(); err != nil {
		errs = append(errs, fmt.Errorf("同步 v2: %w", err))
	}
	if a.pruned != best.Revision {
		if err := a.prune(best, allowed); err != nil {
			errs = append(errs, fmt.Errorf("清理历史版本: %w", err))
		} else if len(errs) == 0 {
			a.pruned = best.Revision
		}
	}
	return errors.Join(errs...)
}
func (a *Agent) Install(r Ref, b []byte) error {
	release, err := lock(filepath.Join(a.Data, "snapshots.lock"))
	if err != nil {
		return err
	}
	defer release()
	a.pruned = 0
	return a.install(r, b)
}
func (a *Agent) install(r Ref, b []byte) error {
	var m Manifest
	h, e := decode(b, a.Keys, &m, false)
	if e != nil || h != r.Hash || m.Ref() != r || m.Check(a.policy()) != nil {
		return corrupt
	}
	unlock, e := lock(filepath.Join(a.Data, m.Project+".lock"))
	if e != nil {
		return e
	}
	defer unlock()
	name := a.public("projects/" + m.Project + "/latest.json")
	if prev, e := os.ReadFile(name); e == nil {
		var old Ready
		if json.Unmarshal(prev, &old) != nil || old.Revision > r.Revision || old.Revision == r.Revision && old.Ref != r {
			return errors.New("拒绝回退或同序冲突")
		}
		if old.Ref == r {
			return nil
		}
	} else if !os.IsNotExist(e) {
		return e
	}
	if e = a.space(m); e != nil {
		return e
	}
	stage, e := os.MkdirTemp(a.Data, ".stage-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(stage)
	if e = a.materialize(m, stage); e != nil {
		return e
	}
	if e = os.Chmod(stage, 0755); e != nil {
		return e
	}
	if e = atomic(filepath.Join(stage, "manifest.json"), b); e != nil {
		return e
	}
	dest := a.public(Dir(m.Project, m.Version))
	if e = os.MkdirAll(filepath.Dir(dest), 0755); e != nil {
		return e
	}
	if _, e = os.Stat(dest); e == nil {
		prev, e := os.ReadFile(filepath.Join(dest, "manifest.json"))
		if e != nil {
			return e
		}
		var before Manifest
		if h, err := decode(prev, a.Keys, &before, false); err != nil || h != before.Ref().Hash || before.Revision > m.Revision || before.Revision == m.Revision && before.Ref() != r || before.Check(a.policy()) != nil {
			return corrupt
		}
		existing, err := compatibleFiles(before, m, true)
		if err != nil {
			return err
		}
		for _, f := range before.Files {
			if !valid(filepath.Join(dest, f.Path), f.Hash, f.Size) {
				return corrupt
			}
		}
		// New links are not served until record() publishes the verified inventory.
		// An interrupted attempt may have already linked some identical members.
		for _, f := range m.Files {
			if existing[f.Path] {
				continue
			}
			dst := filepath.Join(dest, f.Path)
			if e = os.MkdirAll(filepath.Dir(dst), 0755); e != nil {
				return e
			}
			if e = os.Link(filepath.Join(stage, f.Path), dst); e != nil && (!os.IsExist(e) || !valid(dst, f.Hash, f.Size)) {
				return e
			}
		}
		if e = atomic(filepath.Join(a.Data, "records", m.Project, fmt.Sprintf("%d.json", before.Revision)), prev); e != nil {
			return e
		}
		if e = atomic(filepath.Join(dest, "manifest.json"), b); e != nil {
			return e
		}
	} else if e = os.Rename(stage, dest); e != nil {
		return e
	}
	ready := Ready{r, time.Now().UTC()}
	if e = atomic(name, JSON(ready)); e != nil {
		return e
	}
	a.record(m, ready)
	return atomic(a.public("status.json"), JSON(a.Status()))
}
func (a *Agent) pin(cat catalog) error {
	file, next := filepath.Join(a.Data, "index.json"), cat.best
	unlock, e := lock(file + ".lock")
	if e != nil {
		return e
	}
	defer unlock()
	if b, e := os.ReadFile(file); e == nil {
		var prev Index
		if _, e = decode(b, a.Keys, &prev, false); e != nil || prev.Revision > next.Revision || prev.Revision == next.Revision && !bytes.Equal(JSON(prev), JSON(next)) {
			return corrupt
		}
	} else if !os.IsNotExist(e) {
		return e
	}
	if r := a.repository; r != nil {
		if e := atomic(r.file, JSON(binding{r.options.Repo, a.ID, a.Keys[0], cat.raw, cat.signedNodes})); e != nil {
			return e
		}
	}
	return atomic(file, cat.raw)
}
