package app

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	sc "github.com/sxwebdev/xconfig/internal/securecli"
	local "github.com/sxwebdev/xconfig/sourcers/xconfiglocal"
)

func TestVerifiedInstall(t *testing.T) {
	old := sc.CLIKey
	defer func() { sc.CLIKey = old }()
	pub, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sc.CLIKey = hex.EncodeToString(pub)
	previousHelper := sc.HelperKey
	defer func() { sc.HelperKey = previousHelper }()
	sc.HelperKey = strings.Repeat("a", 64)
	fixture := []byte("synthetic signed binary")
	sum := sha256.Sum256(fixture)
	m := sc.Manifest{Component: sc.CLI, OS: "darwin", Arch: runtime.GOARCH, Protocol: 1, Version: "v0.8.0", KeyID: "xconfig-1", SHA256: hex.EncodeToString(sum[:]), CDHash: strings.Repeat("a", 40)}
	msg, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	proof, err := json.Marshal(sc.Proof{Manifest: m, Signature: ed25519.Sign(private, msg)})
	if err != nil {
		t.Fatal(err)
	}
	archive := func(binary []byte, bad bool) *bytes.Buffer {
		var buf bytes.Buffer
		gzipper := gzip.NewWriter(&buf)
		tw := tar.NewWriter(gzipper)
		for _, part := range []struct {
			name string
			data []byte
		}{{"xconfig", binary}, {"xconfig.json", proof}, {"../ignored", []byte("ignore")}} {
			h := tar.Header{Name: part.name, Mode: 0o644, Size: int64(len(part.data))}
			if bad && part.name == "xconfig" {
				h.Typeflag = tar.TypeSymlink
				h.Linkname = "other"
				h.Size = 0
			}
			if err := tw.WriteHeader(&h); err != nil {
				t.Fatal(err)
			}
			if h.Size > 0 {
				if _, err := tw.Write(part.data); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := errors.Join(tw.Close(), gzipper.Close()); err != nil {
			t.Fatal(err)
		}
		return &buf
	}
	outside := t.TempDir()
	linkRoot := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(linkRoot, "xconfig")); err != nil {
		t.Fatal(err)
	}
	redirected := component(filepath.Join(linkRoot, "xconfig", ".components", runtime.GOARCH, sc.CLI, m.Version), sc.CLI)
	if err := componentDir(redirected, sc.CLI, m.Version, false); !errors.Is(err, sc.ErrTrust) {
		t.Fatal("launcher followed a parent symlink", err)
	}
	if err := installArchive(archive(fixture, false), redirected, sc.CLI, m.Version); !errors.Is(err, sc.ErrTrust) {
		t.Fatal("followed directory link", err)
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatal("modified link target")
	}
	root := t.TempDir()
	dest := component(filepath.Join(root, "xconfig", ".components", runtime.GOARCH, sc.CLI, m.Version), sc.CLI)
	if err := installArchive(archive(fixture, false), dest, sc.CLI, m.Version); err != nil {
		t.Fatal(err)
	}
	if err := installArchive(archive([]byte("forgery"), false), dest, sc.CLI, m.Version); !errors.Is(err, sc.ErrTrust) {
		t.Fatal("forgery accepted", err)
	}
	if err := installArchive(archive(fixture, true), dest, sc.CLI, m.Version); !errors.Is(err, sc.ErrTrust) {
		t.Fatal("symlink accepted", err)
	}
	if _, err := dest.Check(sc.CLI, m.Version); err != nil {
		t.Fatal("lost original", err)
	}
	if err := os.WriteFile(dest.Path, []byte("changed"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := dest.Check(sc.CLI, m.Version); !errors.Is(err, sc.ErrTrust) {
		t.Fatal("accepted modification")
	}
	if err := installArchive(archive(fixture, false), dest, sc.CLI, m.Version); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(dest.ProofPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dest.Path, dest.ProofPath); err != nil {
		t.Fatal(err)
	}
	if _, err := dest.Check(sc.CLI, m.Version); !errors.Is(err, sc.ErrTrust) {
		t.Fatal("followed proof symlink")
	}
}

func TestMigrationRouting(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XCONFIG_SESSION", "")
	t.Setenv("XCONFIG_NAMESPACE", "")
	if err := os.Unsetenv("XCONFIG_NAMESPACE"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XCONFIG_APP", "fixture")
	t.Setenv("XCONFIG_PROFILE", "local")
	dir := filepath.Join(os.Getenv("HOME"), "Library", "Application Support", "xconfig", "fixture")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "local.xcfg")
	check := func(version, mode byte, want error, match string, args ...string) {
		t.Helper()
		b := make([]byte, 64)
		copy(b, "XCFG")
		b[4], b[5] = version, mode
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		err := Run(t.Context(), append([]string{"xconfig"}, args...), &out, &out, "v0.8.0")
		if !errors.Is(err, want) || !strings.Contains(out.String(), match) {
			t.Fatalf("%v: %v %s", args, err, out.String())
		}
	}
	check(1, 0, nil, `"Required":true`, "migrate", "--dry-run")
	check(1, 1, local.ErrDirectMigration, "", "migrate", "--dry-run")
	check(1, 0, local.ErrMigrationRequired, "", "status")
	check(2, 0, nil, `"Changed":false`, "migrate")
	check(2, 0, local.ErrHelperRequired, "", "status", "--legacy")
	check(2, 0, local.ErrHelperRequired, "", "init", "--direct")
	check(2, 0, sc.ErrInstall, "", "status")
	check(3, 0, local.ErrCorruptedStorage, "", "migrate")
}
