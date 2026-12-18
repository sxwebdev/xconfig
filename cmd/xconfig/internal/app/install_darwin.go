package app

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	sc "github.com/sxwebdev/xconfig/internal/securecli"
	"golang.org/x/sys/unix"
)

type components struct {
	cli, helper   sc.Component
	self, version string
	brew          bool
}

func (c components) helperVersion() string {
	if c.brew {
		return ""
	}
	return sc.HelperVersion
}

func locate(version string) (components, error) {
	path, err := sc.Self()
	if err != nil {
		return components{}, err
	}
	c := components{self: path, version: version}
	keg := filepath.Dir(filepath.Dir(path))
	cellar := filepath.Dir(filepath.Dir(keg))
	if filepath.Base(cellar) == "Cellar" && filepath.Base(filepath.Dir(keg)) == "xconfig" {
		c.brew = true
		c.cli = sc.Component{Path: path, ProofPath: filepath.Join(keg, "libexec", "xconfig.json")}
		libexec := filepath.Join(filepath.Dir(cellar), "opt", sc.Helper, "libexec")
		c.helper = component(libexec, sc.Helper)
		return c, nil
	}
	if !sc.Stable(version) {
		return components{}, sc.ErrInstall
	}
	base, err := os.UserConfigDir()
	if err != nil || !filepath.IsAbs(base) {
		return components{}, sc.ErrInstall
	}
	if physical, e := filepath.EvalSymlinks(base); e == nil {
		base = physical
	}
	dir := filepath.Join(base, "xconfig", ".components", runtime.GOARCH)
	c.cli = component(filepath.Join(dir, sc.CLI, version), sc.CLI)
	c.helper = component(filepath.Join(dir, sc.Helper, sc.HelperVersion), sc.Helper)
	if err = componentDir(c.cli, sc.CLI, version, false); err != nil {
		return components{}, err
	}
	if err = componentDir(c.helper, sc.Helper, sc.HelperVersion, false); err != nil {
		return components{}, err
	}
	return c, nil
}

func component(dir, name string) sc.Component {
	return sc.Component{Path: filepath.Join(dir, name), ProofPath: filepath.Join(dir, name+".json")}
}

// A parent symlink can redirect the launcher to a different directory
// or create an infinite re-exec loop. Apply the same checks on every use.
func componentDir(dst sc.Component, name, version string, create bool) error {
	dir := filepath.Dir(dst.Path)
	base := filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(dir))))
	if filepath.Base(base) != "xconfig" || dir != filepath.Join(base, ".components", runtime.GOARCH, name, version) {
		return sc.ErrTrust
	}
	p := filepath.Dir(base)
	if create {
		if err := os.MkdirAll(p, 0o700); err != nil {
			return sc.ErrTransfer
		}
	}
	for _, segment := range []string{"xconfig", ".components", runtime.GOARCH, name, version} {
		p = filepath.Join(p, segment)
		if create {
			if err := os.Mkdir(p, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
				return sc.ErrTransfer
			}
		}
		st, err := os.Lstat(p)
		if !create && errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil || !st.IsDir() || st.Mode().Perm()&0o077 != 0 {
			return sc.ErrTrust
		}
	}
	return nil
}

func (c components) install(ctx context.Context) error {
	if c.brew {
		return sc.ErrBrew
	}
	if err := download(ctx, c.helper, sc.Helper, sc.HelperVersion); err != nil {
		return err
	}
	return download(ctx, c.cli, sc.CLI, c.version)
}

func download(ctx context.Context, dst sc.Component, name, version string) error {
	if _, err := dst.Check(name, version); err == nil {
		return nil
	}
	if _, err := sc.Public(name); err != nil {
		return err
	}
	tag := version
	if name == sc.Helper {
		tag = "cmd/xconfig-keychain/" + version
	}
	url := "https://github.com/sxwebdev/xconfig/releases/download/" + tag + "/" + name + "_" + strings.TrimPrefix(version, "v") + "_darwin_" + runtime.GOARCH + ".tar.gz"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return sc.ErrTransfer
	}
	client := http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) > 4 {
			return sc.ErrTransfer
		}
		return nil
	}}
	res, err := client.Do(req)
	if err != nil {
		return sc.ErrTransfer
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return sc.ErrTransfer
	}
	return installArchive(res.Body, dst, name, version)
}

// Only copy the two known regular files. Never unpack paths or follow links
// from the release. A mismatched binary/proof pair always fails verification.
func installArchive(r io.Reader, dst sc.Component, name, version string) error {
	dir := filepath.Dir(dst.Path)
	if err := componentDir(dst, name, version, true); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return sc.ErrTransfer
	}
	for _, entry := range entries {
		if (entry.Name() != name && entry.Name() != name+".json") || !entry.Type().IsRegular() {
			return sc.ErrTransfer
		}
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dir), ".download-")
	if err != nil {
		return sc.ErrTransfer
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	z, err := gzip.NewReader(io.LimitReader(r, sc.MaxBinary))
	if err != nil {
		return sc.ErrTransfer
	}
	defer func() { _ = z.Close() }()
	archive := tar.NewReader(io.LimitReader(z, sc.MaxBinary+2<<20))
	staged := component(tmp, name)
	for {
		h, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return sc.ErrTransfer
		}
		var path string
		mode := os.FileMode(0o600)
		switch h.Name {
		case name:
			path = staged.Path
			mode = 0o700
		case name + ".json":
			path = staged.ProofPath
			if h.Size > sc.MaxProof {
				return sc.ErrTrust
			}
		default:
			continue
		}
		if h.Typeflag != tar.TypeReg || h.Size <= 0 || h.Size > sc.MaxBinary {
			return sc.ErrTrust
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return sc.ErrTransfer
		}
		n, err := io.Copy(f, archive)
		if errors.Join(err, f.Sync(), f.Close()) != nil || n != h.Size {
			return sc.ErrTransfer
		}
	}
	if _, err := staged.Check(name, version); err != nil {
		return sc.ErrTrust
	}
	// Commit the entire validated pair in one APFS operation.
	if unix.RenamexNp(tmp, dir, unix.RENAME_SWAP) != nil {
		return sc.ErrTransfer
	}
	_, err = dst.Check(name, version)
	return err
}
