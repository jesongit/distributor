package dist

import (
	"archive/zip"
	"errors"
	"fmt"
	"github.com/ricochet2200/go-disk-usage/du"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

func valid(file, hash string, size int64) bool {
	info, e := os.Lstat(file)
	if e != nil || !info.Mode().IsRegular() || info.Size() != size {
		return false
	}
	f, e := os.Open(file)
	if e != nil {
		return false
	}
	defer f.Close()
	h, n, e := Hash(f)
	return e == nil && h == hash && size == n
}
func (p Policy) download(u, tmp, hash string, size int64) error {
	var err error
	for _, route := range p.routes(u) {
		err = p.downloadRoute(route, tmp, hash, size)
		if err == nil {
			return nil
		}
	}
	return err
}
func (p Policy) downloadRoute(u, tmp, hash string, size int64) error {
	tag, _ := os.ReadFile(tmp + ".etag")
	var start int64
	if st, e := os.Lstat(tmp); e == nil {
		if !st.Mode().IsRegular() {
			return denied
		}
		if st.Size() == size && valid(tmp, hash, size) {
			return nil
		}
		if len(tag) > 0 && !strings.HasPrefix(string(tag), "W/") && st.Size() <= size {
			start = st.Size()
		}
	}
	for attempt := 0; attempt < 2; attempt++ {
		hdr := http.Header{}
		if start > 0 {
			hdr.Set("Range", fmt.Sprintf("bytes=%d-", start))
			hdr.Set("If-Range", string(tag))
		}
		r, e := p.get(u, hdr)
		if e != nil {
			return e
		}
		mode := os.O_WRONLY | os.O_CREATE
		etag := r.Header.Get("ETag")
		if r.StatusCode == 206 && start > 0 && etag == string(tag) && r.Header.Get("Content-Range") == fmt.Sprintf("bytes %d-%d/%d", start, size-1, size) {
			mode |= os.O_APPEND
		} else if r.StatusCode == 200 {
			mode |= os.O_TRUNC
			start = 0
		} else {
			r.Body.Close()
			if start > 0 && (r.StatusCode == 416 || r.StatusCode == 206) {
				start = 0
				continue
			}
			return corrupt
		}
		f, e := os.OpenFile(tmp, mode, 0600)
		if e != nil {
			r.Body.Close()
			return e
		}
		if e = atomic(tmp+".etag", []byte(etag)); e == nil {
			_, e = io.Copy(f, io.LimitReader(r.Body, size-start+1))
		}
		r.Body.Close()
		if err := f.Close(); e == nil {
			e = err
		}
		if e != nil {
			return errors.New("传输中断")
		}
		if !valid(tmp, hash, size) {
			if st, e := os.Stat(tmp); e == nil && st.Size() >= size {
				os.Remove(tmp)
			}
			return corrupt
		}
		return nil
	}
	return corrupt
}
func (a *Agent) blob(h string, n int64, urls []string, member *zip.File) (string, error) {
	return a.blobFrom(h, n, urls, member, nil)
}

func (a *Agent) blobFrom(h string, n int64, urls []string, member *zip.File, peers *v2Peers) (string, error) {
	file := filepath.Join(a.Data, "cache", h)
	unlock, e := lock(file + ".lock")
	if e != nil {
		return "", e
	}
	defer unlock()
	if valid(file, h, n) {
		return file, nil
	}
	tmp := file + ".part"
	if member != nil {
		rc, e := member.Open()
		if e != nil {
			return "", e
		}
		defer rc.Close()
		f, e := os.CreateTemp(filepath.Dir(file), "extract-*")
		if e != nil {
			return "", e
		}
		tmp = f.Name()
		defer os.Remove(tmp)
		_, e = io.Copy(f, io.LimitReader(rc, n+1))
		f.Close()
		if e != nil || !valid(tmp, h, n) {
			return "", corrupt
		}
	} else {
		e = peers.fetch(a.policy(), tmp, h, n, urls)
		if e != nil {
			return "", e
		}
		os.Remove(tmp + ".etag")
	}
	if e = os.Chmod(tmp, 0644); e != nil {
		return "", e
	}
	return file, os.Rename(tmp, file)
}

type bundle struct {
	*zip.ReadCloser
	byName map[string]*zip.File
}

func (a *Agent) materialize(m Manifest, stage string) error {
	return a.materializeFrom(m, stage, nil)
}

func (a *Agent) materializeFrom(m Manifest, stage string, peers *v2Peers) error {
	// 每个归档只打开一次，按原成员名取文件。
	archives := map[string]bundle{}
	defer func() {
		for _, z := range archives {
			z.Close()
		}
	}()
	var plain []File
	link := func(f File, member *zip.File) error {
		blob, e := a.blobFrom(f.Hash, f.Size, f.Sources, member, peers)
		if e != nil {
			return e
		}
		dst := filepath.Join(stage, f.Path)
		if e = os.MkdirAll(filepath.Dir(dst), 0755); e != nil {
			return e
		}
		return os.Link(blob, dst)
	}
	for _, f := range m.Files {
		ar := f.Archive
		if ar == nil || valid(filepath.Join(a.Data, "cache", f.Hash), f.Hash, f.Size) {
			plain = append(plain, f)
			continue
		}
		z, ok := archives[ar.Hash]
		if !ok {
			file, e := a.blobFrom(ar.Hash, ar.Size, f.Sources, nil, peers)
			if e != nil {
				return e
			}
			rc, e := zip.OpenReader(file)
			if e != nil {
				return e
			}
			z = bundle{rc, map[string]*zip.File{}}
			archives[ar.Hash] = z
			if e = checkZip(&rc.Reader); e != nil {
				return e
			}
			for _, item := range rc.File {
				z.byName[item.Name] = item
			}
		}
		item := z.byName[ar.Member]
		if item == nil || item.UncompressedSize64 != uint64(f.Size) {
			return corrupt
		}
		if e := link(f, item); e != nil {
			return e
		}
	}
	// 同摘要文件串行链接，不同文件有界并发。
	groups := map[string][]File{}
	for _, f := range plain {
		groups[f.Hash] = append(groups[f.Hash], f)
	}
	sem := make(chan struct{}, max(1, a.Concurrency))
	var wg sync.WaitGroup
	errs := make(chan error, len(groups))
	for _, files := range groups {
		sem <- struct{}{}
		wg.Go(func() {
			defer func() { <-sem }()
			for _, f := range files {
				if e := link(f, nil); e != nil {
					errs <- e
					return
				}
			}
		})
	}
	wg.Wait()
	close(errs)
	return <-errs
}
func (a *Agent) space(m Manifest) error {
	need := map[string]int64{}
	for _, f := range m.Files {
		need[f.Hash] = f.Size
		if ar := f.Archive; ar != nil {
			need[ar.Hash] = ar.Size
		}
	}
	var used, total int64
	err := filepath.WalkDir(a.Data, func(name string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.Type()&os.ModeSymlink != 0 {
			return denied
		}
		if !d.IsDir() {
			st, e := d.Info()
			if e != nil {
				return e
			}
			if filepath.Dir(name) == filepath.Join(a.Data, "cache") {
				used += st.Size()
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for h, n := range need {
		if !valid(filepath.Join(a.Data, "cache", h), h, n) {
			total += n
		}
	}
	if a.MaxBytes > 0 && used+total > a.MaxBytes || du.NewDiskUsage(a.Data).Available() < uint64(total+1<<20) {
		return errors.New("磁盘预算不足")
	}
	return nil
}
