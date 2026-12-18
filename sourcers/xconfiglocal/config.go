// Package xconfiglocal loads an encrypted local profile into xconfig.
package xconfiglocal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type AccessMode uint8

const (
	AccessSession AccessMode = iota
	AccessDirect
)

type Config struct {
	// Namespace is optional. A Git-derived namespace contains the host and
	// every parent segment of the repository, separated by slashes.
	Namespace string
	App       string
	Profile   string
	Access    AccessMode
	Timeout   time.Duration
}

var (
	ErrInvalidConfig    = errors.New("local: invalid configuration")
	ErrNotInitialized   = errors.New("local: storage not initialized")
	ErrExists           = errors.New("local: already exists")
	ErrSessionRequired  = errors.New("local: session required")
	ErrSessionClosed    = errors.New("local: session closed")
	ErrAccessDenied     = errors.New("local: access denied")
	ErrKeyUnavailable   = errors.New("local: encryption key unavailable")
	ErrCorruptedStorage = errors.New("local: corrupted storage")
	ErrSecretNotFound   = errors.New("local: secret not found")
	ErrInvalidValue     = errors.New("local: invalid secret value")
	ErrUnsupported      = errors.New("local: platform backend unavailable")
	ErrRetireKey        = errors.New("local: profile updated but old key cleanup failed")
)

var (
	identifier = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{0,62}$")
	keyName    = regexp.MustCompile("^[a-zA-Z_][a-zA-Z0-9_.-]{0,254}$")
)

// Namespaced identifiers are logical names. They never become path components.
var projectSegment = regexp.MustCompile(`^[\pL\pN._~+-][\pL\pN\pM._~+ -]*$`)

func validSegment(s string) bool {
	return len(s) <= 255 && strings.Trim(s, ".") != "" && !strings.HasSuffix(s, " ") && projectSegment.MatchString(s)
}

func validAuthority(s string) bool {
	host, port, hasPort := strings.Cut(s, ":")
	if strings.HasPrefix(s, "[") {
		host, tail, ok := strings.Cut(s[1:], "]")
		ip, err := netip.ParseAddr(host)
		if !ok || err != nil || !ip.Is6() || ip.Zone() != "" {
			return false
		}
		if tail == "" {
			return true
		}
		port, ok = strings.CutPrefix(tail, ":")
		if !ok {
			return false
		}
	} else if !validSegment(host) {
		return false
	} else if !hasPort {
		return true
	}
	n, err := strconv.ParseUint(port, 10, 16)
	return err == nil && n > 0
}

func validProject(namespace, app string) bool {
	if namespace == "" {
		return identifier.MatchString(app)
	}
	if len(namespace) > 8192 || !validSegment(app) {
		return false
	}
	host, rest, more := strings.Cut(namespace, "/")
	if !validAuthority(host) {
		return false
	}
	if more {
		for part := range strings.SplitSeq(rest, "/") {
			if !validSegment(part) {
				return false
			}
		}
	}
	return true
}

func normalize(in *Config) (Config, error) {
	if in == nil {
		return Config{}, ErrInvalidConfig
	}
	c := *in
	if c.Profile == "" {
		c.Profile = "local"
	}
	if c.Timeout == 0 {
		c.Timeout = 5 * time.Second
	}
	if !validProject(c.Namespace, c.App) || !identifier.MatchString(c.Profile) || c.Access > AccessDirect || c.Timeout < 0 {
		return Config{}, ErrInvalidConfig
	}
	return c, nil
}

type keyring interface {
	authorize(context.Context, string) error
	add(context.Context, string, []byte) error
	load(context.Context, string) ([]byte, error)
	remove(context.Context, string) error
}
type systemRing struct{ protected bool }

// Manager provides administrative operations, separate from the runtime Client.
type Manager struct {
	cfg       Config
	path      string
	ring      keyring
	protected bool
	operation string
}

func NewManager(cfg *Config) (*Manager, error) {
	c, err := normalize(cfg)
	if err != nil {
		return nil, err
	}
	base, err := os.UserConfigDir()
	if err != nil || !filepath.IsAbs(base) {
		return nil, ErrInvalidConfig
	}
	return &Manager{cfg: c, path: filepath.Join(base, "xconfig", c.storageID()), ring: systemRing{}}, nil
}

func (m *Manager) name() string  { return m.cfg.Profile + ".xcfg" }
func (m *Manager) scope() string { return m.cfg.project() + "/" + m.cfg.Profile }

func (c Config) project() string {
	if c.Namespace == "" {
		return c.App
	}
	return c.Namespace + "/" + c.App
}

// A single, bounded component handles deep repositories on case-insensitive
// filesystems. It is longer than any valid legacy app, so the two cannot alias.
func (c Config) storageID() string {
	if c.Namespace == "" {
		return c.App
	}
	sum := sha256.Sum256([]byte(c.project()))
	return "ns-" + hex.EncodeToString(sum[:])
}
