# CLAUDE.md

## Go development tools

Use `make fmt`, `make fmt-check` and `make vuln` from the repository root.
The Makefile resolves gofumpt and govulncheck with
`GOWORK=off go tool -modfile=dev/tools/go.mod` and restores the checkout
workspace for vulnerability analysis. Keep `dev/tools` outside `go.work`.
Do not install or invoke global copies of these tools, since other versions
can change formatting or scan results.

Use `make tools` to warm the cache. For a deliberate upgrade, run
`make update-tools`, inspect both tool manifests, then run
`make fmt fmt-check vuln` and review the diff.

## Before every release

Use the [release guide](docs/release.md) and check the following before tagging.
For the upcoming release, the target is `v0.8.0`. Keep this example current.

1. Compare changes since the previous root tag with `CHANGELOG.md`. Record
   breaking changes, migration steps, security fixes, tools and user-facing
   features in the newest dated section. Keep `## Unreleased` above it.
2. Set every `github.com/sxwebdev/xconfig` requirement and submodule requirement
   to the same `vX.Y.Z`, including indirect entries in `cmd/xconfig` and local
   replacements' requirements in `tests/integration`. Keep published manifests
   free of replacements. Review dependency updates and their sums separately.
3. Check all Go and toolchain directives, the workspace generator, CI and
   release workflows. Review CLI install examples, README, docs and the
   repository skill. Update independent tool versions only when needed.
4. Compare the published module list in `tools/release.go` with the workspace
   in `tools/dev.go`. Check local and remote tags. Expect one root tag
   `vX.Y.Z` and one `<module>/vX.Y.Z` per published submodule, all pointing
   to the same commit. Exclude `tests/integration` and `dev/tools`.
5. Run `make workspace`, `make all`, `make release-check` and `make verify-install`.
   Check the installed CLI version. On macOS, run `make release-snapshot` and
   verify all four archive names, checksums and the Homebrew formula version
   against the changelog. Confirm CI passed on the final PR commit.
6. Publish only when explicitly requested, using the release workflow on
   `master`. Never move existing tags. Verify the GitHub release notes,
   archives and the `sxwebdev/homebrew-tap` formula PR. Use checksums from
   the published release for the distribution formula.

The macOS helper has an independent release tag `cmd/xconfig-keychain/v1.0.0`.
Never include it in the coordinated CLI tags. Keep its module requirements aligned
with the workspace. Check both signing pins and the helper compatibility floor,
release the helper first when required and test both formulae and signed
archives after installation. See [signing and publishing](docs/release.md).

## General guidelines

Behavioral guidelines to reduce common LLM coding mistakes. Merge with project-specific instructions as needed.

**Tradeoff:** These guidelines bias toward caution over speed. For trivial tasks, use judgment.

## 1. Think Before Coding

**Don't assume. Don't hide confusion. Surface tradeoffs.**

Before implementing:

- State your assumptions explicitly. If uncertain, ask.
- If multiple interpretations exist, present them - don't pick silently.
- If a simpler approach exists, say so. Push back when warranted.
- If something is unclear, stop. Name what's confusing. Ask.

## 2. Simplicity First

**Minimum code that solves the problem. Nothing speculative.**

- No features beyond what was asked.
- No abstractions for single-use code.
- No "flexibility" or "configurability" that wasn't requested.
- No error handling for impossible scenarios.
- If you write 200 lines and it could be 50, rewrite it.

Ask yourself: "Would a senior engineer say this is overcomplicated?" If yes, simplify.

## 3. Surgical Changes

**Touch only what you must. Clean up only your own mess.**

When editing existing code:

- Don't "improve" adjacent code, comments, or formatting.
- Don't refactor things that aren't broken.
- Match existing style, even if you'd do it differently.
- If you notice unrelated dead code, mention it - don't delete it.

When your changes create orphans:

- Remove imports/variables/functions that YOUR changes made unused.
- Don't remove pre-existing dead code unless asked.

The test: Every changed line should trace directly to the user's request.

## 4. Goal-Driven Execution

**Define success criteria. Loop until verified.**

Transform tasks into verifiable goals:

- "Add validation" → "Write tests for invalid inputs, then make them pass"
- "Fix the bug" → "Write a test that reproduces it, then make it pass"
- "Refactor X" → "Ensure tests pass before and after"

For multi-step tasks, state a brief plan:

```text
1. [Step] → verify: [check]
2. [Step] → verify: [check]
3. [Step] → verify: [check]
```

Strong success criteria let you loop independently. Weak criteria ("make it work") require constant clarification.

---

**These guidelines are working if:** fewer unnecessary changes in diffs, fewer rewrites due to overcomplication, and clarifying questions come before implementation rather than after mistakes.
