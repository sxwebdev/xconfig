package xconfiglocal

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"maps"
	"net"
	"os"
	"slices"
	"sync/atomic"
	"time"
)

// Client has no administrative operations. It never silently downgrades a session.
type Client struct {
	m      *Manager
	closed atomic.Bool
}

func New(cfg *Config) (*Client, error) {
	m, err := NewManager(cfg)
	if err != nil {
		return nil, err
	}
	return &Client{m: m}, nil
}
func (c *Client) Close() error { c.closed.Store(true); return nil }
func (c *Client) Get(ctx context.Context, key string) (string, error) {
	values, err := c.fetch(ctx, func([]string) ([]string, error) { return []string{key}, nil })
	if err != nil {
		return "", err
	}
	v, ok := values[key]
	if !ok {
		return "", ErrSecretNotFound
	}
	return v, nil
}

type (
	selectKeys func([]string) ([]string, error)
	catalog    struct {
		Scope  string
		Keys   []string
		Failed bool
	}
)

func selectValues(r records, keys []string) map[string]string {
	result := make(map[string]string)
	for _, k := range keys {
		if v, ok := r[k]; ok {
			result[k] = v.Value
		}
	}
	return result
}

func (c *Client) fetch(ctx context.Context, selectFn selectKeys) (map[string]string, error) {
	if c.closed.Load() {
		return nil, ErrSessionClosed
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c.m.cfg.Access == AccessDirect {
		u, err := c.m.unlock(ctx, true)
		if err != nil {
			return nil, err
		}
		defer u.clear()
		keys, err := selectFn(slices.Sorted(maps.Keys(u.entries)))
		if err != nil {
			return nil, err
		}
		return selectValues(u.entries, keys), nil
	}
	path := os.Getenv("XCONFIG_SESSION")
	if path == "" {
		return nil, ErrSessionRequired
	}
	ctx, cancel := context.WithTimeout(ctx, c.m.cfg.Timeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialUnix(ctx, "unix", nil, &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, sessionError(ctx)
	}
	defer func() { _ = conn.Close() }()
	if !isSupervisor(conn) {
		return nil, ErrAccessDenied
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	dec := jsontext.NewDecoder(io.LimitReader(conn, 2*maxFile))
	enc := jsontext.NewEncoder(conn)
	var meta catalog
	if json.UnmarshalDecode(dec, &meta) != nil {
		return nil, sessionError(ctx)
	}
	if meta.Failed {
		return nil, ErrCorruptedStorage
	}
	if meta.Scope != c.m.scope() {
		return nil, ErrAccessDenied
	}
	keys, err := selectFn(meta.Keys)
	if err != nil {
		return nil, err
	}
	var values map[string]string
	if json.MarshalEncode(enc, keys, json.FormatNilSliceAsNull(true)) != nil || json.UnmarshalDecode(dec, &values) != nil || values == nil {
		return nil, sessionError(ctx)
	}
	return values, nil
}

func sessionError(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return ErrSessionClosed
}

// Run keeps a single key in the supervisor for the lifetime of launch.
// launch must run the trusted child synchronously with the supplied socket path.
func (m *Manager) Run(ctx context.Context, launch func(socket string) error) (result error) {
	if launch == nil {
		return ErrInvalidConfig
	}
	u, err := m.unlock(ctx, false)
	if err != nil {
		return err
	}
	defer u.clear()
	u.entries = nil
	dir, err := os.MkdirTemp("/tmp", "xconfig-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(dir) }()
	path := dir + "/session"
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() {
		for {
			conn, err := l.AcceptUnix()
			if err != nil {
				done <- err
				return
			}
			m.serve(conn, u)
		}
	}()
	stop := context.AfterFunc(ctx, func() { _ = l.Close() })
	defer stop()
	defer func() {
		_ = l.Close()
		if e := <-done; !errors.Is(e, net.ErrClosed) {
			result = errors.Join(result, e)
		}
	}()
	return launch(path)
}

// Each request reads one authenticated generation. Names and values always
// refer to the same snapshot even if a writer commits during key selection.
func (m *Manager) serve(conn *net.UnixConn, u *unlocked) {
	defer func() { _ = conn.Close() }()
	if !allowedPeer(conn) {
		return
	}
	if conn.SetDeadline(time.Now().Add(m.cfg.Timeout)) != nil {
		return
	}
	enc := jsontext.NewEncoder(conn)
	b, err := m.read()
	if errors.Is(err, ErrCorruptedStorage) {
		_ = json.MarshalEncode(enc, catalog{Failed: true})
		return
	}
	if err != nil || m.id(b[:headerSize]) != u.id {
		return
	}
	if u.decode(b) != nil {
		_ = json.MarshalEncode(enc, catalog{Failed: true})
		return
	}
	defer func() { u.entries = nil }()
	if json.MarshalEncode(enc, catalog{Scope: m.scope(), Keys: slices.Sorted(maps.Keys(u.entries))}) != nil {
		return
	}
	var keys []string
	dec := jsontext.NewDecoder(io.LimitReader(conn, maxFile))
	if json.UnmarshalDecode(dec, &keys) != nil || !allowedPeer(conn) {
		return
	}
	_ = json.MarshalEncode(enc, selectValues(u.entries, keys), json.Deterministic(true))
}

// NewFromSession accepts the entire project identity selected by xconfig run
// or shell. Use New with a fixed Config when the service must pin its identity.
func NewFromSession() (*Client, error) {
	if os.Getenv("XCONFIG_SESSION") == "" {
		return nil, ErrSessionRequired
	}
	return New(&Config{Namespace: os.Getenv("XCONFIG_NAMESPACE"), App: os.Getenv("XCONFIG_APP"), Profile: os.Getenv("XCONFIG_PROFILE")})
}
