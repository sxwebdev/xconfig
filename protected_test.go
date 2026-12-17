package xconfig_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sxwebdev/xconfig"
	"github.com/sxwebdev/xconfig/internal/testutil"
	"github.com/sxwebdev/xconfig/plugins/loader"
	"github.com/sxwebdev/xconfig/plugins/secret"
)

func TestVaultOnlyFieldIsPrivateInHelpAndMarkdown(t *testing.T) {
	t.Parallel()
	cfg := struct {
		Token string `vault:"true" default:"default-canary" example:"example-canary"`
		Port  int    `default:"8080"`
	}{Token: "live-canary"}
	manager, err := xconfig.Load(&cfg, xconfig.WithSkipFlags(), xconfig.WithSkipEnv())
	if err != nil {
		t.Fatal(err)
	}
	usage, err := manager.Usage()
	if err != nil {
		t.Fatal(err)
	}
	md, err := xconfig.GenerateMarkdown(&cfg, xconfig.WithOfflineDocumentation())
	if err != nil {
		t.Fatal(err)
	}
	for name, out := range map[string]string{"usage": usage, "markdown": md} {
		if strings.Contains(out, "canary") || !strings.Contains(out, "8080") {
			t.Errorf("%s failed to distinguish public and private fields", name)
		}
	}
}

func TestProtected(t *testing.T) {
	type Config struct {
		Token  int `secret:"true" env:"TEST_PIN" default:"123"`
		Public int `default:"42"`
		Nodes  []struct {
			Pin int `secret:"true"`
		}
	}
	t.Setenv("TEST_PIN", "canary")
	t.Setenv("NODES_9_PIN", "canary")
	var cfg Config
	_, err := xconfig.Load(&cfg, xconfig.WithSkipFlags(), xconfig.WithProtectedSecrets())
	if err != nil || cfg.Token != 0 || cfg.Public != 42 || len(cfg.Nodes) != 0 {
		t.Fatal("untrusted data accepted", err)
	}
	file := filepath.Join(t.TempDir(), "public.json")
	if err = os.WriteFile(file, []byte(`{"Nodes":[{"Pin":12}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := loader.NewLoader(map[string]loader.Unmarshal{"json": testutil.UnmarshalJSON})
	if err != nil {
		t.Fatal(err)
	}
	if err = l.AddFile(file, false); err != nil {
		t.Fatal(err)
	}
	_, err = xconfig.Load(&cfg, xconfig.WithSkipFlags(), xconfig.WithProtectedSecrets(), xconfig.WithLoader(l))
	if !errors.Is(err, xconfig.ErrProtectedSecret) {
		t.Fatal(err)
	}
	if len(cfg.Nodes) != 0 && cfg.Nodes[0].Pin != 0 {
		t.Fatal("secret retained")
	}
	called := false
	docs, err := xconfig.GenerateMarkdown(&Config{}, xconfig.WithOfflineDocumentation(), xconfig.WithLoader(l), xconfig.WithPlugins(secret.New(func(string) (string, error) { called = true; return "", nil })))
	if err != nil || called || !strings.Contains(docs, "TEST_PIN") || strings.Contains(docs, "123") {
		t.Fatal("documentation not offline", err)
	}
}

func TestProtectedExpansionRejectsOverlappingSparseKeys(t *testing.T) {
	t.Setenv("SERVICES_4096_TOKEN", "fixture")
	var cfg struct {
		Public   map[string]string `env:"SERVICES"`
		Services []struct {
			Token string `secret:"true"`
		}
	}
	_, err := xconfig.Load(&cfg, xconfig.WithProtectedSecrets(), xconfig.WithSkipFlags())
	if err == nil || len(cfg.Services) != 0 {
		t.Fatal("overlapping map prefix bypassed slice expansion limit")
	}
}
