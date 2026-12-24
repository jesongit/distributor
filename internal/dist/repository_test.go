package dist

import (
	"crypto/ed25519"
	"encoding/base64"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestRepositoryRegistration(t *testing.T) {
	p, _, _, _, _ := fixture(t)
	opts := RepositoryOptions{Repo: "owner/test", Node: "edge", Data: t.TempDir(), HTTPS: true}
	reg := Node{Basic: Basic{ID: "edge", Enabled: true}, Type: "agent", Projects: []string{"demo"}, Endpoints: map[string]string{"dual": "https://download.example.com"}, Defaults: &Defaults{Bandwidth: 40, Storage: 500, Concurrency: 6, Request: 20, Interval: 100}}
	sign := func(n Node, rev int64) catalog {
		nodes := Nodes{rev, "all", []Node{n}}
		idx := Index{Revision: rev, NodesHash: Sum(JSON(nodes))}
		return catalog{best: idx, nodes: nodes, raw: Sign(p.Private, idx), signedNodes: Sign(p.Private, nodes)}
	}
	read := func(url string) ([]byte, error) {
		if url != "https://raw.githubusercontent.com/owner/test/dist/publisher.pub" {
			t.Fatal(url)
		}
		return []byte(p.Keys[0]), nil
	}
	c := sign(reg, 1)
	lookup := func(*Agent) (catalog, error) { return c, nil }
	for _, n := range []Node{{Basic: Basic{ID: "other", Enabled: true}, Type: "agent"}, {Basic: Basic{ID: "edge"}, Type: "agent"}, {Basic: Basic{ID: "edge", Enabled: true}, Type: "s3"}} {
		c = sign(n, 1)
		if _, e := openRepository(opts, read, lookup); e == nil {
			t.Fatal("accepted unavailable agent")
		}
		if _, e := os.Stat(filepath.Join(opts.Data, "repository.json")); !os.IsNotExist(e) {
			t.Fatal("premature pin")
		}
	}
	c = sign(reg, 1)
	a, e := openRepository(opts, read, lookup)
	must(t, e)
	if a.Listen6 != "[::]:8080" || a.Listen4 != "0.0.0.0:8080" {
		t.Fatal("missing dual-stack listeners")
	}
	if a.Total != 40000000 || a.MaxBytes != 100<<30 || a.Interval != 100 || a.Concurrency != 6 || !slices.Equal(a.Projects, reg.Projects) || <-a.Domains() != "download.example.com" {
		t.Fatal(a.Config)
	}
	reg.Defaults = &Defaults{Bandwidth: 600, Concurrency: 12}
	reg.Projects = []string{"other"}
	reg.Endpoints = map[string]string{"ipv4": "https://cdn4.example.com", "ipv6": "https://cdn6.example.com"}
	next := sign(reg, 2)
	must(t, a.applyCatalog(next))
	if <-a.Domains() != "cdn4.example.com, cdn6.example.com" || !slices.Equal(a.Projects, reg.Projects) || a.Total != 150000000 || cap(a.slots) != 8 {
		t.Fatal(a.Config)
	}
	if a.applyCatalog(c) == nil {
		t.Fatal("rollback")
	}
	// Offline restarts must work without a live key or index service.
	b, e := openRepository(opts, nil, nil)
	must(t, e)
	if b.Total != a.Total || !slices.Equal(b.Projects, a.Projects) {
		t.Fatal(b.Config)
	}
	for _, field := range []string{"repo", "node", "key"} {
		bad := opts
		switch field {
		case "repo":
			bad.Repo = "owner/another"
		case "node":
			bad.Node = "another"
		case "key":
			key, _, _ := ed25519.GenerateKey(nil)
			bad.PublicKey = base64.StdEncoding.EncodeToString(key)
		}
		if _, e = openRepository(bad, nil, nil); e == nil {
			t.Fatal(field)
		}
	}
	next.signedNodes[len(next.signedNodes)-5] ^= 1
	must(t, atomic(a.repository.file, JSON(binding{opts.Repo, opts.Node, p.Keys[0], next.raw, next.signedNodes})))
	if _, e = openRepository(opts, nil, nil); e == nil {
		t.Fatal("forged cache")
	}
}

func TestRepositoryInputAndLimits(t *testing.T) {
	for _, r := range []string{"x/..", "owner/a/b", "user/repo?foo", "https://example.com", "-owner/x", "owner/$(id)", "a/b\\c"} {
		if _, e := repoConfig(RepositoryOptions{Repo: r, Node: "node"}); e == nil {
			t.Fatal(r)
		}
	}
	for _, endpoint := range []string{"https://one.example.com/path", "https://foo.com,bar.com", "https://*.example.net", "https://evil.example.net\n{}", "https://127.0.0.1", "http://example.net", "https://user@foo.example.net", "https://example.net:8080"} {
		if _, e := httpsNames(map[string]string{"dual": endpoint}); e == nil {
			t.Fatal(endpoint)
		}
	}
	env := map[string]string{"DIST_BANDWIDTH": "200", "DIST_MAX_BANDWIDTH": "170", "DIST_REQUEST_LIMIT": "80", "DIST_CONCURRENCY": "2", "DIST_MIN_INTERVAL": "120", "DIST_MAX_STORAGE": "50"}
	var o RepositoryOptions
	get := func(k string) string { return env[k] }
	must(t, o.ReadLimits(get))
	if got := o.effective(Defaults{Bandwidth: 90, Request: 10, Interval: 60, Storage: 88}); got != (Defaults{170, 80, 50, 2, 120}) {
		t.Fatal(got)
	}
	env["DIST_CONCURRENCY"] = "0"
	if o.ReadLimits(get) == nil {
		t.Fatal("zero concurrency")
	}
}

func TestDirectEndpoints(t *testing.T) {
	p := Policy{Hosts: []string{"1.1.1.1", "2606:4700:4700::1111", "127.0.0.1", "169.254.169.254", "::1", "10.0.0.1", "192.0.2.1", "100.64.0.1", "2001:db8::1"}}
	for family, raw := range map[string]string{"ipv4": "http://1.1.1.1:8080", "ipv6": "http://[2606:4700:4700::1111]:8080"} {
		must(t, p.nodeEndpoint("agent", family, raw))
		if p.Allow(raw) == nil || p.nodeEndpoint("http", family, raw) == nil || p.nodeEndpoint("agent", "dual", raw) == nil {
			t.Fatal(raw)
		}
	}
	for _, address := range []string{"127.0.0.1", "169.254.169.254", "10.0.0.1", "192.0.2.1", "100.64.0.1", "[::1]", "[2001:db8::1]", "1.1.1.1:0", "user@1.1.1.1", "1.1.1.1:80000", "1.1.1.1/path", "8.8.8.8"} {
		for _, family := range []string{"ipv4", "ipv6"} {
			if p.nodeEndpoint("agent", family, "http://"+address) == nil {
				t.Fatal(address)
			}
		}
	}
}
