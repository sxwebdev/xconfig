//go:build darwin || linux

package xconfiglocal

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sxwebdev/xconfig"
)

type memoryRing struct {
	mu     sync.Mutex
	keys   map[string][]byte
	denied bool
	calls  int
}

func (r *memoryRing) authorize(context.Context, string) error {
	r.calls++
	if r.denied {
		return ErrAccessDenied
	}
	return nil
}

func (r *memoryRing) load(_ context.Context, id string) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	b, ok := r.keys[id]
	if !ok {
		return nil, ErrKeyUnavailable
	}
	return bytes.Clone(b), nil
}

func (r *memoryRing) add(_ context.Context, id string, b []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.keys[id]; ok {
		return ErrExists
	}
	r.keys[id] = bytes.Clone(b)
	return nil
}

func (r *memoryRing) remove(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.keys, id)
	return nil
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T, mode AccessMode) (*Manager, *Client, *memoryRing) {
	t.Helper()
	cfg := &Config{App: "demo", Access: mode}
	if mode == AccessSession {
		cfg.Namespace = "gitlab.test/payments/backend"
	}
	m, err := NewManager(cfg)
	must(t, err)
	m.path = filepath.Join(t.TempDir(), "xconfig", "demo")
	r := &memoryRing{keys: map[string][]byte{}}
	m.ring = r
	must(t, m.Init(t.Context()))
	return m, &Client{m: m}, r
}

func TestStore(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	m, c, r := fixture(t, AccessDirect)
	if err := m.Init(ctx); !errors.Is(err, ErrExists) {
		t.Fatal(err)
	}
	must(t, m.Set(ctx, "TOKEN", "fake-canary"))
	file := filepath.Join(m.path, m.name())
	old, err := os.ReadFile(file)
	must(t, err)
	if bytes.Contains(old, []byte("fake-canary")) || bytes.Contains(old, []byte("TOKEN")) {
		t.Fatal("plaintext in file")
	}
	if err := m.Import(ctx, map[string]string{"TOKEN": "new", "OTHER": "x"}, false); !errors.Is(err, ErrExists) {
		t.Fatal(err)
	}
	if _, err := c.Get(ctx, "OTHER"); !errors.Is(err, ErrSecretNotFound) {
		t.Fatal(err)
	}
	must(t, m.Rotate(ctx))
	current, err := os.ReadFile(file)
	must(t, err)
	if bytes.Equal(current, old) || len(r.keys) != 1 {
		t.Fatal("rotation did not replace key")
	}
	v, err := c.Get(ctx, "TOKEN")
	must(t, err)
	if v != "fake-canary" {
		t.Fatal("lost value")
	}
	current[len(current)-1] ^= 1
	must(t, os.WriteFile(file, current, 0o600))
	if _, err := c.Get(ctx, "TOKEN"); !errors.Is(err, ErrCorruptedStorage) {
		t.Fatal(err)
	}
	current[len(current)-1] ^= 1
	must(t, os.WriteFile(file, current, 0o600))
	must(t, m.Destroy(ctx))
	if _, err := c.Get(ctx, "TOKEN"); !errors.Is(err, ErrNotInitialized) || len(r.keys) != 0 {
		t.Fatal("destroy failed")
	}
}

func TestProfileWireFormat(t *testing.T) {
	t.Parallel()
	m, _, _ := fixture(t, AccessDirect)
	u, err := m.unlock(t.Context(), true)
	must(t, err)
	defer u.clear()
	u.entries = records{"Z": {Value: "x"}, "A": {Value: "<test>"}}
	must(t, m.save(u))
	b, err := m.read()
	must(t, err)
	g, err := aead(u.key)
	must(t, err)
	raw, err := g.Open(nil, nil, b[headerSize:], []byte(magic+u.id))
	must(t, err)
	const want = `{"A":{"Value":"\u003ctest\u003e","Updated":"0001-01-01T00:00:00Z"},"Z":{"Value":"x","Updated":"0001-01-01T00:00:00Z"}}`
	if string(raw) != want {
		t.Fatal("v1 profile JSON changed")
	}
	must(t, u.decode(b))
	if u.entries["A"].Value != "<test>" {
		t.Fatal("failed to read v1 profile")
	}
}

func TestStrictAndRefresh(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	m, c, _ := fixture(t, AccessDirect)
	type node struct {
		Token string `secret:"true"`
	}
	type config struct {
		Public   string `default:"ok"`
		Token    string `secret:"true" env:"APP_TOKEN"`
		Pin      int    `secret:"PIN"`
		Nodes    []node
		Services map[string]node
		Optional int `secret:"true"`
	}
	opts := []xconfig.Option{xconfig.WithSkipFlags(), xconfig.WithSkipEnv(), xconfig.WithPlugins(c.Plugin(ctx, WithOptionalKeys("OPTIONAL")))}
	var cfg config
	if _, err := xconfig.Load(&cfg, opts...); !errors.Is(err, ErrSecretNotFound) {
		t.Fatal(err)
	}
	must(t, m.Import(ctx, map[string]string{"PUBLIC": "leak", "APP_TOKEN": "alpha", "PIN": "42", "NODES_0_TOKEN": "beta", "SERVICES_API_TOKEN": "gamma", "OPTIONAL": "7"}, false))
	manager, err := xconfig.Load(&cfg, opts...)
	must(t, err)
	if cfg.Token != "alpha" || cfg.Pin != 42 || cfg.Public != "ok" || len(cfg.Nodes) != 1 || cfg.Nodes[0].Token != "beta" || cfg.Services["API"].Token != "gamma" || cfg.Optional != 7 {
		t.Fatal("mapping")
	}
	must(t, m.Set(ctx, "APP_TOKEN", "updated"))
	must(t, m.Set(ctx, "PIN", "invalid-canary"))
	result := manager.Refresh(ctx)
	if result.Published || !errors.Is(result.Err, ErrInvalidValue) || strings.Contains(result.Err.Error(), "invalid-canary") {
		t.Fatal("unsafe refresh")
	}
	old, err := xconfig.Snapshot[config](manager)
	must(t, err)
	if old.Token != "alpha" {
		t.Fatal("partial publish")
	}
	must(t, m.Set(ctx, "PIN", "41"))
	must(t, m.Unset(ctx, "OPTIONAL"))
	result = manager.Refresh(ctx)
	if !result.Published || len(result.Changes) != 3 {
		t.Fatal(result)
	}
	next, err := xconfig.Snapshot[config](manager)
	must(t, err)
	if next.Optional != 0 || next.Pin != 41 || next.Token != "updated" || cfg.Token != "alpha" {
		t.Fatal("snapshot")
	}
	if r := manager.Refresh(ctx); r.Published || r.Err != nil {
		t.Fatal(r)
	}
	must(t, m.Unset(ctx, "APP_TOKEN"))
	if r := manager.Refresh(ctx); r.Published || !errors.Is(r.Err, ErrSecretNotFound) {
		t.Fatal(r)
	}
}

func TestSessionChild(t *testing.T) {
	if os.Getenv("XCONFIG_TEST_CHILD") != "yes" {
		t.Skip("helper")
	}
	c, err := NewFromSession()
	must(t, err)
	val, err := c.Get(t.Context(), "TOKEN")
	must(t, err)
	if val != "sample" {
		t.Fatal("bad value")
	}
	var cfg struct {
		Token string `secret:"true"`
	}
	_, err = xconfig.Load(&cfg, xconfig.WithSkipFlags(), xconfig.WithPlugins(c.Plugin(t.Context())))
	must(t, err)
	if cfg.Token != val {
		t.Fatal("session plugin selected a different value")
	}
	c.m.cfg.Namespace = "gitlab.test/other/backend"
	if _, err = c.Get(t.Context(), "TOKEN"); !errors.Is(err, ErrAccessDenied) {
		t.Fatal(err)
	}
	c.m.cfg.Namespace = os.Getenv("XCONFIG_NAMESPACE")
	c.m.cfg.Profile = "other"
	if _, err = c.Get(t.Context(), "TOKEN"); !errors.Is(err, ErrAccessDenied) {
		t.Fatal(err)
	}
}

func TestSession(t *testing.T) {
	m, c, r := fixture(t, AccessSession)
	ctx := t.Context()
	must(t, m.Set(ctx, "TOKEN", "sample"))
	c.m.cfg.Access = AccessDirect
	if _, err := c.Get(ctx, "TOKEN"); !errors.Is(err, ErrAccessDenied) {
		t.Fatal(err)
	}
	c.m.cfg.Access = AccessSession
	r.denied = true
	if err := m.Run(ctx, func(string) error { t.Fatal("unexpected launch"); return nil }); !errors.Is(err, ErrAccessDenied) {
		t.Fatal(err)
	}
	r.denied = false
	r.calls = 0
	var path string
	err := m.Run(ctx, func(socket string) error {
		path = socket
		t.Setenv("XCONFIG_SESSION", socket)
		// Bypass the client's identity check and ensure the server itself
		// refuses a caller outside the supervised command tree.
		conn, err := net.Dial("unix", socket)
		if err != nil {
			return err
		}
		defer func() { _ = conn.Close() }()
		if err = conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
			return err
		}
		if n, err := conn.Read(make([]byte, 1)); n != 0 || !errors.Is(err, io.EOF) {
			return errors.New("server disclosed the catalog")
		}

		if _, err := c.Get(ctx, "TOKEN"); !errors.Is(err, ErrAccessDenied) {
			return errors.New("non-child accepted")
		}
		for range 2 {
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSessionChild$")
			cmd.Env = append(os.Environ(), "XCONFIG_TEST_CHILD=yes", "XCONFIG_APP=demo", "XCONFIG_PROFILE=local", "XCONFIG_NAMESPACE="+m.cfg.Namespace)
			if b, err := cmd.CombinedOutput(); err != nil {
				return fmt.Errorf("%w: %s", err, b)
			}
		}
		return nil
	})
	must(t, err)
	if r.calls != 1 {
		t.Fatalf("authorized %d times", r.calls)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("socket remains")
	}
}

func TestAllAndOffline(t *testing.T) {
	ctx := t.Context()
	m, c, r := fixture(t, AccessDirect)
	must(t, m.Set(ctx, "PORT", "9876"))
	type config struct {
		Port int `default:"1234"`
	}
	var cfg config
	opts := []xconfig.Option{xconfig.WithSkipEnv(), xconfig.WithSkipFlags(), xconfig.WithPlugins(c.Plugin(ctx, WithAllFields()))}
	xc, err := xconfig.Load(&cfg, opts...)
	must(t, err)
	if cfg.Port != 9876 {
		t.Fatal("missing all-fields override")
	}
	usage, err := xc.Usage()
	must(t, err)
	must(t, c.Close())
	r.denied = true
	md, err := xconfig.GenerateMarkdown(&cfg, opts...)
	must(t, err)
	if strings.Contains(usage+md, "9876") {
		t.Fatal("private value in docs")
	}
}

func TestContainerSecretSelection(t *testing.T) {
	t.Parallel()
	m, c, _ := fixture(t, AccessDirect)
	ctx := t.Context()
	must(t, m.Set(ctx, "SERVICES_API_TOKENS", "first,second"))
	var cfg struct {
		Services map[string]struct {
			Tokens []string `secret:"true"`
		}
	}
	_, err := xconfig.Load(&cfg, xconfig.WithSkipFlags(), xconfig.WithSkipEnv(), xconfig.WithPlugins(c.Plugin(ctx)))
	must(t, err)
	if got := cfg.Services["API"].Tokens; len(got) != 2 || got[1] != "second" {
		t.Fatal("secret slice did not create its containing map entry")
	}
}

func TestTruncatedProfile(t *testing.T) {
	t.Parallel()
	m, _, _ := fixture(t, AccessSession)
	must(t, os.Truncate(filepath.Join(m.path, m.name()), int64(headerSize)))
	if err := m.EnsureProfile(t.Context()); !errors.Is(err, ErrCorruptedStorage) {
		t.Fatal("bound a truncated profile", err)
	}
}

func TestConcurrentWrites(t *testing.T) {
	m, _, _ := fixture(t, AccessDirect)
	ctx := t.Context()
	var wg sync.WaitGroup
	for i := range 5 {
		wg.Go(func() {
			if err := m.Set(ctx, fmt.Sprintf("TOKEN_%d", i), "x"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	list, err := m.List(ctx)
	must(t, err)
	if len(list) != 5 {
		t.Fatal("lost update")
	}
}

func TestUnsafeInput(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	for _, cfg := range []*Config{nil, {}, {App: ".."}, {App: "demo", Profile: "../test"}, {App: "demo", Access: 99}} {
		if _, err := New(cfg); !errors.Is(err, ErrInvalidConfig) {
			t.Fatal("unsafe name or mode accepted")
		}
	}
	m, c, _ := fixture(t, AccessDirect)
	if err := m.Set(ctx, "TOKEN", "256"); err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Token uint8 `secret:"true"`
	}
	_, err := xconfig.Load(&cfg, xconfig.WithSkipFlags(), xconfig.WithPlugins(c.Plugin(ctx)))
	if !errors.Is(err, ErrInvalidValue) {
		t.Fatal("integer overflow accepted", err)
	}
	path := filepath.Join(m.path, m.name())
	must(t, os.Rename(path, path+".old"))
	must(t, os.Symlink(path+".old", path))
	if _, err := c.Get(ctx, "TOKEN"); !errors.Is(err, ErrCorruptedStorage) {
		t.Fatal("followed symlink", err)
	}
}

func TestProtectedInputsAndPrefix(t *testing.T) {
	m, c, _ := fixture(t, AccessDirect)
	ctx := t.Context()
	t.Setenv("ACME_NUMBER", "private-invalid-number")
	must(t, m.Set(ctx, "ACME_NUMBER", "42"))
	var cfg struct {
		Value int `env:"NUMBER" secret:"true" default:"bad"`
	}
	_, err := xconfig.Load(&cfg, xconfig.WithSkipFlags(), xconfig.WithEnvPrefix("acme"), xconfig.WithPlugins(c.Plugin(ctx)))
	must(t, err)
	if cfg.Value != 42 {
		t.Fatal("incorrect prefix")
	}
}

func TestReparse(t *testing.T) {
	m, c, _ := fixture(t, AccessDirect)
	ctx := t.Context()
	must(t, m.Set(ctx, "TOKEN", "first"))
	var cfg struct {
		Token string `secret:"true"`
	}
	manager, err := xconfig.Load(&cfg, xconfig.WithSkipFlags(), xconfig.WithSkipEnv(), xconfig.WithPlugins(c.Plugin(ctx)))
	must(t, err)
	must(t, m.Set(ctx, "TOKEN", "second"))
	must(t, manager.Parse())
	if cfg.Token != "second" {
		t.Fatal("old value retained")
	}
}

func TestNamespaceIsolation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	ctx := t.Context()
	ring := &memoryRing{keys: map[string][]byte{}}
	newManager := func(ns string) *Manager {
		t.Helper()
		m, err := NewManager(&Config{App: "api", Namespace: ns, Access: AccessDirect})
		must(t, err)
		if !strings.HasPrefix(m.path, home+string(os.PathSeparator)) {
			t.Fatal("outside test home")
		}
		m.ring = ring
		return m
	}
	deep := strings.Repeat("subgroup/", 150)
	a := newManager("gitlab.example.com/org/payments/" + deep + "backend")
	b := newManager("gitlab.example.com/org/wallets/" + deep + "backend")
	legacy := newManager("")
	if a.path == b.path || strings.EqualFold(a.path, newManager(strings.ToUpper(a.cfg.Namespace)).path) {
		t.Fatal("case or deep path collision")
	}
	if legacy.scope() != "api/local" || filepath.Base(legacy.path) != "api" || legacy.name() != "local.xcfg" {
		t.Fatal("legacy profile moved")
	}
	header := make([]byte, headerSize)
	if legacy.id(header) != "api/local/"+strings.Repeat("0", 34) || a.id(header) == b.id(header) {
		t.Fatal("keychain identity")
	}
	for _, m := range []*Manager{legacy, a, b} {
		must(t, m.Init(ctx))
		must(t, m.Set(ctx, "TOKEN", m.scope()))
	}
	clone := newManager(a.cfg.Namespace)
	must(t, clone.EnsureProfile(ctx))
	clone.cfg.Access = AccessSession
	if err := clone.EnsureProfile(ctx); !errors.Is(err, ErrExists) {
		t.Fatal("mode mismatch")
	}
	if len(ring.keys) != 3 {
		t.Fatal("incorrect key count")
	}
	must(t, a.Rotate(ctx))
	must(t, a.Destroy(ctx))
	for _, m := range []*Manager{legacy, b} {
		c := &Client{m: m}
		got, err := c.Get(ctx, "TOKEN")
		must(t, err)
		if got != m.scope() {
			t.Fatal("cross-project read")
		}
	}
	if _, err := (&Client{m: a}).Get(ctx, "TOKEN"); !errors.Is(err, ErrNotInitialized) {
		t.Fatal("fell back to legacy")
	}
}

func TestNamespaceValidation(t *testing.T) {
	for _, ns := range []string{"../org", "/absolute", "./team", "a//b", "a/../b", "org/", "a\\b", "user@host", "x:65536", "x:22:23", "a\n", "host/a%2fb"} {
		if _, err := New(&Config{App: "api", Namespace: ns}); !errors.Is(err, ErrInvalidConfig) {
			t.Errorf("accepted %q", ns)
		}
	}
	for _, ns := range []string{"", "one.dev:6611/org/a.b", "org/Team A", "[::1]:2200/group", "org/проект"} {
		if _, err := New(&Config{App: "api", Namespace: ns}); err != nil {
			t.Errorf("%q: %v", ns, err)
		}
	}
	if _, err := New(&Config{Namespace: "company", App: "org/api"}); !errors.Is(err, ErrInvalidConfig) {
		t.Fatal("ambiguous app")
	}
	t.Setenv("XCONFIG_SESSION", "")
	if _, err := NewFromSession(); !errors.Is(err, ErrSessionRequired) {
		t.Fatal(err)
	}
}
