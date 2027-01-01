package dist

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	atom "sync/atomic"
	"time"
)

const maxFile int64 = 16 << 30
const maxMeta = 32 << 20

type Policy struct {
	ctx         context.Context
	noRedirect  bool
	previous    []File
	cooldown    *atom.Int64
	GitHubProxy string
	Hosts       []string
	Local       bool
	Timeout     time.Duration
	API         string
}

var denied = errors.New("来源未授权")

func (p Policy) Allow(raw string) error {
	u, e := url.Parse(raw)
	if e != nil || u.User != nil || u.Hostname() == "" || u.Fragment != "" || u.RawQuery != "" || strings.ContainsAny(raw, "\\?#") || !slices.Contains(p.Hosts, u.Hostname()) {
		return denied
	}
	if p.Local && u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback() {
		return nil
	}
	if u.Scheme != "https" || u.Port() != "" && u.Port() != "443" || net.ParseIP(u.Hostname()) != nil || !strings.Contains(u.Hostname(), ".") || strings.HasSuffix(u.Hostname(), ".local") {
		return denied
	}
	return nil
}
func (p Policy) client() *http.Client {
	t := p.Timeout
	if t == 0 {
		t = time.Hour
	}
	tr := &http.Transport{DisableCompression: true, DisableKeepAlives: true, ResponseHeaderTimeout: 20 * time.Second, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		h, port, _ := net.SplitHostPort(addr)
		ips, e := net.DefaultResolver.LookupNetIP(ctx, "ip", h)
		if e != nil {
			return nil, e
		}
		var dial net.Dialer
		dial.Timeout = 10 * time.Second
		for _, ip := range ips {
			ip = ip.Unmap()
			if !(p.Local && ip.IsLoopback() && net.ParseIP(h) != nil) && (!ip.IsGlobalUnicast() || ip.IsPrivate() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip) || netip.MustParsePrefix("64:ff9b::/96").Contains(ip)) {
				continue
			}
			conn, e := dial.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if e == nil {
				return conn, nil
			}
		}
		return nil, denied
	}}
	return &http.Client{Transport: tr, Timeout: t, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if p.noRedirect || len(via) > 4 {
			return denied
		}
		u := *r.URL
		u.RawQuery = ""
		return p.Allow(u.String())
	}}
}
func validProxy(raw string) bool {
	if raw == "" {
		return true
	}
	u, e := url.Parse(raw)
	return e == nil && u.Scheme == "https" && raw == "https://"+u.Hostname() && net.ParseIP(u.Hostname()) == nil && domainRE.MatchString(u.Hostname()) && !strings.HasSuffix(u.Hostname(), ".local")
}

// Only public asset and Raw downloads may use a local operator's prefix.
// Initial key discovery and authenticated API requests never use it.
func (p Policy) routes(raw string) []string {
	if p.cooldown != nil && p.cooldown.Load() > time.Now().Unix() {
		return []string{raw}
	}
	if p.GitHubProxy != "" && validProxy(p.GitHubProxy) && p.Allow(raw) == nil && (strings.HasPrefix(raw, "https://raw.githubusercontent.com/") || strings.HasPrefix(raw, "https://github.com/") && strings.Contains(raw, "/releases/download/")) {
		return []string{p.GitHubProxy + "/" + raw, raw}
	}
	return []string{raw}
}

func (p Policy) get(u string, header http.Header) (*http.Response, error) {
	if p.GitHubProxy != "" && strings.HasPrefix(u, p.GitHubProxy+"/") {
		if len(p.routes(strings.TrimPrefix(u, p.GitHubProxy+"/"))) != 2 {
			return nil, denied
		}
		p.Hosts = append(slices.Clone(p.Hosts), strings.TrimPrefix(p.GitHubProxy, "https://"))
	}
	if p.Allow(u) != nil {
		return nil, denied
	}
	r, e := http.NewRequest("GET", u, nil)
	if e != nil {
		return nil, denied
	}
	if p.ctx != nil {
		r = r.WithContext(p.ctx)
	}
	for k, v := range header {
		r.Header[k] = v
	}
	resp, e := p.client().Do(r)
	if e != nil {
		return nil, errors.New("上游请求失败")
	}
	if resp.StatusCode == http.StatusTooManyRequests && p.cooldown != nil && p.GitHubProxy != "" && strings.HasPrefix(u, p.GitHubProxy+"/") {
		now := time.Now()
		until := now.Add(time.Minute)
		v := resp.Header.Get("Retry-After")
		if n, err := strconv.ParseUint(v, 10, 32); err == nil {
			until = now.Add(time.Duration(n) * time.Second)
		} else if stamp, err := http.ParseTime(v); err == nil && stamp.After(now) {
			until = stamp
		}
		p.cooldown.Store(until.Unix() + 1)
	}
	return resp, nil
}
func (p Policy) Read(u string) ([]byte, error) {
	var err error
	for _, route := range p.routes(u) {
		var b []byte
		b, err = p.readRoute(route)
		if err == nil {
			return b, nil
		}
	}
	return nil, err
}
func (p Policy) readRoute(u string) ([]byte, error) {
	if p.Timeout == 0 {
		p.Timeout = 45 * time.Second
	}
	r, e := p.get(u, nil)
	if e != nil {
		return nil, e
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return nil, errors.New("上游返回 " + http.StatusText(r.StatusCode))
	}
	b, e := io.ReadAll(io.LimitReader(r.Body, maxMeta+1))
	if len(b) > maxMeta {
		return nil, errors.New("元数据过大")
	}
	return b, e
}

// IP literals are allowed only for advertised Agent endpoints. Upstream
// downloads, redirects, signing roots and object storage keep their own policy.
func (p Policy) nodeEndpoint(kind, family, raw string) error {
	if p.Allow(raw) == nil {
		return nil
	}
	u, e := url.Parse(raw)
	if e != nil || kind != "agent" || u.Scheme != "http" && u.Scheme != "https" || u.User != nil ||
		u.Path != "" && u.Path != "/" || u.RawPath != "" || strings.ContainsAny(raw, "?#\\") || strings.HasSuffix(u.Host, ":") {
		return denied
	}
	ip, e := netip.ParseAddr(u.Hostname())
	if e != nil || ip.Zone() != "" || ip.Is4In6() || !ip.IsGlobalUnicast() || ip.IsPrivate() || !slices.Contains(p.Hosts, ip.String()) {
		return denied
	}
	if ip.Is4() && family != "ipv4" || ip.Is6() && family != "ipv6" {
		return denied
	}
	if ip.Is4() && strings.HasPrefix(u.Host, "[") || ip.Is6() && !strings.HasPrefix(u.Host, "[") {
		return denied
	}
	if ip.Is6() && !netip.MustParsePrefix("2000::/3").Contains(ip) {
		return denied
	}
	for _, s := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "2001:db8::/32", "2001::/32", "2002::/16", "3fff::/20"} {
		if netip.MustParsePrefix(s).Contains(ip) {
			return denied
		}
	}
	if u.Port() != "" {
		port, e := strconv.Atoi(u.Port())
		if e != nil || port < 1 || port > 65535 {
			return denied
		}
	}
	return nil
}
