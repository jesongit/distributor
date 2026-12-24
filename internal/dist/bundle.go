package dist

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	du "github.com/ricochet2200/go-disk-usage/du"
)

// One unchanged signed manifest and exactly one copy of each required
// source object. ZIP members are reconstructed locally by materialize.
const maxBundle = (2 << 30) - 1
const bundleTag = "dist-bundles-v1"

type object struct {
	size    int64
	sources []string
}

func inputs(m Manifest) (map[string]object, error) {
	all := map[string]object{}
	for _, f := range m.Files {
		h, n := f.Hash, f.Size
		if f.Archive != nil {
			h, n = f.Archive.Hash, f.Archive.Size
		}
		if prev, ok := all[h]; ok {
			if n != prev.size {
				return nil, corrupt
			}
			for _, u := range f.Sources {
				if !slices.Contains(prev.sources, u) {
					prev.sources = append(prev.sources, u)
				}
			}
			all[h] = prev
		} else {
			all[h] = object{n, slices.Clone(f.Sources)}
		}
	}
	return all, nil
}

func (p Publisher) Bundle(id, dest string) error {
	idx, err := p.Verify()
	if err != nil {
		return err
	}
	for _, c := range idx.Projects {
		if c.ID != id || c.Latest == nil {
			continue
		}
		ref := *c.Latest
		raw, err := os.ReadFile(filepath.Join(p.Root, ref.Path))
		if err != nil {
			return err
		}
		var m Manifest
		if h, e := decode(raw, p.Keys, &m, false); e != nil || h != ref.Hash || m.Ref() != ref || m.Check(p.Policy) != nil {
			return corrupt
		}
		dir, err := os.MkdirTemp("", "bundle-cache-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		a := Agent{Config: Config{Data: dir, Hosts: p.Hosts, Local: p.Local}}
		return a.pack(m, raw, dest)
	}
	return errors.New("没有可打包的已发布项目")
}

func (a *Agent) pack(m Manifest, raw []byte, dest string) error {
	all, err := inputs(m)
	if err != nil {
		return err
	}
	total := int64(len(raw))
	hashes := make([]string, 0, len(all))
	for h, item := range all {
		total += item.size
		hashes = append(hashes, h)
	}
	if total > maxBundle || len(all) >= 50000 {
		return errors.New("超出单个整包限制")
	}
	slices.Sort(hashes)
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".pack-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	w := zip.NewWriter(tmp)
	add := func(name string, r io.Reader) error {
		out, err := w.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			return err
		}
		_, err = io.Copy(out, r)
		return err
	}
	if err = add("manifest.json", bytes.NewReader(raw)); err != nil {
		return err
	}
	for _, h := range hashes {
		item := all[h]
		path, err := a.blob(h, item.size, item.sources, nil)
		if err != nil {
			return fmt.Errorf("整包下载 %s: %w", h, err)
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		err = add("blobs/"+h, f)
		f.Close()
		if err != nil {
			return err
		}
	}
	if err = w.Close(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if st, err := os.Stat(tmp.Name()); err != nil || st.Size() > maxBundle {
		return errors.New("整包过大")
	}
	return os.Rename(tmp.Name(), dest)
}

func (a *Agent) unpack(ref Ref, path string) ([]byte, error) {
	z, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer z.Close()
	if len(z.File) == 0 || checkZip(&z.Reader) != nil {
		return nil, corrupt
	}
	first := z.File[0]
	if first.Name != "manifest.json" || first.UncompressedSize64 > maxMeta {
		return nil, corrupt
	}
	in, err := first.Open()
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(in, maxMeta+1))
	in.Close()
	if err != nil || len(raw) > maxMeta {
		return nil, corrupt
	}
	var m Manifest
	if h, e := decode(raw, a.Keys, &m, false); e != nil || h != ref.Hash || m.Ref() != ref || m.Check(a.policy()) != nil {
		return nil, corrupt
	}
	all, err := inputs(m)
	if err != nil || len(z.File) != len(all)+1 {
		return nil, corrupt
	}
	for _, f := range z.File[1:] {
		h, ok := strings.CutPrefix(f.Name, "blobs/")
		item, known := all[h]
		if !ok || !known || !f.Mode().IsRegular() || f.UncompressedSize64 != uint64(item.size) {
			return nil, corrupt
		}
	}
	if err = a.space(m); err != nil {
		return nil, err
	}
	for _, f := range z.File[1:] {
		h := strings.TrimPrefix(f.Name, "blobs/")
		if _, err = a.blob(h, all[h].size, nil, f); err != nil {
			return nil, err
		}
	}
	return raw, nil
}

func (a *Agent) fetchBundle(ref Ref, u string) ([]byte, error) {
	p := a.policy()
	p.Timeout = 8 * time.Minute
	resp, err := p.get(u, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("整包 HTTP %d", resp.StatusCode)
	}
	limit := int64(maxBundle)
	if a.MaxBytes > 0 {
		limit = min(limit, a.MaxBytes)
	}
	limit = min(limit, int64(du.NewDiskUsage(a.Data).Available())-(8<<20))
	if limit <= 0 || resp.ContentLength > limit {
		return nil, errors.New("整包空间不足")
	}
	f, err := os.CreateTemp(a.Data, ".bundle-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	n, err := io.Copy(f, io.LimitReader(resp.Body, limit+1))
	closeErr := f.Close()
	if err != nil || closeErr != nil || n > limit {
		return nil, errors.New("整包传输中断或超限")
	}
	return a.unpack(ref, f.Name())
}

func bundleName(r Ref) string { return r.Project + "-" + r.Hash + ".zip" }

// An operator may pre-position exactly the same Release asset when an
// upstream is unavailable. Never import anything outside the active ref.
func (a *Agent) importBundle(r Ref) (bool, error) {
	if !idRE.MatchString(r.Project) || len(r.Hash) != 64 || strings.Trim(r.Hash, "0123456789abcdef") != "" {
		return false, corrupt
	}
	dir := filepath.Join(a.Data, "inbox")
	st, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil || !st.IsDir() {
		return false, denied
	}
	path := filepath.Join(dir, bundleName(r))
	file, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil || !file.Mode().IsRegular() || file.Size() > maxBundle {
		return false, denied
	}
	raw, err := a.unpack(r, path)
	if err != nil {
		return false, err
	}
	if err = a.install(r, raw); err != nil {
		return false, err
	}
	fmt.Fprintf(os.Stderr, "%s %s 本地整包验证和同步完成\n", r.Project, r.Version)
	return true, nil
}

func (a *Agent) fromBundle(r Ref) error {
	u := "https://github.com/" + a.BundleRepo + "/releases/download/" + bundleTag + "/" + bundleName(r)
	var last error
	for _, route := range a.policy().routes(u) {
		raw, err := a.fetchBundle(r, route)
		if err == nil {
			if err = a.install(r, raw); err != nil {
				return err
			}
			src := "GitHub"
			if route != u {
				src = "GitHub 加速"
			}
			fmt.Fprintf(os.Stderr, "%s %s 整包同步完成 (%s)\n", r.Project, r.Version, src)
			return nil
		}
		last = err
		fmt.Fprintf(os.Stderr, "%s 整包获取失败: %v\n", r.Project, err)
	}
	return last
}

// First install needs only the bundle. Subsequent updates reuse local
// content first. No path bypasses the existing verified activation step.
func (a *Agent) syncProject(r Ref, origin string) error {
	if ok, err := a.importBundle(r); ok {
		return nil
	} else if err != nil {
		fmt.Fprintf(os.Stderr, "%s 本地整包不可用: %v，继续在线同步\n", r.Project, err)
	}
	cold := a.Status().Projects[r.Project].Revision == 0
	if cold && a.BundleRepo != "" {
		if err := a.fromBundle(r); err == nil {
			return nil
		}
	}
	var failures []error
	seen := map[string]bool{}
	for _, base := range append([]string{origin}, a.Roots...) {
		if base != origin {
			base = strings.TrimRight(base, "/") + "/api/v1/"
		}
		if seen[base] {
			continue
		}
		seen[base] = true
		raw, err := a.policy().Read(base + r.Path)
		if err != nil {
			failures = append(failures, fmt.Errorf("读取清单: %w", err))
			continue
		}
		if err = a.install(r, raw); err == nil {
			return nil
		}
		failures = append(failures, err)
		if a.BundleRepo != "" {
			break
		}
	}
	if !cold && a.BundleRepo != "" {
		if err := a.fromBundle(r); err == nil {
			return nil
		} else {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
