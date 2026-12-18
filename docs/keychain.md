# Verified macOS Keychain sessions

Starting with v0.8.0, a new macOS session profile belongs to a separately
released helper. When only the CLI changes, the executable opening Keychain
keeps its identity. Expect one device-owner authentication per session or
administrative operation. macOS can request a password when the keychain is
locked, the helper changes, an old key is migrated or Touch ID is unavailable.

## Installation

Homebrew installs the helper dependency on macOS only.

```sh
brew install sxwebdev/tap/xconfig
xconfig keychain verify
```

With a tagged Go installation, install the signed components explicitly.
Repeat both installation commands after updating the Go package.

```sh
go install github.com/sxwebdev/xconfig/cmd/xconfig@v0.8.0
xconfig keychain install
xconfig keychain verify
```

The locally compiled executable delegates protected operations to the
verified release CLI of the same version. The launcher checks its proof
before replacing itself. A locally modified CLI cannot authenticate directly
to the helper. Install and repair fetch archives from the project releases
over HTTPS. Ordinary operations never fetch an executable.

The Go installer keeps one directory per architecture, component and version
under `~/Library/Application Support/xconfig/.components`. It validates the
staged executable and signed manifest before swapping directories. It reuses
an intact matching component. A Brew installation uses the CLI keg and
`opt/xconfig-keychain/libexec` in the same Homebrew prefix.

## Operations

| Command | Behavior |
| --- | --- |
| `xconfig keychain status` | Report local manifest checks, versions, protocol and compatibility. Read the Compatible field. |
| `xconfig keychain verify` | Require successful verification and a live authenticated handshake. |
| `xconfig keychain install` | Install missing or invalid signed components for a tagged Go installation. |
| `xconfig keychain repair` | Repeat verified installation. For Brew, follow the reinstall instruction. |
| `xconfig status` | Open the selected profile and count entries. Requires authentication for sessions. |
| `xconfig migrate --dry-run` | Inspect an existing profile without touching Keychain. |

For a damaged Brew installation, run
`brew reinstall sxwebdev/tap/xconfig-keychain sxwebdev/tap/xconfig`.
Verify again. Reinstallation cannot recreate a lost profile key. Never reset
your login keychain to resolve an xconfig error. Check that you are in your
normal macOS GUI login with the correct home directory and default keychain.

See [profile migration](migration.md) and [local configuration](local.md)
for existing installations, Git selection and trusted session boundaries.

## Security model

Each architecture has a signed JSON manifest containing component name,
release, OS, architecture, protocol, key identifier, CDHash and SHA-256.
The CLI and helper have separate Ed25519 trust roots. The manifest authenticates
the project's release independently of Apple's application distribution program.
Only the initial official installation establishes the local trust roots.
Treat the Go toolchain, release infrastructure and Homebrew installation as trusted.

A private socket pair carries a single operation. The helper validates the
parent audit token and running code against the CLI proof. The CLI checks
the running child before sending a request. The helper performs user
authentication, opens Keychain, manages encrypted generations and supervises
the trusted process tree. The existing session protocol carries scoped
values to authorized descendants. The CLI reads new input during set and
import. The profile encryption key stays in the helper. No daemon is required.

Check the operation, executable and project in the device-owner prompt.
An agent can invoke the real CLI and request approval. Its descendants
can access the selected profile if you authorize their launch. A trusted
program running modified code can also disclose secrets. Isolate untrusted
agents from the account, terminal, profile directory and debugging facilities.
A compromised user account or a malicious initial installation is outside
this protection boundary.

The release policy is local. Previously installed binaries cannot learn
about revocations offline. Apply security updates to both components.
The helper can occasionally require a new Keychain authorization after an
independent security update. Keep direct access limited to isolated accounts.
