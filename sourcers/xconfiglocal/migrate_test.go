//go:build darwin || linux

package xconfiglocal

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func protectedFixture(t *testing.T, mode AccessMode) (*Manager, *Manager, *memoryRing, *memoryRing) {
	t.Helper()
	v1, _, old := fixture(t, mode)
	next := &memoryRing{keys: map[string][]byte{}}
	v2 := *v1
	v2.protected = true
	v2.operation = "migrate"
	v2.ring = next
	return v1, &v2, old, next
}

func TestMigrate(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	legacy, m, old, next := protectedFixture(t, AccessSession)
	must(t, legacy.Set(ctx, "TOKEN", "synthetic-value"))
	entries, err := legacy.List(ctx)
	must(t, err)
	before := old.calls
	if version, mode, e := m.Inspect(); version != 1 || mode != AccessSession || e != nil || old.calls != before || next.calls != 0 {
		t.Fatal("preview was not passive")
	}
	if _, err = m.List(ctx); !errors.Is(err, ErrMigrationRequired) {
		t.Fatal(err)
	}
	changed, err := m.migrate(ctx, old)
	must(t, err)
	if !changed || len(old.keys) != 0 || len(next.keys) != 1 || next.calls != 1 {
		t.Fatal("wrong key lifecycle")
	}
	b, err := m.read()
	must(t, err)
	if !bytes.HasPrefix(b, []byte(protectedMagic)) || bytes.Contains(b, []byte("synthetic-value")) {
		t.Fatal("bad v2 envelope")
	}
	changed, err = m.migrate(ctx, old)
	must(t, err)
	if changed || next.calls != 1 {
		t.Fatal("repeat migrated profile")
	}
	current, err := m.List(ctx)
	must(t, err)
	if len(current) != 1 || current[0].Key != entries[0].Key || !current[0].Updated.Equal(entries[0].Updated) {
		t.Fatal("changed metadata")
	}
	if _, err = legacy.List(ctx); !errors.Is(err, ErrHelperRequired) {
		t.Fatal(err)
	}
	if _, err = m.unlock(ctx, true); !errors.Is(err, ErrAccessDenied) {
		t.Fatal(err)
	}
	must(t, m.Rotate(ctx))
	u, err := m.unlock(ctx, false)
	must(t, err)
	defer u.clear()
	if u.entries["TOKEN"].Value != "synthetic-value" || len(next.keys) != 1 {
		t.Fatal("lost value")
	}
	b, err = m.read()
	must(t, err)
	b[len(magic)] = byte(AccessDirect)
	must(t, os.WriteFile(filepath.Join(m.path, m.name()), b, 0o600))
	if _, err = m.List(ctx); !errors.Is(err, ErrCorruptedStorage) {
		t.Fatal("accepted v2 direct")
	}
}

type failureRing struct {
	*memoryRing
	failLoad, failRemove bool
}

func (r failureRing) load(ctx context.Context, id string) ([]byte, error) {
	if r.failLoad {
		return nil, ErrKeyUnavailable
	}
	return r.memoryRing.load(ctx, id)
}

func (r failureRing) remove(ctx context.Context, id string) error {
	if r.failRemove {
		return ErrAccessDenied
	}
	return r.memoryRing.remove(ctx, id)
}

func TestMigrationFailures(t *testing.T) {
	for _, name := range []string{"direct", "denied", "readback", "corrupted", "cleanup", "cancel"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			mode := AccessSession
			if name == "direct" {
				mode = AccessDirect
			}
			legacy, m, old, next := protectedFixture(t, mode)
			prior, err := legacy.read()
			must(t, err)
			if name == "corrupted" {
				prior[len(prior)-1] ^= 1
				must(t, os.WriteFile(filepath.Join(m.path, m.name()), prior, 0o600))
			}
			if name == "cancel" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			next.denied = name == "denied"
			m.ring = failureRing{memoryRing: next, failLoad: name == "readback"}
			changed, err := m.migrate(ctx, failureRing{memoryRing: old, failRemove: name == "cleanup"})
			if name == "cleanup" {
				if !changed || !errors.Is(err, ErrRetireKey) || len(next.keys) != 1 || len(old.keys) != 1 {
					t.Fatal("lost committed profile", err)
				}
				_, err = m.List(ctx)
				must(t, err)
				return
			}
			if changed || err == nil || len(old.keys) != 1 || len(next.keys) != 0 {
				t.Fatal("changed on failed migration", err)
			}
			if name == "direct" && (!errors.Is(err, ErrDirectMigration) || next.calls != 0) {
				t.Fatal("direct profile opened")
			}
			after, err := legacy.read()
			must(t, err)
			if !bytes.Equal(prior, after) {
				t.Fatal("overwrote legacy profile")
			}
		})
	}
}
