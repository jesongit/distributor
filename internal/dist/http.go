package dist

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"golang.org/x/time/rate"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func limiter(bps int) *rate.Limiter {
	if bps <= 0 {
		return nil
	}
	return rate.NewLimiter(rate.Limit(float64(bps)/8), 32768)
}

type paced struct {
	http.ResponseWriter
	ctx            context.Context
	total, request *rate.Limiter
}

func (w paced) Write(b []byte) (int, error) {
	done := 0
	for len(b) > 0 {
		n := min(len(b), 32768)
		for _, l := range []*rate.Limiter{w.total, w.request} {
			if l != nil {
				if e := l.WaitN(w.ctx, n); e != nil {
					return done, e
				}
			}
		}
		sent, e := w.ResponseWriter.Write(b[:n])
		done += sent
		if e != nil {
			return done, e
		}
		b = b[n:]
	}
	return done, nil
}
func (a *Agent) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	if a.CORS != "" {
		origins := strings.Split(a.CORS, ",")
		if len(origins) == 1 {
			h.Set("Access-Control-Allow-Origin", origins[0])
		} else {
			h.Add("Vary", "Origin")
			if origin := r.Header.Get("Origin"); origin != "" && slices.Contains(origins, origin) {
				h.Set("Access-Control-Allow-Origin", origin)
			}
		}
		h.Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
		h.Set("Access-Control-Allow-Headers", "Range, If-Range")
		h.Set("Access-Control-Expose-Headers", "ETag, Content-Range")
	}
	if r.Method == "OPTIONS" {
		w.WriteHeader(204)
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		w.WriteHeader(405)
		return
	}
	key := r.URL.Path
	if key == "/healthz" {
		w.WriteHeader(204)
		return
	}
	a.mu.RLock()
	slots, limit, perRequest := a.slots, a.limit, a.PerRequest
	a.mu.RUnlock()
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	default:
		w.WriteHeader(429)
		return
	}
	out := paced{w, r.Context(), limit, limiter(perRequest)}
	serve := func(b []byte) {
		h.Set("ETag", fmt.Sprintf("%q", Sum(b)))
		http.ServeContent(out, r, key, time.Time{}, bytes.NewReader(b))
	}
	if name, ok := strings.CutPrefix(key, "/api/v1/"); ok {
		a.mu.RLock()
		hash, found := a.mirror.paths[name]
		var f *os.File
		if found {
			f, _ = os.OpenInRoot(a.mirrorDir(a.mirror.slot), name)
		}
		a.mu.RUnlock()
		if f == nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		h.Set("ETag", fmt.Sprintf("%q", hash))
		h.Set("Content-Type", "application/json")
		http.ServeContent(out, r, key, time.Time{}, f)
		return
	}
	if key == "/status.json" {
		serve(JSON(a.Status()))
		return
	}
	if key == "/probe.bin" {
		serve(make([]byte, 65536))
		return
	}
	if strings.HasSuffix(key, "/latest.json") {
		for id, v := range a.Status().Projects {
			if key == "/projects/"+id+"/latest.json" {
				serve(JSON(v))
				return
			}
		}
	}
	a.mu.RLock()
	hash, ok := a.paths[key]
	a.mu.RUnlock()
	if !ok || !Safe(strings.TrimPrefix(key, "/")) {
		http.NotFound(w, r)
		return
	}
	name := a.public(strings.TrimPrefix(key, "/"))
	for p := name; p != a.Data; p = filepath.Dir(p) {
		st, e := os.Lstat(p)
		if e != nil || st.Mode()&os.ModeSymlink != 0 || filepath.Dir(p) == p {
			http.NotFound(w, r)
			return
		}
	}
	root, e := os.OpenRoot(a.public(""))
	if e != nil {
		http.NotFound(w, r)
		return
	}
	defer root.Close()
	f, e := root.Open(filepath.FromSlash(key[1:]))
	if e != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	if hash != "" {
		h.Set("ETag", fmt.Sprintf("%q", hash))
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	if strings.HasPrefix(key, "/v2/objects/") {
		h.Set("Content-Type", "application/octet-stream")
	}
	http.ServeContent(out, r, key, st.ModTime(), f)
}
func (a *Agent) Run(ctx context.Context) error {
	var servers []*http.Server
	errs := make(chan error, 2)
	for network, addr := range map[string]string{"tcp4": a.Listen4, "tcp6": a.Listen6} {
		if addr == "" {
			continue
		}
		l, e := net.Listen(network, addr)
		if e != nil {
			fmt.Fprintln(os.Stderr, network, "监听失败")
			continue
		}
		s := &http.Server{Handler: a, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second}
		servers = append(servers, s)
		go func() { errs <- s.Serve(l) }()
	}
	if len(servers) == 0 {
		return errors.New("无可用监听地址")
	}
	go func() {
		for {
			if e := a.Sync(); e != nil {
				fmt.Fprintln(os.Stderr, "同步未完成，保留现有快照", e)
			}
			d := max(10, a.Interval)
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Duration(d+rand.IntN(d/5+1)) * time.Second):
			}
		}
	}()
	select {
	case <-ctx.Done():
	case e := <-errs:
		return e
	}
	stop, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for _, s := range servers {
		s.Shutdown(stop)
	}
	return nil
}
func Cleanup(c Config, dry bool) ([]string, error) {
	var list []string
	files, e := os.ReadDir(filepath.Join(c.Data, "cache"))
	if os.IsNotExist(e) {
		return list, nil
	}
	if e != nil {
		return nil, e
	}
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".part") {
			continue
		}
		name := filepath.Join(c.Data, "cache", f.Name())
		st, e := f.Info()
		if e != nil || time.Since(st.ModTime()) < 24*time.Hour {
			continue
		}
		unlock, e := lock(strings.TrimSuffix(name, ".part") + ".lock")
		if e != nil {
			continue
		}
		list = append(list, f.Name())
		if !dry {
			e = os.Remove(name)
			os.Remove(name + ".etag")
		}
		unlock()
		if e != nil {
			return list, e
		}
	}
	return list, nil
}
