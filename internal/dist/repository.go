package dist

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type RepositoryOptions struct {
	Site                        string
	GitHubProxy                 string
	Repo, Node, PublicKey, Data string
	HTTPS                       bool
	ExtraHosts                  []string
	Overrides, Limits           Defaults
}

// Bind a volume to one repository and one registered node. Keep the two
// signed envelopes intact so offline restarts never need a new trust decision.
type binding struct {
	Repo, Node, Key string
	Index, Nodes    []byte
}
type repository struct {
	options RepositoryOptions
	file    string
	domains string
}

var ownerRE = regexp.MustCompile("^[A-Za-z0-9]([A-Za-z0-9-]{0,37}[A-Za-z0-9])?$")
var nameRE = regexp.MustCompile("^[A-Za-z0-9._-]{1,100}$")
var domainRE = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?([.][a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*[.][a-z]{2,63}$")

func validRepo(repo string) bool {
	owner, name, _ := strings.Cut(repo, "/")
	return ownerRE.MatchString(owner) && nameRE.MatchString(name) && !strings.HasSuffix(name, ".")
}

func repoConfig(o RepositoryOptions) (Config, error) {
	owner, name, _ := strings.Cut(o.Repo, "/")
	if !validRepo(o.Repo) {
		return Config{}, errors.New("DIST_REPO 需要 GitHub 的 owner/repo")
	}
	if !idRE.MatchString(o.Node) || !Safe(o.Node) {
		return Config{}, errors.New("请用 DIST_NODE 指定已登记的节点 ID")
	}
	site := strings.ToLower(owner) + ".github.io"
	pages := "https://" + site
	if !strings.EqualFold(name, site) {
		pages += "/" + name
	}
	hosts := []string{"raw.githubusercontent.com", site, "github.com", "api.github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com"}
	for _, h := range o.ExtraHosts {
		if !domainRE.MatchString(h) || len(h) > 253 {
			return Config{}, errors.New("DIST_EXTRA_HOSTS 仅接受逗号分隔的主机名")
		}
		hosts = append(hosts, h)
	}
	roots := []string{"https://raw.githubusercontent.com/" + o.Repo + "/dist", pages}
	cors := "https://" + site
	if o.Site != "" {
		if !domainRE.MatchString(o.Site) || strings.HasSuffix(o.Site, ".local") {
			return Config{}, errors.New("DIST_SITE 需要官网主机名")
		}
		origin := "https://" + o.Site
		hosts = append(hosts, o.Site)
		roots = append(roots, origin)
		cors += "," + origin
	}
	return Config{GitHubProxy: o.GitHubProxy, BundleRepo: o.Repo, ID: o.Node, Roots: roots, Hosts: hosts, Data: o.Data, Listen4: "0.0.0.0:8080", Listen6: "[::]:8080", CORS: cors}, nil
}

// Local overrides replace the signed defaults. Local caps always win.
// The interval is bounded from below rather than above.
func (o *RepositoryOptions) ReadLimits(get func(string) string) error {
	for _, p := range []struct {
		name         string
		value, limit *int
		min, max     int
	}{
		{"BANDWIDTH", &o.Overrides.Bandwidth, &o.Limits.Bandwidth, 1, 100000},
		{"REQUEST_LIMIT", &o.Overrides.Request, &o.Limits.Request, 1, 100000},
		{"STORAGE", &o.Overrides.Storage, &o.Limits.Storage, 1, 1048576},
		{"CONCURRENCY", &o.Overrides.Concurrency, &o.Limits.Concurrency, 1, 128},
		{"INTERVAL", &o.Overrides.Interval, &o.Limits.Interval, 10, 86400},
	} {
		prefix := "DIST_MAX_"
		if p.name == "INTERVAL" {
			prefix = "DIST_MIN_"
		}
		for name, dst := range map[string]*int{"DIST_" + p.name: p.value, prefix + p.name: p.limit} {
			if s := get(name); s != "" {
				n, e := strconv.Atoi(s)
				if e != nil || n < p.min || n > p.max {
					return fmt.Errorf("%s 需为 %d 到 %d 的整数", name, p.min, p.max)
				}
				*dst = n
			}
		}
	}
	return nil
}

func first(values ...int) int {
	for _, v := range values {
		if v > 0 {
			return v
		}
	}
	return 0
}

func (o RepositoryOptions) effective(d Defaults) Defaults {
	v, l := o.Overrides, o.Limits
	// A higher remote value requires an explicit increase of the local ceiling.
	return Defaults{
		Bandwidth:   min(first(v.Bandwidth, d.Bandwidth, 150), first(l.Bandwidth, v.Bandwidth, 150)),
		Request:     min(first(v.Request, d.Request, 50), first(l.Request, v.Request, 50)),
		Storage:     min(first(v.Storage, d.Storage, 100), first(l.Storage, v.Storage, 100)),
		Concurrency: min(first(v.Concurrency, d.Concurrency, 8), first(l.Concurrency, v.Concurrency, 8)),
		Interval:    max(first(v.Interval, d.Interval, 300), first(l.Interval, v.Interval, 30)),
	}
}

func validPublicKey(k string) bool {
	b, err := base64.StdEncoding.Strict().DecodeString(k)
	return err == nil && len(b) == 32 && base64.StdEncoding.EncodeToString(b) == k
}

func NewRepository(o RepositoryOptions) (*Agent, error) {
	return openRepository(o, func(raw string) ([]byte, error) {
		return (Policy{Hosts: []string{"raw.githubusercontent.com"}, Timeout: 20 * time.Second}).Read(raw)
	}, (*Agent).discover)
}

func openRepository(o RepositoryOptions, readKey func(string) ([]byte, error), lookup func(*Agent) (catalog, error)) (*Agent, error) {
	c, e := repoConfig(o)
	if e != nil {
		return nil, e
	}
	if o.Data == "" {
		return nil, denied
	}
	if e = os.MkdirAll(o.Data, 0755); e != nil {
		return nil, e
	}
	file := filepath.Join(o.Data, "repository.json")
	unlock, e := lock(file + ".lock")
	if e != nil {
		return nil, e
	}
	defer unlock()
	var saved binding
	b, e := os.ReadFile(file)
	cached := e == nil
	switch {
	case cached:
		if json.Unmarshal(b, &saved) != nil || !strings.EqualFold(saved.Repo, o.Repo) || saved.Node != o.Node || !validPublicKey(saved.Key) {
			return nil, errors.New("数据卷的仓库或节点不匹配，请核对参数并使用独立数据卷")
		}
		if o.PublicKey != "" && o.PublicKey != saved.Key {
			return nil, errors.New("指定的公钥与本地已固定的公钥不同")
		}
		c.Keys = []string{saved.Key}
	case !os.IsNotExist(e):
		return nil, e
	case o.PublicKey != "":
		c.Keys = []string{o.PublicKey}
	default:
		keys, err := readKey(c.Roots[0] + "/publisher.pub")
		if err != nil || len(keys) > 4096 {
			return nil, errors.New("无法读取 dist 分支的 publisher.pub，可设置 DIST_PUBLIC_KEY")
		}
		c.Keys = strings.Fields(string(keys))
	}
	if len(c.Keys) == 0 || len(c.Keys) > 32 || slices.ContainsFunc(c.Keys, func(k string) bool { return !validPublicKey(k) }) {
		return nil, errors.New("发布公钥格式错误")
	}
	a, e := New(c)
	if e != nil {
		return nil, e
	}
	a.repository = &repository{options: o, file: file}
	if o.HTTPS {
		a.domains = make(chan string, 1)
	}
	var cat catalog
	if cached {
		cat.raw, cat.signedNodes = saved.Index, saved.Nodes
		if _, err := decode(saved.Index, a.Keys, &cat.best, false); err != nil {
			return nil, err
		}
		h, err := decode(saved.Nodes, a.Keys, &cat.nodes, false)
		if err != nil || h != cat.best.NodesHash || cat.nodes.Revision != cat.best.Revision || cat.nodes.Family != "all" {
			return nil, corrupt
		}
	} else {
		cat, e = lookup(a)
		if e != nil {
			return nil, e
		}
		// Pin only the key that actually signed the current index.
		var env Envelope
		if json.Unmarshal(cat.raw, &env) != nil {
			return nil, corrupt
		}
		i := slices.IndexFunc(a.Keys, func(k string) bool { return Sum(Key(k))[:16] == env.Key })
		if i < 0 {
			return nil, corrupt
		}
		a.Keys = []string{a.Keys[i]}
		if _, err := decode(cat.signedNodes, a.Keys, &cat.nodes, false); err != nil {
			return nil, err
		}
	}
	if e = a.applyCatalog(cat); e != nil {
		return nil, e
	}
	fmt.Fprintf(os.Stderr, "仓库 %s，节点 %s，已固定发布公钥 %s\n", o.Repo, o.Node, a.Keys[0])
	return a, nil
}

func httpsNames(endpoints map[string]string) (string, error) {
	var names []string
	for _, raw := range endpoints {
		u, e := url.Parse(raw)
		if e != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" && u.Port() != "443" || u.Path != "" && u.Path != "/" || u.RawQuery != "" || u.Fragment != "" {
			return "", errors.New("自动 HTTPS 需要不带子路径的 HTTPS 域名")
		}
		h := strings.ToLower(u.Hostname())
		if len(h) > 253 || !domainRE.MatchString(h) || strings.HasSuffix(h, ".local") {
			return "", errors.New("HTTPS 域名不合法")
		}
		names = append(names, h)
	}
	if len(names) < 1 || len(names) > 3 {
		return "", denied
	}
	slices.Sort(names)
	return strings.Join(slices.Compact(names), ", "), nil
}

func (a *Agent) Domains() <-chan string { return a.domains }

func (a *Agent) applyCatalog(cat catalog) error {
	r := a.repository
	var n *Node
	for i := range cat.nodes.Nodes {
		v := &cat.nodes.Nodes[i]
		if v.ID == a.ID {
			if n != nil || v.Type != "agent" || !v.Enabled {
				return errors.New("节点类型错误、重复或已停用")
			}
			n = v
		}
	}
	if n == nil {
		return fmt.Errorf("签名目录中没有已启用的 Agent 节点 %s，请先在后台登记并发布", a.ID)
	}
	var names string
	if a.domains != nil {
		var err error
		names, err = httpsNames(n.Endpoints)
		if err != nil {
			return err
		}
	}
	var defaults Defaults
	if n.Defaults != nil {
		defaults = *n.Defaults
	}
	d := r.options.effective(defaults)
	if d.Interval > 86400 {
		return errors.New("同步间隔超限")
	}
	if e := a.pin(cat); e != nil {
		return e
	}
	a.mu.Lock()
	a.Projects = slices.Clone(n.Projects)
	a.Interval = d.Interval
	a.MaxBytes = int64(d.Storage) << 30
	if a.Concurrency != d.Concurrency {
		a.Concurrency = d.Concurrency
		a.slots = make(chan struct{}, d.Concurrency)
	}
	a.PerRequest = d.Request * 1000000
	if a.Total != d.Bandwidth*1000000 {
		a.Total = d.Bandwidth * 1000000
		a.limit = limiter(a.Total)
	}
	a.mu.Unlock()
	if names != r.domains {
		r.domains = names
		select {
		case <-a.domains:
		default:
		}
		a.domains <- names
	}
	return nil
}
