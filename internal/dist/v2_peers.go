package dist

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Peer addresses are derived only from the verified catalog. A ready record
// can narrow a binding, but cannot supply a URL or a different object digest.
type v2Peer struct {
	base, node string
	priority   int
	groups     []string
	elapsed    time.Duration
	sampled    int64
}

type v2Peers struct {
	ref        Ref
	policy     Policy
	candidates []v2Peer
	files      map[string]File
	samples    map[string]File
	limit      int
	interval   time.Duration
	mu         sync.Mutex
	next       time.Time
	ranked     []v2Peer
	failed     map[string]bool
	copied     map[string]int
}

func (a *Agent) peersV2(m Manifest, ref Ref, nodes []Node, self string) *v2Peers {
	p := &v2Peers{
		ref: ref, limit: max(1, min(4, a.Concurrency)), interval: time.Minute,
		policy: Policy{Hosts: a.Hosts, Local: a.Local, noRedirect: true, Timeout: 5 * time.Second},
		failed: map[string]bool{}, copied: map[string]int{},
	}
	seen := map[string]bool{}
	for _, n := range nodes {
		if n.ID == self {
			for _, base := range n.Endpoints {
				seen[strings.TrimRight(base, "/")] = true
			}
		}
	}
	for _, n := range nodes {
		if !n.Enabled || n.ID == self || (n.Type != "agent" && n.Type != "s3") || !slices.Contains(n.Projects, ref.Project) {
			continue
		}
		for _, family := range []string{"dual", "ipv4", "ipv6"} {
			base := strings.TrimRight(n.Endpoints[family], "/")
			if base == "" || seen[base] || p.policy.Allow(base) != nil {
				continue
			}
			seen[base] = true
			p.candidates = append(p.candidates, v2Peer{base: base, node: n.ID, priority: n.Priority, groups: n.V2Groups[ref.Project]})
		}
	}
	if len(p.candidates) == 0 {
		return nil
	}
	p.files = map[string]File{}
	p.samples = map[string]File{}
	for _, f := range m.Files {
		p.files[f.Hash] = f
		if prior, ok := p.samples[f.Group]; !ok || prior.Size < f.Size {
			p.samples[f.Group] = f
		}
	}
	return p
}

func (p *v2Peers) probe(c v2Peer) (v2Peer, bool) {
	raw, e := p.policy.Read(c.base + "/" + v2Pointer(p.ref.Project))
	if e != nil {
		return c, false
	}
	ready, e := parseReady(raw, p.ref.Project, c.node)
	if e != nil || ready.Ref != p.ref {
		return c, false
	}
	var sample File
	var groups []string
	for g, f := range p.samples {
		if !slices.Contains(ready.Groups, g) || len(c.groups) > 0 && !slices.Contains(c.groups, g) {
			continue
		}
		groups = append(groups, g)
		if sample.Hash == "" || f.Size > sample.Size {
			sample = f
		}
	}
	if len(groups) == 0 {
		return c, false
	}
	c.groups = groups
	// Include connection setup in the time to receive a bounded prefix.
	n := min(sample.Size, 64<<10)
	start := time.Now()
	if n > 0 {
		r, e := p.policy.get(c.base+"/"+v2Object(p.ref.Project, sample.Hash), http.Header{"Range": {fmt.Sprintf("bytes=0-%d", n-1)}})
		if e != nil {
			return c, false
		}
		defer r.Body.Close()
		if r.StatusCode != http.StatusOK && r.StatusCode != http.StatusPartialContent {
			return c, false
		}
		if _, e = io.CopyN(io.Discard, r.Body, n); e != nil {
			return c, false
		}
	}
	c.elapsed = time.Since(start)
	c.sampled = n
	return c, true
}

func (p *v2Peers) choices(group string) []v2Peer {
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Now().After(p.next) {
		var ranked []v2Peer
		var mu sync.Mutex
		_ = parallelV2(p.candidates, p.limit, func(c v2Peer) error {
			if !p.failed[c.base] {
				if v, ok := p.probe(c); ok {
					mu.Lock()
					ranked = append(ranked, v)
					mu.Unlock()
				}
			}
			return nil
		})
		slices.SortFunc(ranked, func(a, b v2Peer) int {
			return cmp.Or(cmp.Compare(a.elapsed.Milliseconds(), b.elapsed.Milliseconds()), cmp.Compare(a.priority, b.priority), strings.Compare(a.base, b.base))
		})
		p.ranked = ranked
		p.next = time.Now().Add(p.interval)
	}
	var out []v2Peer
	for _, c := range p.ranked {
		if !p.failed[c.base] && slices.Contains(c.groups, group) {
			out = append(out, c)
		}
	}
	return out
}

func (p *v2Peers) try(tmp string, f File, choices []v2Peer) bool {
	// Never reuse an origin ETag or a partial transfer across peers.
	path := tmp + ".peer"
	defer os.Remove(path)
	defer os.Remove(path + ".etag")
	pol := p.policy
	pol.Timeout = min(time.Hour, 15*time.Second+time.Duration(f.Size/(64<<10))*time.Second)
	for _, c := range choices {
		os.Remove(path)
		os.Remove(path + ".etag")
		url := c.base + "/" + v2Object(p.ref.Project, f.Hash)
		if pol.downloadRoute(url, path, f.Hash, f.Size) == nil && os.Rename(path, tmp) == nil {
			p.mu.Lock()
			p.copied[c.node]++
			p.mu.Unlock()
			return true
		}
		p.mu.Lock()
		p.failed[c.base] = true
		p.mu.Unlock()
	}
	return false
}

// Compare finishing the existing download with restarting on the peer.
// Require a margin because a short range is only an estimate.
func (c v2Peer) faster(size, current, previous int64, elapsed time.Duration) bool {
	if current >= size || c.sampled == 0 {
		return false
	}
	if current <= previous {
		return true
	}
	remaining := float64(size-current) * elapsed.Seconds() / float64(current-previous)
	restart := float64(size) * c.elapsed.Seconds() / float64(c.sampled)
	return restart*1.25 < remaining
}

func (p *v2Peers) fetch(origin Policy, tmp, h string, size int64, urls []string) error {
	upstream := func(pol Policy) error {
		e := corrupt
		for _, u := range urls {
			if e = pol.download(u, tmp, h, size); e == nil {
				break
			}
		}
		return e
	}
	if p == nil {
		return upstream(origin)
	}
	// A source ZIP may not itself be a published object.
	f, ok := p.files[h]
	if !ok {
		return upstream(origin)
	}
	if choices := p.choices(f.Group); len(choices) > 0 {
		if p.try(tmp, f, choices) {
			return nil
		}
		return upstream(origin)
	}
	if len(urls) == 0 {
		return corrupt
	}
	// A push target may finish while a pull is still downloading from GitHub.
	// Keep the existing transfer running until a usable mirror actually appears.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	switched := make(chan []v2Peer, 1)
	go func() {
		tick := time.NewTicker(p.interval)
		defer tick.Stop()
		var previous int64
		last := time.Now()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				choices := p.choices(f.Group)
				var current int64
				if st, err := os.Stat(tmp); err == nil {
					current = st.Size()
				}
				if len(choices) > 0 && choices[0].faster(size, current, previous, time.Since(last)) {
					switched <- choices
					cancel()
					return
				}
				previous, last = current, time.Now()
			}
		}
	}()
	pol := origin
	pol.ctx = ctx
	e := upstream(pol)
	if e == nil {
		return nil
	}
	select {
	case choices := <-switched:
		if p.try(tmp, f, choices) {
			return nil
		}
		return upstream(origin)
	default:
		return e
	}
}

func (a *Agent) materializeV2(need Manifest, stage string, ref Ref, nodes []Node, self string) error {
	peers := a.peersV2(need, ref, nodes, self)
	if peers != nil {
		// An extracted object on a peer is already materialized. If it is absent,
		// the normal path below verifies and opens its source archive just once.
		var members []File
		counts := map[string]int{}
		for _, f := range need.Files {
			if f.Archive != nil {
				counts[f.Archive.Hash]++
			}
		}
		for _, f := range need.Files {
			if f.Archive != nil {
				// Prefer a single archive over thousands of small requests on cold starts.
				if _, ok := peers.files[f.Archive.Hash]; ok || counts[f.Archive.Hash] > 16 {
					continue
				}
				if _, err := os.Stat(filepath.Join(a.Data, "cache", f.Archive.Hash)); os.IsNotExist(err) {
					members = append(members, f)
				}
			}
		}
		_ = parallelV2(members, a.Concurrency, func(f File) error {
			_, _ = a.blobFrom(f.Hash, f.Size, nil, nil, peers)
			return nil
		})
	}
	err := a.materializeFrom(need, stage, peers)
	if peers != nil {
		for node, count := range peers.copied {
			fmt.Fprintf(os.Stderr, "%s v2 从节点 %s 获取并校验 %d 个对象\n", ref.Project, node, count)
		}
	}
	return err
}
