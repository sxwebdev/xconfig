// Command sign produces the detached proof after the last codesign operation.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"

	sc "github.com/sxwebdev/xconfig/internal/securecli"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) == 3 && os.Args[1] == "check" {
		pub, err := sc.Public(os.Args[2])
		seed, e := hex.DecodeString(os.Getenv("XCONFIG_SIGNING_SEED"))
		defer clear(seed)
		if e != nil || len(seed) != ed25519.SeedSize || err != nil || !ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey).Equal(pub) {
			return sc.ErrTrust
		}
		return nil
	}
	if len(os.Args) != 7 {
		return errors.New("usage: sign component version arch binary output snapshot|release")
	}
	component, version, arch, path, target, mode := os.Args[1], os.Args[2], os.Args[3], os.Args[4], os.Args[5], os.Args[6]
	if !sc.Stable(version) || (arch != "arm64" && arch != "amd64") || (component != sc.CLI && component != sc.Helper) {
		return sc.ErrTrust
	}
	var private ed25519.PrivateKey
	switch mode {
	case "snapshot":
		_, k, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return err
		}
		private = k
	case "release":
		pub, err := sc.Public(component)
		seed, e := hex.DecodeString(os.Getenv("XCONFIG_SIGNING_SEED"))
		defer clear(seed)
		if e != nil || len(seed) != ed25519.SeedSize || err != nil {
			return sc.ErrTrust
		}
		private = ed25519.NewKeyFromSeed(seed)
		if !private.Public().(ed25519.PublicKey).Equal(pub) {
			return sc.ErrTrust
		}
	default:
		return sc.ErrTrust
	}
	defer clear(private)
	if err := os.Unsetenv("XCONFIG_SIGNING_SEED"); err != nil {
		return err
	}
	if err := exec.Command("/usr/bin/codesign", "--force", "-s", "-", "-o", "runtime", "-i", "com.sxwebdev."+component, path).Run(); err != nil {
		return err
	}
	out, err := exec.Command("/usr/bin/codesign", "-dvvv", path).CombinedOutput()
	match := regexp.MustCompile("(?m)^CDHash=([0-9a-f]{40})$").FindSubmatch(out)
	if err != nil || match == nil {
		return sc.ErrTrust
	}
	digest, err := sc.Digest(path)
	if err != nil {
		return err
	}
	m := sc.Manifest{Component: component, Version: version, Arch: arch, OS: "darwin", Protocol: sc.Protocol, CDHash: string(match[1]), SHA256: digest, KeyID: component + "-1"}
	msg, err := json.Marshal(m)
	if err != nil {
		return err
	}
	proof := sc.Proof{Manifest: m, Signature: ed25519.Sign(private, msg)}
	if mode == "release" && proof.Verify(component, arch, version) != nil {
		return sc.ErrTrust
	}
	b, err := json.Marshal(proof)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	return os.WriteFile(target, b, 0o644)
}
