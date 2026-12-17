//go:build darwin && cgo

package xconfiglocal

import (
	"context"
	"crypto/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestInteractiveKeychain is deliberately opt-in. The same signed test binary
// creates and removes a unique item and prompts once for the session.
func TestInteractiveKeychain(t *testing.T) {
	if os.Getenv("XCONFIG_INTERACTIVE_TEST") != "1" {
		t.Skip("requires a local macOS user")
	}
	ctx := t.Context()
	m, err := NewManager(&Config{App: "xcprobe", Profile: strings.ToLower(rand.Text())})
	must(t, err)
	m.path = filepath.Join(t.TempDir(), "xconfig", "xcprobe")
	must(t, m.lock(ctx, func() error { return m.install(ctx, AccessSession, records{"TOKEN": {Value: "sample"}}) }))
	b, err := m.read()
	must(t, err)
	id := m.id(b[:headerSize])
	t.Cleanup(func() { must(t, m.ring.remove(context.WithoutCancel(ctx), id)) })
	must(t, m.Run(ctx, func(socket string) error {
		for i := range 2 {
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestInteractiveChild$")
			cmd.Env = append(os.Environ(), "XCONFIG_SESSION="+socket, "XCONFIG_TEST_PROFILE="+m.cfg.Profile)
			if err := cmd.Run(); err != nil {
				return err
			}
			t.Logf("verified launch %d", i+1)
		}
		return nil
	}))
}

func TestInteractiveChild(t *testing.T) {
	profile := os.Getenv("XCONFIG_TEST_PROFILE")
	if profile == "" {
		t.Skip("child only")
	}
	c, err := New(&Config{App: "xcprobe", Profile: profile})
	must(t, err)
	val, err := c.Get(t.Context(), "TOKEN")
	must(t, err)
	if val != "sample" {
		t.Fatal("unexpected value")
	}
}
