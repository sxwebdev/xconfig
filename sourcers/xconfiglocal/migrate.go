package xconfiglocal

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"runtime"

	sc "github.com/sxwebdev/xconfig/internal/securecli"
)

var (
	ErrHelperRequired    = errors.New("local: protected profile requires the verified xconfig helper")
	ErrMigrationRequired = errors.New("local: legacy profile, run xconfig migrate")
	ErrDirectMigration   = errors.New("local: direct profiles cannot be migrated")
	errItemMissing       = fmt.Errorf("%w: item not found", ErrKeyUnavailable)
)

// NewProtectedManager is for the authenticated macOS supervisor. Keychain
// independently authorizes the executable. It never accepts a direct profile.
func NewProtectedManager(grant sc.Admission, cfg *Config, operation string) (*Manager, error) {
	if !grant.Verified() {
		return nil, ErrAccessDenied
	}
	if runtime.GOOS != "darwin" {
		return nil, ErrUnsupported
	}
	m, err := NewManager(cfg)
	if err != nil {
		return nil, err
	}
	if m.cfg.Access != AccessSession || operation == "" {
		return nil, ErrInvalidConfig
	}
	m.operation = operation
	m.protected = true
	m.ring = systemRing{protected: true}
	return m, nil
}

func syncDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

func readBounded(root *os.Root, name string, limit int64) ([]byte, error) {
	f, err := root.OpenFile(name, os.O_RDONLY|noFollow, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0o077 != 0 {
		return nil, ErrAccessDenied
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, ErrCorruptedStorage
	}
	return b, nil
}

// Migrate upgrades one session profile, retaining the current generation
// until its replacement has been read back and authenticated.
func (m *Manager) Migrate(ctx context.Context) (bool, error) {
	return m.migrate(ctx, systemRing{})
}

func (m *Manager) migrate(ctx context.Context, legacy keyring) (bool, error) {
	if !m.protected {
		return false, ErrHelperRequired
	}
	changed := false
	err := m.lock(ctx, func() error {
		b, err := m.envelope()
		if err != nil {
			return err
		}
		if AccessMode(b[len(magic)]) != AccessSession {
			return ErrDirectMigration
		}
		root, err := os.OpenRoot(m.path)
		if err != nil {
			return err
		}
		defer func() { _ = root.Close() }()
		current := b[:headerSize]
		active := string(current[:len(magic)]) == protectedMagic
		if active {
			return nil
		}
		if err = m.ring.authorize(ctx, m.prompt()); err != nil {
			return err
		}
		oldKey, err := legacy.load(ctx, m.id(current))
		defer clear(oldKey)
		if err != nil {
			return err
		}
		old := unlocked{id: m.id(current), key: oldKey, header: current}
		if err = old.decode(b); err != nil {
			return err
		}
		next := make([]byte, headerSize)
		copy(next, protectedMagic)
		rand.Read(next[len(magic)+1:])
		u := unlocked{id: m.id(next), key: make([]byte, 32), header: next, entries: old.entries}
		defer u.clear()
		rand.Read(u.key)
		if err = m.ring.add(ctx, u.id, u.key); err != nil {
			return err
		}
		defer func() {
			if !changed {
				_ = m.ring.remove(context.WithoutCancel(ctx), u.id)
			}
		}()
		stage := ".upgrade-" + rand.Text()
		defer func() { _ = root.Remove(stage) }()
		if err = m.writeProfile(&u, stage); err != nil {
			return err
		}
		key, err := m.ring.load(ctx, u.id)
		defer clear(key)
		if err != nil {
			return err
		}
		staged, err := readBounded(root, stage, maxFile)
		if err != nil {
			return err
		}
		verify := unlocked{id: u.id, header: next, key: key}
		if !bytes.HasPrefix(staged, next) || verify.decode(staged) != nil || !maps.EqualFunc(verify.entries, old.entries, func(a, b record) bool { return a.Value == b.Value && a.Updated.Equal(b.Updated) }) {
			return ErrCorruptedStorage
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		if err = root.Rename(stage, m.name()); err != nil {
			return err
		}
		changed = true
		return m.finish(ctx, legacy, current, next, key)
	})
	return changed, err
}

func (m *Manager) finish(ctx context.Context, legacy keyring, old, next, key []byte) error {
	if err := syncDirectory(m.path); err != nil {
		return err
	}
	b, err := m.read()
	if err != nil {
		return err
	}
	u := unlocked{id: m.id(next), key: key, header: next}
	if !bytes.HasPrefix(b, next) || u.decode(b) != nil {
		return ErrCorruptedStorage
	}
	if err = legacy.remove(ctx, m.id(old)); err != nil && !errors.Is(err, errItemMissing) {
		return errors.Join(ErrRetireKey, err)
	}
	return nil
}
