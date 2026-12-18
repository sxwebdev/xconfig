# Set up encrypted development profiles

Use this workflow for a Go service adopting `github.com/sxwebdev/xconfig/sourcers/xconfiglocal`.
Keep the existing production entry point and Vault policy. A trusted operator
runs the service with real secrets. The agent can implement and test the
integration entirely with synthetic data.

## 1. Identify the service and its inputs

- Inspect the service's Go module, config types, bootstrap, development target
  and approved public examples. Exclude real dotenv files, private YAML/JSON,
  local profile files and credential stores from searches and tool output.
  Do not dump the environment, Git URLs, config structs or snapshots.
- Derive a list of key **names** from types, tags and the application's prefix.
  If ownership or sensitivity is ambiguous, ask for field names only.
  Never ask for a secret in chat. Avoid generating real defaults or examples.
- Choose split mode by default. Keep public settings in the existing loader.
  For an entirely private profile, use all-fields mode below. Do not silently
  change production selection when a local session is absent or fails.
- Keep the agent outside `xconfig run` and `xconfig shell`. Every descendant
  can request credentials. Review code, build scripts and dependencies before
  running them in a trusted terminal. Use a separate account or sandbox to
  isolate untrusted processes from OS credential services and debugging.

## 2. Install compatible components

Use a published release. The macOS helper requires CLI v0.8.0 or later. Match
the application's xconfig modules. For an existing pinned service, substitute
its compatible version. Add only the local provider to the application module.

```sh
go get github.com/sxwebdev/xconfig/sourcers/xconfiglocal@v0.8.0
```

Install the standalone CLI separately. Choose one method after publication.

```sh
go install github.com/sxwebdev/xconfig/cmd/xconfig@v0.8.0
```

```sh
brew trust --tap sxwebdev/tap
brew install sxwebdev/tap/xconfig
```

Check `xconfig --version` and `xconfig init --help`. On macOS, Brew includes
the helper. For a tagged Go installation run `xconfig keychain install` after
each CLI update. Use `xconfig keychain status` and `xconfig keychain verify`
without unlocking a profile. On failure stop and report the error. Never
bypass signature checks with legacy or direct mode.

For an existing session profile use `xconfig migrate --dry-run` with the same
project flags. If required, have the operator run `xconfig migrate` from a
trusted terminal. Preserve direct profiles. Avoid `xconfig status` in unattended
checks because it opens the profile. Never reset the login keychain.
Keep interactive approvals and real inputs with the operator.

Before publication use fixtures and the development test suite.
Test unpublished modules
in a disposable Go workspace. Keep local replaces out of published manifests.
The root library and local plugin do not need urfave/cli. For an embedded
command, keep `github.com/sxwebdev/xconfig/cli/urfavecli` in a CLI module.

On macOS, a source-built CLI needs CGO and Apple command line tools. The
prebuilt CLI uses login Keychain and device-owner authentication. Linux
requires desktop Secret Service, `/usr/bin/secret-tool` and `/usr/bin/zenity`.
A Linux confirmation dialog has different security properties from Touch ID.
There is no Windows backend or automatic plaintext fallback.

## 3. Wire the development entry point

Adapt this function to the service. Keep the existing public loader if needed.
Call it from the explicit local branch. Use the existing Vault client and
`vaultClient.Plugin(ctx)` in the production branch. Use a separate fixture
path for tests. Never retry a failed local load with environment secrets.

```go
package config

import (
    "context"

    "github.com/sxwebdev/xconfig"
    "github.com/sxwebdev/xconfig/plugins/loader"
    "github.com/sxwebdev/xconfig/plugins/validate"
    "github.com/sxwebdev/xconfig/sourcers/xconfiglocal"
)

type Config struct {
    Port       int    `default:"8080" env:"PORT"`
    DBPassword string `env:"DB_PASSWORD" secret:"true" vault:"true"`
}

func LoadLocal(ctx context.Context, public *loader.Loader) (xconfig.Config, func(), error) {
    client, err := xconfiglocal.NewFromSession()
    if err != nil {
        return nil, nil, err
    }
    opts := []xconfig.Option{xconfig.WithPlugins(client.Plugin(ctx), validate.New())}
    if public != nil {
        opts = append(opts, xconfig.WithLoader(public))
    }
    manager, err := xconfig.Load(&Config{}, opts...)
    if err != nil {
        _ = client.Close()
        return nil, nil, err
    }
    return manager, func() {
        manager.StopRefresh()
        _ = client.Close()
    }, nil
}
```

After checking the error, defer the returned cleanup in the service's lifetime
scope. Read `xconfig.Snapshot[Config](manager)` at startup and after each
published refresh. Keep validation last. Validate required fields in production
even if the local provider already rejects missing or empty keys.

- **Split mode.** Tag individual leaves. `secret:"true"` or `secret:""` uses
  the env name with any `xconfig.WithEnvPrefix`. For example, prefix `APP`
  changes `DB_PASSWORD` to `APP_DB_PASSWORD`. `secret:"EXACT_KEY"` bypasses
  the prefix. `vault:"true"` alone selects only Vault. Avoid `secret.New`
  in this chain because it treats `true` as a literal key.
- **All-fields mode.** Use `client.Plugin(ctx, xconfiglocal.WithAllFields())`.
  Omit the public loader. This disables standard file, env, flag and default
  inputs. Provision every leaf, including `PORT` in this example.
- **Optional keys.** Pass `xconfiglocal.WithOptionalKeys("APP_OPTIONAL")` to
  `client.Plugin` only for intentionally optional resolved keys. Missing or
  empty optional values clear their fields. Use contiguous slice indices
  from zero. Examples include `NODES_0_TOKEN` and `SERVICES_API_TOKEN`.
- **Public inputs.** `Load` enables protection for local profiles automatically.
  Remove private assignments from public files and SetDefaults. Nonzero
  assignments fail with `xconfig.ErrProtectedSecret`. Hooks and decoders
  still execute inside the trusted process.

## 4. Verify without credentials

Use `xconfig init --dry-run` from the service to preview the identity without
accessing Keychain or writing a binding. Check for manual overrides without
printing their values. Use only a temporary synthetic file for agent-run
`xconfig import --from sample.env --dry-run`. Assert key names are present and
fixture values are absent. A preview never proves that decryption works.

Run the service's targeted tests with fixtures and no inherited session.
A useful negative test for the example is shown below.

```go
package config

import (
    "errors"
    "testing"

    "github.com/sxwebdev/xconfig/sourcers/xconfiglocal"
)

func TestLocalNeedsSession(t *testing.T) {
    t.Setenv("XCONFIG_SESSION", "")
    t.Setenv("DB_PASSWORD", "synthetic-only")
    _, _, err := LoadLocal(t.Context(), nil)
    if !errors.Is(err, xconfiglocal.ErrSessionRequired) {
        t.Fatal("local startup must require a supervised session")
    }
}
```

For offline docs, use a fresh struct with `xconfig.WithOfflineDocumentation()`.
When using all-fields mode, pass the same provider option for redaction.
In the xconfig repository, use `make test` for the memory keyring and real
child-process tests. Keep live Keychain tests opt-in and operator-approved.

## 5. Give the developer a short handoff

Prepare the commands with the service's actual entry point and key names.
Run the following steps in a trusted developer terminal outside the agent.

```sh
xconfig init
xconfig set --key DB_PASSWORD
xconfig run -- go run ./cmd/server
```

The developer enters values at the hidden prompt. For migration, the developer
can preview `xconfig import --from .env --keys DB_PASSWORD --dry-run` and then
remove `--dry-run`. Import leaves the input intact. Verify the service before
removing plaintext copies. Rotate any credentials previously committed or exposed.
Never put values in command arguments, a Makefile or agent transcripts.

For hot reload, ensure Air starts the service in its explicit local mode.
Wrap the existing development command once, for example `xconfig run -- air`.
Stop the supervisor **before** an agent edits watched files, or run Air in
a reviewed checkout the agent cannot modify. An automatic rebuild can execute
agent-written code with live credentials even when the agent runs in another
terminal. Each new supervisor and administrative operation can request
authentication. Restarts under one supervisor reuse its session.

## Project selection and recovery

- First init derives the host and every parent group from the Git fetch remote.
  For `git@gitlab.example.org:company/payments/backend/api.git`, the namespace
  is `gitlab.example.org/company/payments/backend`, the app is `api` and the
  profile defaults to `local`. Another group ending in `backend/api` stays
  separate. The same rules support GitHub, OneDev and other Git servers.
- The checkout remembers the selection in local Git config. Worktrees share
  it. A new clone needs one init and can reuse the same local profile. Do not
  add a namespace constant to Go code. For a non-default remote use
  `xconfig init --remote upstream`.
- On a remote mismatch, exit the supervised shell and review
  `xconfig init --from-git --dry-run`. Only rebind intentionally. Add the
  chosen remote and profile to both preview and init. Rebinding does not
  migrate old secrets.
- In a monorepo or without a remote, use a distinct explicit identity on
  **each** command, such as `xconfig init --namespace acme/platform --app billing`
  followed by `xconfig run --namespace acme/platform --app billing -- go run ./cmd/billing`.
  Manual selection bypasses Git. Keep any environment overrides scoped to
  that service. Use `--profile test` consistently for a secondary profile.
- For a missing key, check spelling, prefixes, selected profile and tags.
  For denied access, verify the trusted parent process and identity. Keep
  session mode enabled. Never reset, destroy, rotate or rebind a developer's
  profile as an automatic repair.
