// Package securecli defines the authenticated wire protocol for the macOS CLI.
package securecli

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

const (
	CLI           = "xconfig"
	Helper        = "xconfig-keychain"
	Protocol      = 1
	HelperVersion = "v1.0.0"
	MaxBinary     = 96 << 20
	MaxProof      = 8192
)

// Independent Ed25519 public keys for the CLI and helper releases.
// Test builds inject disposable pins with -X. Never accept pins from the user.
var (
	CLIKey      = "124e41aed87141e7b3366cc5b977be418f27eb0e8b215ff0a2aec355f974fc02"
	HelperKey   = "bce20859a963062254af66f0959c5ba3c4a336803b4e71e7c0b0a9d235cf267c"
	ErrTrust    = errors.New("keychain: untrusted or incompatible release, run xconfig keychain verify")
	ErrInstall  = errors.New("keychain: verified components unavailable, run xconfig keychain install")
	ErrBrew     = errors.New("keychain: use brew reinstall sxwebdev/tap/xconfig-keychain sxwebdev/tap/xconfig")
	ErrTransfer = errors.New("keychain: component installation failed")
)

var stable = regexp.MustCompile(`^v(0|[1-9][0-9]{0,7})\.(0|[1-9][0-9]{0,7})\.(0|[1-9][0-9]{0,7})$`)

type Manifest struct {
	Component string
	Version   string
	OS        string
	Arch      string
	Protocol  int
	CDHash    string
	SHA256    string
	KeyID     string
}
type Proof struct {
	Manifest  Manifest
	Signature []byte
}

func Public(component string) (ed25519.PublicKey, error) {
	pin, partner := CLIKey, HelperKey
	switch component {
	case Helper:
		pin, partner = HelperKey, CLIKey
	case CLI:
	default:
		return nil, ErrTrust
	}
	b, err := hex.DecodeString(pin)
	other, e := hex.DecodeString(partner)
	if e != nil || len(other) != ed25519.PublicKeySize || err != nil || len(b) != ed25519.PublicKeySize || strings.EqualFold(CLIKey, HelperKey) {
		return nil, ErrTrust
	}
	return b, nil
}

var revoked = map[string]bool{}

// Inputs have already passed stable version validation.
func older(v, minVersion string) bool {
	a, b := strings.Split(v[1:], "."), strings.Split(minVersion[1:], ".")
	for i := range a {
		x, _ := strconv.Atoi(a[i])
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return x < y
		}
	}
	return false
}

func Stable(v string) bool { return stable.MatchString(v) }

func (p Proof) Verify(component, arch, expected string) error {
	m := p.Manifest
	key, err := Public(component)
	if err != nil || m.Component != component || m.KeyID != component+"-1" || m.Protocol != Protocol || m.OS != "darwin" || m.Arch != arch ||
		!Stable(m.Version) || expected != "" && m.Version != expected {
		return ErrTrust
	}
	// Replace a minimum or deny a CDHash when publishing a security update.
	if component == CLI && older(m.Version, "v0.8.0") {
		return ErrTrust
	}
	if component == Helper && (!strings.HasPrefix(m.Version, "v1.") || older(m.Version, HelperVersion)) {
		return ErrTrust
	}
	if revoked[m.CDHash] {
		return ErrTrust
	}
	h, e := hex.DecodeString(m.CDHash)
	digest, d := hex.DecodeString(m.SHA256)
	if e != nil || d != nil || len(h) != 20 || len(digest) != sha256.Size {
		return ErrTrust
	}
	msg, err := json.Marshal(m)
	if err != nil || !ed25519.Verify(key, msg, p.Signature) {
		return ErrTrust
	}
	return nil
}

func Digest(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()
	st, err := file.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > MaxBinary || st.Size() == 0 {
		return "", ErrTrust
	}
	h := sha256.New()
	if n, err := io.Copy(h, io.LimitReader(file, MaxBinary+1)); err != nil || n != st.Size() {
		return "", ErrTrust
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

type Component struct {
	Path      string
	ProofPath string
}

func (c Component) Check(name, version string) (Proof, error) {
	var p Proof
	for _, path := range []string{c.Path, c.ProofPath} {
		st, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return p, ErrInstall
		}
		if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0o022 != 0 || path == c.Path && st.Mode().Perm()&0o100 == 0 || path == c.ProofPath && st.Size() > MaxProof {
			return p, ErrTrust
		}
	}
	f, err := os.Open(c.ProofPath)
	if err != nil {
		return Proof{}, ErrTrust
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, MaxProof+1))
	if err != nil || len(b) > MaxProof || json.Unmarshal(b, &p, json.RejectUnknownMembers(true)) != nil || p.Verify(name, runtime.GOARCH, version) != nil {
		return Proof{}, ErrTrust
	}
	if digest, err := Digest(c.Path); err != nil || digest != p.Manifest.SHA256 {
		return Proof{}, ErrTrust
	}
	return p, nil
}

func Self() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", ErrTrust
	}
	path, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", ErrTrust
	}
	return path, nil
}
