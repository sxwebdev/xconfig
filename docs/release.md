# Development and releases

The repository holds several Go modules, released together under one version:

| Directory                  | Module                                                 |
| -------------------------- | ------------------------------------------------------ |
| `.`                        | `github.com/sxwebdev/xconfig`                          |
| `decoders/xconfigdotenv`   | `github.com/sxwebdev/xconfig/decoders/xconfigdotenv`   |
| `decoders/xconfigjson`     | `github.com/sxwebdev/xconfig/decoders/xconfigjson`     |
| `decoders/xconfigyaml`     | `github.com/sxwebdev/xconfig/decoders/xconfigyaml`     |
| `sourcers/xconfigvault`    | `github.com/sxwebdev/xconfig/sourcers/xconfigvault`    |
| `sourcers/xconfiglocal`    | `github.com/sxwebdev/xconfig/sourcers/xconfiglocal`    |
| `cli/urfavecli`            | `github.com/sxwebdev/xconfig/cli/urfavecli`            |
| `cmd/xconfig`              | `github.com/sxwebdev/xconfig/cmd/xconfig`              |
| `watchers/xconfigfsnotify` | `github.com/sxwebdev/xconfig/watchers/xconfigfsnotify` |

`tests/integration` and `dev/tools` are never published.

## Development

Published `go.mod` files contain no `replace` directives, and modules that depend on the
core require the version being prepared. They build against the checkout through a
generated, git-ignored workspace:

```bash
make workspace   # writes go.work with checkout pins for the upcoming version
make build       # builds ./build/xconfig
make verify-install # isolated go install from the checkout and cached dependencies
make test        # go vet and go test -race in every module
make lint        # golangci-lint in every module
make fmt         # format Go files across the checkout with gofumpt
make fmt-check   # list unformatted files and fail without editing them
make vuln        # scan all workspace modules, including tests, with govulncheck
```

Go resolves the pinned tools on first use. Run `make tools` to download and
build them in advance. The separate `dev/tools` module stays outside the
workspace so its dependencies cannot affect the published modules.

`make vuln` queries `vuln.go.dev` for the current platform. It analyzes tests
with the `integration` build tag without running them. CI repeats this check on
Linux and macOS to cover both local credential providers. A reachable
vulnerability or a scanner error fails the check. Findings limited to unused
packages in a required module are informational.

To upgrade both tools, run `make update-tools`, review the changes to
`dev/tools/go.mod` and `dev/tools/go.sum`, then run `make fmt fmt-check vuln`
and review any formatting changes.

## Preparing a release

1. Rename `## Unreleased` in [CHANGELOG.md](../CHANGELOG.md) to `## vX.Y.Z — YYYY-MM-DD`
   and add a new empty `## Unreleased` above it.
2. Update every internal module requirement to vX.Y.Z, including the CLI and the local requirements in `tests/integration`.
3. Run the preflight:

   ```bash
   make release-check     # needs goreleaser v2.19.0
   make release-snapshot  # optional; writes .artifacts/release/
   ```

   `go run tools/release.go` checks the latest changelog entry, its notes, module paths,
   matching internal versions, and a `LICENSE` and no `replace` directives in each
   published module. Snapshots use the version in the changelog. Only stable `v0.x.y` and `v1.x.y` versions are supported.

## Publishing

Merge the release preparation into `master`, then open **Actions → release → Run
workflow**, select **master**, and enter the version. The workflow:

1. Validates the input against `CHANGELOG.md` and the module manifests.
2. Runs the complete CI workflow.
3. Checks that the previous root tag is older and an ancestor of the release commit, and
   validates the GoReleaser configuration with a snapshot.
4. Pushes `vX.Y.Z` and `<module>/vX.Y.Z` for every published module in one atomic push.
5. Publishes the matching changelog section as release notes, CLI archives for macOS and Linux on amd64 and arm64, and SHA-256 checksums. Run the full snapshot on macOS with CGO and Apple command line tools.
6. Uses the repository secret `HOMEBREW_TAP_TOKEN` to open a formula update PR in `sxwebdev/homebrew-tap`. The tap workflow tests the release binaries. Once merged, install using `brew install sxwebdev/tap/xconfig`. If this step fails, retry the Homebrew job without moving tags.

Tags are never force-pushed; a tag pointing to another commit stops the workflow. A
failed run can be rerun on the same commit and reuses the tags it already pushed. Once
the tags are pushed the modules are installable, so if the GitHub Release step fails,
rerun the workflow instead of moving tags.
