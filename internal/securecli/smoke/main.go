//go:build darwin

// Command smoke builds an isolated pair with ephemeral release keys.
// It never reads actual profiles and only performs the identity handshake.
package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

func run(dir, seed string, args ...string) {
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(), "XCONFIG_SIGNING_SEED="+seed)
	if dir != "" {
		cmd.Env = append(cmd.Env, "HOME="+dir)
	}
	if err := cmd.Run(); err != nil {
		panic(err)
	}
}

func main() {
	if runtime.GOOS != "darwin" || len(os.Args) != 2 || !filepath.IsAbs(os.Args[1]) {
		panic("usage: smoke <new absolute path on macOS>")
	}
	root := os.Args[1]
	if err := os.Mkdir(root, 0o700); err != nil {
		panic(err)
	}
	cli, cliKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	helper, helperKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	const pkg = "github.com/sxwebdev/xconfig/internal/securecli."
	flags := fmt.Sprintf("-X %sCLIKey=%x -X %sHelperKey=%x", pkg, cli, pkg, helper)
	signer := filepath.Join(root, "signer")
	run("", "", "go", "build", "-ldflags", flags, "-o", signer, "./internal/securecli/sign")
	for _, release := range []struct {
		name, version string
		key           ed25519.PrivateKey
	}{
		{"xconfig-keychain", "v1.0.0", helperKey}, {"xconfig", "v0.8.0", cliKey}, {"xconfig", "v0.8.1", cliKey},
	} {
		name, v := release.name, release.version
		dir := filepath.Join(root, "Library", "Application Support", "xconfig", ".components", runtime.GOARCH, name, v)
		if err = os.MkdirAll(dir, 0o700); err != nil {
			panic(err)
		}
		bin := filepath.Join(dir, name)
		run("", "", "go", "build", "-trimpath", "-ldflags", flags+" -X main.version="+v, "-o", bin, "./cmd/"+name)
		run("", hex.EncodeToString(release.key.Seed()), signer, name, v, runtime.GOARCH, bin, bin+".json", "release")
		if name == "xconfig" {
			launch := filepath.Join(root, strings.TrimPrefix(v, "v"))
			run("", "", "go", "build", "-ldflags", flags+" -X main.version="+v, "-o", launch, "./cmd/xconfig")
			run(root, "", launch, "keychain", "verify")
			helperPath := filepath.Join(root, "Library", "Application Support", "xconfig", ".components", runtime.GOARCH, "xconfig-keychain", "v1.0.0", "xconfig-keychain")
			rejectReplay(helperPath, bin+".json")
		}
	}
}

// A public, valid CLI proof must not authenticate this unrelated process.
// Send only the handshake, never a request that could open a profile.
func rejectReplay(helper, proof string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		panic(err)
	}
	client := os.NewFile(uintptr(pair[0]), "untrusted-client")
	defer func() { _ = client.Close() }()
	peer := os.NewFile(uintptr(pair[1]), "helper")
	defer func() { _ = peer.Close() }()
	child := exec.CommandContext(ctx, helper)
	child.ExtraFiles = []*os.File{peer}
	raw, err := os.ReadFile(proof)
	if err != nil {
		panic(err)
	}
	if err = child.Start(); err != nil {
		panic(err)
	}
	_ = peer.Close()
	if err = binary.Write(client, binary.BigEndian, uint32(len(raw))); err == nil {
		_, err = client.Write(raw)
	}
	if err != nil {
		panic(err)
	}
	var response [1]byte
	n, readErr := client.Read(response[:])
	waitErr := child.Wait()
	if ctx.Err() != nil || n != 0 || !errors.Is(readErr, io.EOF) || waitErr == nil || child.ProcessState.ExitCode() != 1 {
		panic("unverified client was not rejected cleanly")
	}
	fmt.Println("Rejected CLI proof replay from another process")
}
