# xconfig API Reference

## Table of Contents

- [Local profiles and CLI](local.md)
- [Core functions](#core-functions)
- [Options](#options)
- [Config interface](#config-interface)
- [flat package](#flat-package)
- [Plugin interfaces](#plugin-interfaces)
- [Built-in plugins](#built-in-plugins)
- [Decoders](#decoders)
- [Supported types](#supported-types)

## Core functions

### `xconfig.Load(conf any, opts ...Option) (Config, error)`

Creates a config manager with standard plugins (defaults, custom defaults, files, env, flags),
parses all sources, and returns the `Config` handle. This is the primary entry point.

```go
cfg := &MyConfig{}
c, err := xconfig.Load(cfg)
c, err := xconfig.Load(cfg, xconfig.WithEnvPrefix("MYAPP"))
c, err := xconfig.Load(cfg, xconfig.WithLoader(l), xconfig.WithPlugins(secret.New(sourcer)))
```

### `xconfig.Custom(conf any, ps ...plugins.Plugin) (Config, error)`

Creates a config manager with only the explicitly provided plugins. Does NOT call `Parse()` —
you must call `c.Parse()` yourself.

```go
c, err := xconfig.Custom(cfg, defaults.New(), env.New(""))
if err != nil { ... }
err = c.Parse()
```

### `xconfig.GenerateMarkdown(cfg any, opts ...Option) (string, error)`

Generates a field table. Built-in local, Vault and legacy secret providers are
skipped. Other configured sources can still run. Use a fresh struct and
`xconfig.WithOfflineDocumentation()` for an offline table. Pass the all-fields
plugin option for an entirely private profile so untagged fields are hidden too.

### `xconfig.GetUnknownFields(c Config) map[string][]string`

Returns unknown fields found in config files (map of filepath to field paths).
Only populated when a loader is configured.

## Options

| Option                        | Effect                                      |
| ----------------------------- | ------------------------------------------- |
| `WithSkipDefaults()`          | Skip `default` tag processing               |
| `WithSkipCustomDefaults()`    | Skip `SetDefaults()` call                   |
| `WithSkipFiles()`             | Skip file loading                           |
| `WithSkipEnv()`               | Skip environment variable loading           |
| `WithSkipFlags()`             | Skip CLI flag registration and parsing      |
| `WithEnvPrefix(prefix)`       | Prefix all env var lookups (e.g., `MYAPP_`) |
| `WithLoader(loader)`          | Use a custom file loader                    |
| `WithPlugins(plugins...)`     | Append custom plugins after standard ones   |
| `WithDisallowUnknownFields()` | Fail if config files contain unknown fields |
| `WithWatchFiles()`            | Reload the config on refresh when the loader's files change |
| `WithFileWatcher(w)`          | `WithWatchFiles` plus `w` waking the refresh loop between ticks |
| `WithProtectedSecrets()` | Skip ordinary env, flag and default inputs for secret leaves and reject nonzero file or SetDefaults assignments |
| `WithOfflineDocumentation()` | Skip files, env, flags, SetDefaults and user plugins during Markdown generation |

`Load` enables protection automatically with the local plugin. `Custom` only
binds the supplied plugins. It does not construct the protected standard chain.

## Config interface

```go
type Config interface {
    Parse() error
    Usage() (string, error)
    Snapshot(dst any) error
    UnknownFields() map[string][]string
    Refresh(ctx context.Context) RefreshResult
    StartRefresh(ctx context.Context, interval time.Duration) (<-chan RefreshResult, error)
    StopRefresh()
}

type RefreshResult struct {
    Changes    []plugins.FieldChange
    Warnings   []error
    Err        error
    Published  bool
    Dropped    uint64
}
```

`StartRefresh` starts a background goroutine that periodically calls `Refresh(ctx)` on all
plugins implementing `plugins.Refreshable`. Its result channel reports refresh errors and
changed field paths without blocking refresh when the channel is slow or ignored. Call
`StopRefresh()` for graceful shutdown. It returns `ErrInvalidRefreshInterval` for a
non-positive interval and `ErrNoRefreshablePlugins` when no plugin supports refresh,
leaving any running loop unchanged. Runtime readers must use
`Config.Snapshot(dst)` or `xconfig.Snapshot[T](config)`; refresh never mutates the original target.
Snapshot deep-clones config data across package boundaries, map keys included. A field tagged
`xconfig_shared:"true"` keeps its identity and must be safe for concurrent use; interned
and sentinel pointers inside a struct without exported fields (`time.Time`, `netip.Addr`)
keep their identity automatically, as do `*time.Location` and `*regexp.Regexp`.
Async coalescing retains at most 16 warnings and a bounded first/latest error pair.

With `WithWatchFiles()`, every `Refresh` reads the loader's files and, when their contents
differ from the ones behind the current snapshot, reloads: the whole `Load` chain runs again
on a clone of the value passed to `Load` as it was before parsing, refreshable plugins are
refreshed in their place in the chain, other `WithPlugins` plugins are walked/visited again,
and `Changes` lists the flat fields that differ. A failed reload keeps the snapshot, is
reported in `Err`, and is retried; refreshable plugins still refresh in that cycle. Watched
files alone satisfy `StartRefresh`.

Plugins passed with `WithPlugins` read `Loader.PresentFields` / `GetUnknownFields` in their
`Parse` as without watching: each parse, including every reload, starts from empty sets and
records the files being parsed. Any failure after a reload starts parsing (a file, a
plugin, validation, publishing) restores the sets of the accepted files.
`Config.UnknownFields()` reports the accepted files even while a reload parses; only
direct `Loader` reads from another goroutine see the parse in progress.

```go
type FileWatcher interface {
    // Calls notify when any path may have changed; returns once ctx is done.
    Watch(ctx context.Context, paths []string, notify func()) error
}
```

`watchers/xconfigfsnotify` (separate module) implements it: `xconfigfsnotify.New(WithDelay(d))`
watches the files' directories (and symlink targets' directories), ignores writes to other
files there, and notifies once per burst, `d` (100ms) after its first event.

## flat package

### `flat.View(s any) (Fields, error)`

Flattens a struct pointer into a slice of `Field` interfaces. Supports nested structs,
anonymous structs, slices of struct (or `*struct`), and maps keyed by string with any
value type — `map[string]<struct>`, `map[string]*<struct>`, and primitive
`map[string]<scalar>`. Map entries get a `mapSync` callback so `field.Set` writes back
through Go's map-copy semantics. Slice elements are addressed by numeric index in the
flat path (e.g. `Items.0.Host`).

### `flat.Field` interface

```go
type Field interface {
    Name() string                    // Dot-separated path: "Database.Host"
    EnvName() string                 // Auto-generated: "DATABASE_HOST"
    Tag(key string) (string, bool)   // Read struct tag
    ParentTag() reflect.StructTag    // Parent struct's tags
    Meta() map[string]string         // Mutable plugin metadata
    String() string                  // Default tag value
    Set(value string) error          // Type-coercing setter
    SetChanged(value string) (bool, error) // Set and report semantic change
    IsZero() bool                    // Check if zero-valued
    FieldValue() reflect.Value       // Underlying reflect.Value
    FieldType() reflect.StructField  // Underlying reflect.StructField
}
```

## Plugin interfaces

```go
// Base interface — all plugins must implement Parse()
type Plugin interface {
    Parse() error
}

// Walker receives the raw struct — used by file loaders
type Walker interface {
    Plugin
    Walk(config any) error
}

// Visitor receives flattened fields — used by env, flags, secrets
type Visitor interface {
    Plugin
    Visit(fields flat.Fields) error
}

// SecretProvider lets Load select protected sources and propagate its prefix.
type SecretProvider interface {
    Plugin
    ProtectAllFields() bool
    SetEnvPrefix(string)
}

// Refreshable — plugin supports background config refresh
type Refreshable interface {
    Plugin
    Refresh(ctx context.Context, target any) (RefreshOutcome, error)
}

type RefreshOutcome struct {
    Changes  []FieldChange
    Warnings []error
}

// FieldChange describes a config field change detected during refresh
type FieldChange struct {
    FieldName string // Full path: "Database.Postgres.Password"
}
```

Field values are intentionally excluded because they may contain secrets.

A plugin can implement multiple interfaces (Walker + Visitor, Visitor + Refreshable, etc.).

## Built-in plugins

### defaults (`plugins/defaults`)

- `defaults.New()` — reads `default` tag, sets zero-valued fields
- `defaults.NewMetaOnly()` — only registers metadata (no field mutation)
- `defaults.NewWithRescan(loader)` — rescans struct after loading (catches map entries)

### customdefaults (`plugins/customdefaults`)

- `customdefaults.New()` — calls `SetDefaults()` if the struct implements it

### env (`plugins/env`)

- `env.New(prefix string)` — loads from env vars; prefix is prepended with `_`.
- Implements both `Walker` and `Visitor`. In `Parse()` it scans `os.Environ()`,
  expands slices of struct (by numeric index) and maps (by key), then re-flattens
  the conf and applies values. Works for nil/empty containers, pointer element
  types (`[]*T`, `map[string]*T`), and `map[string]<scalar>`.
- `env:"..."` on a field inside a slice element or map value acts as a
  per-segment override — the surrounding index/key is preserved so different
  elements don't collide. At the top level the tag anchors the full env name
  (only the global plugin prefix is prepended).

### flag (`plugins/flag`)

- `flag.Standard()` — registers fields with `flag` tag in `flag.CommandLine`

### loader (`plugins/loader`)

- `loader.NewLoader(decoders map[string]Unmarshal) (*Loader, error)` — create with decoder map
- `loader.AddFile(path string, optional bool) error` — add config file
- `loader.AddFiles(paths []string, optional bool) error` — add multiple files
- `loader.RegisterDecoder(format string, decoder Unmarshal) error` — register decoder
- `loader.DisallowUnknownFields(bool)` — enable strict mode
- `loader.GetUnknownFields() map[string][]string` — get unknown fields
- `loader.PresentFields() map[string]struct{}` — get explicitly set fields
- `loader.NewReader(src io.Reader, unmarshal Unmarshal) Plugin` — load from reader
- `loader.ReadFiles() (*FileSet, error)` — read every file once; `FileSet.Plugins()` returns
  plugins parsing exactly those bytes into the loader's unknown/present fields (cleared first)
  and a `restore` func for a rejected parse; `Equal` compares sets

### Local secrets (separate module)

Use [xconfiglocal and the standalone CLI](local.md) for development. Both
`xconfiglocal.NewFromSession()` and `xconfiglocal.New(cfg)` return
`(*xconfiglocal.Client, error)`. Register `client.Plugin(ctx, opts...)` with
`WithPlugins`. Stop refresh before closing the client.

### Legacy secret (`plugins/secret`)

Every nonempty tag is a literal key. Avoid mixing this provider with xconfiglocal.

- `secret.New(sourcer Sourcer) Plugin` — sourcer is `func(string) (string, error)`
- Fields with empty `secret:""` tag auto-generate name from field path (uppercased, dots→underscores)

### validate (`plugins/validate`)

- `validate.New(validators ...validate.CustomValidator) plugins.Plugin` accepts optional custom validators
- Also auto-calls `Validate()` method if the struct implements it

## Decoders

### xconfigyaml

```go
import "github.com/sxwebdev/xconfig/decoders/xconfigyaml"
decoder := xconfigyaml.New()
// decoder.Unmarshal(data, v) or use decoder.Unmarshal as loader.Unmarshal
```

Uses `github.com/goccy/go-yaml`.

### xconfigdotenv

```go
import "github.com/sxwebdev/xconfig/decoders/xconfigdotenv"
decoder := xconfigdotenv.New()
```

Uses `github.com/joho/godotenv`. Maps `.env` keys to struct fields by normalizing names
(lowercase, strip underscores). Supports nested structs, pointers, maps, and slices.

### xconfigjson

```go
import "github.com/sxwebdev/xconfig/decoders/xconfigjson"
decoder := xconfigjson.New()
```

Pass `decoder.Unmarshal` to the loader. It adapts the variadic `encoding/json/v2`
API to the loader callback and decodes numeric `time.Duration` values in
nanoseconds. Match JSON keys to struct tags exactly. Duplicate keys and invalid
UTF-8 are rejected. An explicit `null` resets scalar fields to their zero values.
Use base64 for byte arrays and supply exactly N elements for other `[N]T` fields.

## Supported types

The `field.Set(string)` method handles:

- `string` — direct assignment
- `bool` — via `strconv.ParseBool`
- `int`, `int8`, `int16`, `int32`, `int64` — via `strconv.ParseInt`
- `uint`, `uint8`, `uint16`, `uint32`, `uint64` — via `strconv.ParseUint`
- `float32`, `float64` — via `strconv.ParseFloat`
- `time.Duration` — via `time.ParseDuration`
- Slices of above types — comma-separated values
- Any `encoding.TextUnmarshaler` — via `UnmarshalText`
