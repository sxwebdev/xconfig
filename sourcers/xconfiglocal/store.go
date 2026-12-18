package xconfiglocal

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"
	"unicode/utf8"
)

const (
	magic          = "XCFG\x01"
	protectedMagic = "XCFG\x02"
	headerSize     = len(magic) + 1 + 16
	// The v1 GCM envelope includes a 12-byte nonce and a 16-byte tag.
	minFile = headerSize + 12 + 16
	maxFile = 8 << 20
)

type record struct {
	Value   string
	Updated time.Time
}
type records map[string]record

// Entry is safe to list. It deliberately has no value field.
type Entry struct {
	Key     string
	Updated time.Time
}

type unlocked struct {
	id      string
	key     []byte
	header  []byte
	entries records
}

func (u *unlocked) clear() { clear(u.key); u.entries = nil }

func (m *Manager) envelope() ([]byte, error) {
	for _, dir := range []string{filepath.Dir(m.path), m.path} {
		st, err := os.Lstat(dir)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ErrNotInitialized
		}
		if err != nil || !st.IsDir() || st.Mode().Perm()&0o077 != 0 {
			return nil, ErrAccessDenied
		}
	}
	info, err := os.Lstat(filepath.Join(m.path, m.name()))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotInitialized
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() > maxFile {
		return nil, ErrCorruptedStorage
	}
	root, err := os.OpenRoot(m.path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	f, err := root.OpenFile(m.name(), os.O_RDONLY|noFollow, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil || len(b) > maxFile || len(b) < minFile || b[len(magic)] > 1 {
		return nil, ErrCorruptedStorage
	}
	switch string(b[:len(magic)]) {
	case magic:
	case protectedMagic:
		if b[len(magic)] != byte(AccessSession) {
			return nil, ErrCorruptedStorage
		}
	default:
		return nil, ErrCorruptedStorage
	}
	return b, nil
}

func (m *Manager) read() ([]byte, error) {
	b, err := m.envelope()
	if err != nil {
		return nil, err
	}
	if string(b[:len(magic)]) == protectedMagic && !m.protected {
		return nil, ErrHelperRequired
	}
	if string(b[:len(magic)]) == magic && m.protected {
		return nil, ErrMigrationRequired
	}
	return b, nil
}

// Inspect reads only public envelope metadata and never opens Keychain.
func (m *Manager) Inspect() (version int, mode AccessMode, err error) {
	b, err := m.envelope()
	if err != nil {
		return 0, 0, err
	}
	return int(b[len(magic)-1]), AccessMode(b[len(magic)]), nil
}

func (m *Manager) id(header []byte) string {
	return m.cfg.storageID() + "/" + m.cfg.Profile + "/" + hex.EncodeToString(header[len(magic):])
}

func aead(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, ErrKeyUnavailable
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func (u *unlocked) decode(b []byte) error {
	g, err := aead(u.key)
	if err != nil {
		return err
	}
	plain, err := g.Open(nil, nil, b[headerSize:], []byte(string(u.header[:len(magic)])+u.id))
	if err != nil {
		return ErrCorruptedStorage
	}
	defer clear(plain)
	var fields records
	if json.Unmarshal(plain, &fields) != nil || fields == nil {
		return ErrCorruptedStorage
	}
	u.entries = fields
	return nil
}

func (m *Manager) unlock(ctx context.Context, direct bool) (*unlocked, error) {
	b, err := m.read()
	if err != nil {
		return nil, err
	}
	mode := AccessMode(b[len(magic)])
	if direct && mode != AccessDirect {
		return nil, ErrAccessDenied
	}
	id := m.id(b[:headerSize])
	if mode == AccessSession {
		if err = m.ring.authorize(ctx, m.prompt()); err != nil {
			return nil, err
		}
	}
	key, err := m.ring.load(ctx, id)
	if err != nil {
		return nil, err
	}
	u := &unlocked{id, key, b[:headerSize:headerSize], nil}
	if err = u.decode(b); err != nil {
		u.clear()
		return nil, err
	}
	return u, nil
}

func (m *Manager) prompt() string {
	if m.operation != "" {
		return m.operation + " — " + m.scope()
	}
	return m.scope()
}

func (m *Manager) save(u *unlocked) error { return m.writeProfile(u, m.name()) }
func (m *Manager) writeProfile(u *unlocked, dest string) error {
	g, err := aead(u.key)
	if err != nil {
		return err
	}
	plain, err := json.Marshal(u.entries, json.Deterministic(true), jsontext.EscapeForHTML(true), jsontext.EscapeForJS(true))
	if err != nil {
		return ErrInvalidValue
	}
	defer clear(plain)
	if headerSize+len(plain)+g.Overhead() > maxFile {
		return ErrInvalidValue
	}
	b := g.Seal(slices.Clone(u.header), nil, plain, []byte(string(u.header[:len(magic)])+u.id))
	root, err := os.OpenRoot(m.path)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	name := ".tmp-" + rand.Text()
	f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = root.Remove(name) }()
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return root.Rename(name, dest)
}

// install writes a fresh generation before retiring the old key. An interrupted
// rotation can leave an unused key but never pairs the old file with a new key.
func (m *Manager) install(ctx context.Context, mode AccessMode, entries records) error {
	u := &unlocked{key: make([]byte, 32), entries: entries, header: make([]byte, headerSize)}
	defer u.clear()
	copy(u.header, magic)
	if m.protected {
		copy(u.header, protectedMagic)
	}
	u.header[len(magic)] = byte(mode)
	rand.Read(u.header[len(magic)+1:])
	rand.Read(u.key)
	u.id = m.id(u.header)
	if err := m.ring.add(ctx, u.id, u.key); err != nil {
		return err
	}
	if err := m.save(u); err != nil {
		return errors.Join(err, m.ring.remove(context.WithoutCancel(ctx), u.id))
	}
	return nil
}

func (m *Manager) Init(ctx context.Context) error {
	return m.initProfile(ctx, false)
}

// EnsureProfile lets a new checkout reuse a profile of the same access mode.
// Existing credentials must never be replaced when a Git binding is created.
func (m *Manager) EnsureProfile(ctx context.Context) error {
	return m.initProfile(ctx, true)
}

func (m *Manager) initProfile(ctx context.Context, reuse bool) error {
	return m.lock(ctx, func() error {
		b, err := m.read()
		if errors.Is(err, ErrNotInitialized) {
			if m.protected {
				if err := m.ring.authorize(ctx, m.prompt()); err != nil {
					return err
				}
			}
			return m.install(ctx, m.cfg.Access, records{})
		}
		if err != nil {
			return err
		}
		if !reuse || AccessMode(b[len(magic)]) != m.cfg.Access {
			return ErrExists
		}
		return nil
	})
}

func (m *Manager) update(ctx context.Context, fn func(records) error) error {
	return m.lock(ctx, func() error {
		u, err := m.unlock(ctx, false)
		if err != nil {
			return err
		}
		defer u.clear()
		if err = fn(u.entries); err != nil {
			return err
		}
		return m.save(u)
	})
}

func (m *Manager) Set(ctx context.Context, k, v string) error {
	return m.Import(ctx, map[string]string{k: v}, true)
}

func (m *Manager) Import(ctx context.Context, entries map[string]string, overwrite bool) error {
	if len(entries) == 0 {
		return ErrInvalidValue
	}
	return m.update(ctx, func(r records) error {
		now := time.Now().UTC()
		for k, v := range entries {
			if !keyName.MatchString(k) || !utf8.ValidString(v) {
				return ErrInvalidValue
			}
			if _, exists := r[k]; exists && !overwrite {
				return ErrExists
			}
			r[k] = record{v, now}
		}
		return nil
	})
}

func (m *Manager) Unset(ctx context.Context, k string) error {
	return m.update(ctx, func(r records) error {
		if _, ok := r[k]; !ok {
			return ErrSecretNotFound
		}
		delete(r, k)
		return nil
	})
}

func (m *Manager) List(ctx context.Context) ([]Entry, error) {
	u, err := m.unlock(ctx, false)
	if err != nil {
		return nil, err
	}
	defer u.clear()
	out := make([]Entry, 0, len(u.entries))
	for _, k := range slices.Sorted(maps.Keys(u.entries)) {
		out = append(out, Entry{k, u.entries[k].Updated})
	}
	return out, nil
}
func (m *Manager) Rotate(ctx context.Context) error  { return m.retire(ctx, false) }
func (m *Manager) Destroy(ctx context.Context) error { return m.retire(ctx, true) }
func (m *Manager) retire(ctx context.Context, destroy bool) error {
	return m.lock(ctx, func() error {
		u, err := m.unlock(ctx, false)
		if err != nil {
			return err
		}
		defer u.clear()
		if destroy {
			err = os.Remove(filepath.Join(m.path, m.name()))
		} else {
			err = m.install(ctx, AccessMode(u.header[len(magic)]), u.entries)
		}
		if err != nil {
			return err
		}
		if err = m.ring.remove(ctx, u.id); err != nil {
			return errors.Join(ErrRetireKey, err)
		}
		return nil
	})
}
