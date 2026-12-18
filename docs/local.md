# Encrypted local configuration

Keep development secrets outside the checkout. The default setup lets a developer
approve a session once and restart a service inside it. The same Go struct can
use Vault in production. No local Vault, shared server or background daemon is
required.

## Choose a boundary

Use a normal, unprivileged shell for an agent. Give it fixtures and a disposable
database. Open the trusted session separately. Review the code, build scripts,
dependencies and shell startup files before running them with real credentials.

| Consumer                                | Access                                                                             |
| --------------------------------------- | ---------------------------------------------------------------------------------- |
| Agent inspecting a checkout             | Public settings, Go types, tags and examples                                       |
| Agent running tests outside the session | Test fixtures only, provided its sandbox also blocks credential and process access |
| Trusted command and its descendants     | Can request any key in the selected application and profile                        |
| Production service                      | Its existing Vault plugin and production policy                                    |

**Running modified code in a trusted process gives it access to the secrets.**
Keep agents, unreviewed tests and IDE extensions outside that process tree.
Stop supervised hot reloaders such as Air before letting an agent edit watched
files, or run them from a reviewed checkout the agent cannot modify. A rebuild
can execute the edits with credentials even across separate terminals.
Use OS isolation or a separate account to deny access to credential services,
profile files, sockets and debugging. Avoid passing credentials to an agent
through its environment, terminal history or logs. Encryption protects stored
data. It cannot revoke values already copied into memory or secure a compromised
OS account.

## Install

Choose one installation method.

```sh
brew trust --tap sxwebdev/tap
brew install sxwebdev/tap/xconfig
```

```sh
go install github.com/sxwebdev/xconfig/cmd/xconfig@latest
# macOS only
xconfig keychain install
```

Run `xconfig --version` to identify the installed executable. On macOS,
run `xconfig keychain verify` and [migrate existing v1 sessions](migration.md).
[Keychain setup](keychain.md) covers upgrades and repair. Development
builds without signed components can use synthetic fixtures and dry runs.

- macOS uses the login Keychain and LocalAuthentication. Building from source
  requires CGO and the Apple command line tools. The prebuilt Homebrew archive
  requires no Go compiler. A session asks macOS for device-owner authentication
  (Touch ID or the system fallback). The Keychain independently evaluates the
  executable's access control list. Changing the helper binary or locking the keychain may trigger another
  system prompt. Ordinary CLI updates reuse the same helper. The
  application itself needs no Keychain permissions in session mode.
- Linux requires a desktop Secret Service, `/usr/bin/secret-tool` and, for session
  authorization, `/usr/bin/zenity`. The latter is a confirmation dialog. Other
  processes connected to an unlocked Secret Service may have access. Isolate
  the desktop session from untrusted processes.
- Windows credential storage and session supervision are outside this release.
  Platforms without a native backend do not fall back to plaintext.

## Start in a Git checkout

Run these commands from the repository or a subdirectory, in a trusted
terminal. The service must use the [session client](#load-a-profile-in-go).

```sh
xconfig init
xconfig set --key DB_PASSWORD
xconfig run -- air
```

Enter the password at the hidden prompt. For a single launch, use
`xconfig run -- go run ./cmd/server`. A session unlock covers all restarts
under the same supervisor. Each new supervisor or administrative command
can require separate authentication.

On first use, `init` asks the local Git executable for the fetch URL of
`origin`. It never contacts the Git server. Preview the selection without
writing files, changing Git settings or opening Keychain.

```console
$ xconfig init --dry-run
{"Namespace":"gitlab.example.com/company/payments/backend","App":"api","Profile":"local"}
```

The last path segment selects the app. The host and **every parent group**
form the namespace. No provider-specific API or account setup is required.

| Git fetch remote | Namespace | App |
| --- | --- | --- |
| `git@github.com:acme/api.git` | `github.com/acme` | `api` |
| `https://gitlab.example.com/company/payments/backend/api.git` | `gitlab.example.com/company/payments/backend` | `api` |
| `git@gitlab.example.com:company/wallets/backend/api.git` | `gitlab.example.com/company/wallets/backend` | `api` |
| `ssh://git@code.example.org:6611/org/platform/infra/releases/common/api.git` | `code.example.org:6611/org/platform/infra/releases/common` | `api` |

GitHub, GitLab, OneDev and other servers follow the same rules. HTTP(S),
SSH, SCP-style and Git URLs work. The CLI normalizes host case, removes
default ports, a trailing slash and the final `.git` suffix, and preserves
path case. URL credentials, query strings and fragments are excluded.
Nonstandard ports, SSH aliases and different server path prefixes select
distinct identities. Local filesystem remotes require manual selection.

### How the checkout remembers the project

- After successful initialization, the CLI saves the remote name, namespace,
  app and profile in the local Git setting `xconfig.project`. This setting
  contains no fetch URL or secret and is shared by linked worktrees.
  No tracked file changes. Use `xconfig init --remote upstream` to choose
  another remote on first use.
- A new clone needs one `xconfig init`. The same identity on the same machine
  reuses its existing profile if the access mode matches. No values are
  copied or overwritten. A different machine needs its own secrets.
- Subsequent commands check the saved identity against the current remote.
  A missing or changed project stops the command before unlocking secrets.
  After a deliberate move, review `xconfig init --from-git --dry-run` and
  run `xconfig init --from-git` to rebind. Both commands default to `origin`
  and profile `local`. Include `--remote upstream` or `--profile dev` as
  needed. Rebinding leaves the old profile in place.
- The default profile is `local`. To add a second profile to a bound project,
  use `xconfig init --profile test` and `xconfig run --profile test -- air`.
  This does not change the stored default. Inside a supervised shell, the
  CLI checks the checkout against the session identity. Exit the shell
  before switching projects or rebinding. To forget only the binding, run
  `git config --local --unset-all xconfig.project`. The `destroy --yes`
  command deletes the selected profile for all clones and keeps the binding.

Git identity prevents accidental mix-ups. It does not authenticate a checkout
or its code. Verify the project and trust its contents before granting access.

### Manual selection

For a directory without a remote, a monorepo with several services or a
script that needs a fixed identity, supply the app explicitly.

```sh
export XCONFIG_NAMESPACE=acme/platform
export XCONFIG_APP=billing
xconfig init
xconfig run -- go run ./cmd/billing
```

Explicit `--app` and optional `--namespace` (or their environment variables)
bypass Git for that command and leave any binding untouched. A namespace
requires an app. Clear both environment variables to restore Git selection.
Do not combine manual selection with `--remote` or `--from-git`. Each flag
overrides its corresponding environment variable. `--profile` and
`XCONFIG_PROFILE` work in both modes.

Profiles and apps without a namespace match `[a-z0-9][a-z0-9_-]{0,62}`.
Namespaced projects support mixed case, Unicode letters, digits, internal
spaces and punctuation such as dots, underscores and hyphens. Each path
component can use up to 255 bytes and the namespace up to 8192 bytes.
Empty components and traversal segments are rejected.

## Migrate a service

Start in a trusted checkout. Skip the first command if already initialized.

```sh
xconfig init
xconfig import --from .env --keys DB_PASSWORD,TRONGRID_API_KEY --dry-run
xconfig import --from .env --keys DB_PASSWORD,TRONGRID_API_KEY
xconfig status
xconfig run -- go run ./cmd/server
```

Import leaves the source untouched. Verify the service first. Then remove the
imported secrets from the source, backups, logs and development environment.
Rotate credentials previously exposed in version control. Keep public settings
such as ports and database hosts in the existing loader.

For repeated builds use `xconfig run -- air` or `xconfig shell`. Exit the shell
to close its session. An IDE must start the service under the supervisor to
participate. An unrelated terminal cannot join by copying the socket path.

Since v0.7.1, pressing Ctrl+C in the terminal gives the supervised command
up to two minutes to stop. If it exits successfully, `xconfig run` returns
success. A failing command keeps its nonzero exit code.

## Load a profile in Go

Install `github.com/sxwebdev/xconfig/sourcers/xconfiglocal` separately. The
root module still uses the standard library only. Neither module depends on
urfave/cli.

```go
package config

import (
    "context"

    "github.com/sxwebdev/xconfig"
    "github.com/sxwebdev/xconfig/plugins/loader"
    "github.com/sxwebdev/xconfig/sourcers/xconfiglocal"
)

type Config struct {
    Port int `default:"8080"`
    DBPassword string `env:"DB_PASSWORD" secret:"true" vault:"true"`
    APIKey string `env:"TRONGRID_API_KEY" secret:"true" vault:"true"`
}

func LoadLocal(ctx context.Context, files *loader.Loader) (xconfig.Config, *xconfiglocal.Client, error) {
    client, err := xconfiglocal.NewFromSession()
    if err != nil {
        return nil, nil, err
    }
    var cfg Config
    manager, err := xconfig.Load(&cfg,
        xconfig.WithLoader(files),
        xconfig.WithProtectedSecrets(),
        xconfig.WithPlugins(client.Plugin(ctx)),
    )
    if err != nil {
        _ = client.Close()
        return nil, nil, err
    }
    return manager, client, nil
}
```

`NewFromSession` takes the identity from the supervisor. The Go application
needs neither Git nor a hardcoded repository name. Outside a session this
constructor returns `ErrSessionRequired`. To pin a service to one identity,
use `xconfiglocal.New(&xconfiglocal.Config{Namespace: "acme/platform", App: "billing"})`.
A session for a different identity cannot supply its values.

Pass a configured loader or omit `WithLoader` for a service without files.
Read `xconfig.Snapshot[Config](manager)` after success. Stop refresh before
closing the client. In production, register `vaultClient.Plugin(ctx)` instead.
Keep validation last. Do not mix the legacy `secret.New` provider into this
chain. It interprets a nonempty secret tag as a literal key.

| Field tag or option                             | Local behavior                                                                        |
| ----------------------------------------------- | ------------------------------------------------------------------------------------- |
| `secret:"true"` or `secret:""`                  | Select the leaf and use its environment name                                          |
| `secret:"MY_KEY"`                               | Use that exact key, including any desired prefix                                      |
| `env:"DB_PASSWORD"`                             | Override the generated name when the field is selected                                |
| `vault:"true"` alone                            | No local selection                                                                    |
| `xconfig.WithEnvPrefix("APP")`                  | Prefix generated names, including env overrides                                       |
| `xconfiglocal.WithOptionalKeys("APP_OPTIONAL")` | Clear the field when the resolved key is absent or empty                              |
| `xconfiglocal.WithAllFields()`                  | Select every leaf and disable standard files, defaults, environment and flags in Load |

Pass the last two options to `client.Plugin(ctx, ...)`. Label secret leaves
individually. Maps and slices of structs use names such as
`EXCHANGES_MAIN_TOKEN` and `NODES_0_API_KEY`. Use contiguous zero-based indices
up to 4095 when expanding protected slices.
A profile can grow containers. Removing a required entry rejects refresh.
Deleting an optional entry clears its value and keeps the container slot.
A literal alias must be unique across the resulting fields. Unknown keys
are ignored. The client also exposes `Get(ctx, key)` for a single explicit lookup.

Required keys reject missing and empty values. The plugin never falls back to
other sources. Load automatically enables protection for the local provider. `WithProtectedSecrets` also skips standard env, flag and default
assignments for tagged fields and rejects nonzero secret assignments from
files or SetDefaults. File decoders and hooks still execute in process and
must be trusted. Avoid placing secrets in those inputs even with protection.
For a completely private configuration use `WithAllFields` and remove real
values from tags, examples and the checkout.

Use `xconfig.GenerateMarkdown(&Config{}, xconfig.WithOfflineDocumentation())`
for documentation from a fresh struct. GenerateMarkdown skips the built-in secret, Vault and local providers.
Offline mode also skips other user plugins, files, environment, flags and SetDefaults. Pass the
same all-fields plugin option when documenting an all-private profile.
Usage and Markdown omit values of fields tagged with `secret` or `vault:"true"`.
Never log whole structs, snapshots or raw errors from custom application hooks.

## Operations

Pass flags after each subcommand. Administrative operations may ask
for authentication separately. Output is JSON on stdout and safe diagnostics
on stderr. Child commands inherit the terminal and control their own output.

| Command                        | Behavior                                                                                       |
| ------------------------------ | ---------------------------------------------------------------------------------------------- |
| `init`                         | Initialize a profile or bind a new checkout to an existing one                                 |
| `init --dry-run`               | Print the selected project and profile without opening the store                               |
| `set --key NAME`               | Read a hidden terminal value. There is no value flag                                           |
| `unset --key NAME`             | Remove a single entry                                                                          |
| `list`                         | List key names and UTC update times                                                            |
| `status`                       | Verify decryption and report the entry count                                                   |
| `import --from PATH`           | Load .env, JSON or YAML. Select names with --keys. Use --overwrite to replace existing entries |
| `import --from PATH --dry-run` | Print selected names without unlocking or changing storage                                     |
| `run -- COMMAND ARGS...`       | Supervise one command and its descendants                                                      |
| `shell`                        | Supervise a shell until exit                                                                   |
| `rotate`                       | Replace the encryption key. Restart existing sessions                                          |
| `destroy --yes`                | Delete the profile and retire its key                                                          |

Import converts nested YAML and JSON paths to uppercase keys separated by
underscores. Array indices become numeric segments. Quote strings such as
access tokens and numbers with leading zeros. Use flat keys for explicit
aliases. The CLI has no access to your application's Go tags. Dry-run lists
names, including names that may already exist in storage. There is no plaintext
export command.

**Direct access is an explicit opt-in.** Initialize a separate profile with
`xconfig init --profile ide --direct`. Use `New` with the exact app and
namespace from `xconfig init --profile ide --dry-run`, `Profile: "ide"` and
`Access: xconfiglocal.AccessDirect` in the client. Direct callers read the key
themselves, subject to OS permissions and possible prompts after rebuilds.
A session-only profile rejects direct access. Reserve direct access for
isolated trusted accounts. Session mode never falls back to direct access.

## Implementation and failure behavior

- The profile is stored under `os.UserConfigDir()/xconfig/<id>/<profile>.xcfg`.
  For a namespaced app, the ID is `ns-` followed by the lowercase hex SHA-256
  digest of `<namespace>/<app>`. This keeps paths short and preserves case
  distinctions on case-insensitive filesystems. The same ID scopes Keychain
  entries. An empty namespace keeps the original app directory and key IDs.
  Namespaced lookups never fall back to those profiles.
  On macOS the base is `~/Library/Application Support`. The app directory
  uses mode 0700 and the profile uses 0600. The profile header contains XCFG,
  version, access mode and a random generation ID. AES-256-GCM encrypts names,
  values and timestamps with a fresh nonce and authenticates the header and
  app/profile scope. Each generation uses an independent random 32-byte key.
  Protected sessions use `com.sxwebdev.xconfig.v2`. Legacy and direct
  profiles use `com.sxwebdev.xconfig.v1`.
- Writers serialize with an advisory file lock. They sync an encrypted temporary
  file and atomically rename it. Rotation installs the new generation before
  retiring the old key. An interruption may leave an unused key. Losing the
  only key makes the corresponding profile unrecoverable. Keep an independent
  credential recovery procedure.
- A supervisor retains its key in memory. It sets `XCONFIG_SESSION` to a
  Unix socket path and passes `XCONFIG_NAMESPACE`, `XCONFIG_APP` and
  `XCONFIG_PROFILE` to the child. No stored values are exported.
  The client verifies the supervisor is an ancestor. The server checks OS peer credentials and process ancestry before disclosing
  key names and again before answering a batch request. The client selects
  names from the catalog and requests just the required values. The server
  rereads authenticated ciphertext for each request. The default I/O timeout
  is five seconds. The scope of trust is the entire supervised process tree.
- `Refresh` and `StartRefresh` use the existing private staging copy. Invalid
  values, a broken file, a missing key or a closed session fail the cycle.
  The previous snapshot remains available. Read a fresh snapshot after
  `Published`. Changes contain field paths only. Rotation invalidates
  existing sessions. Ordinary edits require no session restart.
- Use `errors.Is` with `ErrSessionRequired`, `ErrSessionClosed`,
  `ErrAccessDenied`, `ErrKeyUnavailable`, `ErrCorruptedStorage`,
  `ErrSecretNotFound` or `ErrInvalidValue`. `SecretValueError` exposes the
  field and key without retaining the rejected value.

## Embed the CLI

Import `github.com/sxwebdev/xconfig/cli/urfavecli` in the CLI module of the
host. Use `urfavecli.Command(urfavecli.Config{Resolve: resolve})` and append
the command to the host's urfave/cli v3 root. Resolve returns a Target with a
Runner and optional Cleanup. Set `EnableGit` to expose Git selection flags
when the host implements discovery in Resolve. Return `Target.Project` to
report the resolved identity in previews and status. Provide ReadSecret, ReadFile and Launch to enable
their respective operations. Destroy is hidden unless EnableDestroy is set.
See [the standalone composition](../cmd/xconfig/internal/app/app.go) and
[the adapter test](../cli/urfavecli/command_test.go).

## Verification

Run `make test`, `make lint`, `make verify-install` and the
[release checks](release.md). The automated tests use a memory keyring and
real child processes. In an interactive macOS login, run the following
explicit test to exercise the native Keychain and approve one session.

```sh
make workspace
XCONFIG_INTERACTIVE_TEST=1 go test -count=1 -run '^TestInteractive(Keychain|Child)$' ./sourcers/xconfiglocal
```

The test creates a unique disposable credential, checks two child launches
and deletes its own item. During initial development, native authentication
and both launches passed on Apple silicon. The locally installed Go and
Homebrew builds also passed separate disposable direct-profile checks
covering import, key rotation, supervised child launches and destruction.
Linux release archives were cross-compiled. Desktop authentication on Linux
requires a separate integration test.
