# Upgrading a macOS local profile

New macOS session profiles use envelope v2. Existing session profiles use
v1 until you explicitly upgrade each profile. Upgrading Homebrew leaves
your profiles and Keychain items alone. Linux and direct profiles retain v1.

## Existing checkout

Stop active sessions and hot reloaders. Make sure your original credentials
can be recovered independently. Install the [verified components](keychain.md)
and use a trusted terminal in the checkout.

```sh
xconfig keychain verify
xconfig migrate --dry-run
xconfig migrate
xconfig status
xconfig run -- ./bin/ai-reviewer start
```

The preview lists the selected Git identity, profile, source and target
format, and whether a change is required. The preview does not test the
key or decrypt the profile. A repeated migration of v2 is a no-op.
Use `--profile test` to select another profile. For manual selection use
the same `--app` and optional `--namespace` that created the profile.
Run the command once per identity on the Mac. All linked checkouts using
the same identity see the change. Git bindings remain unchanged.

Expect a device-owner prompt and possibly a login keychain password
prompt for the old item. Only approve the expected helper and profile.
Cancel unexpected prompts. Never enter a credential in chat or on a command line.

## Storage and recovery

The helper locks one profile, authenticates the old envelope, generates a
new 32-byte key and writes a new encrypted generation. It reads back both
the new key and staged file and compares the values and timestamps. One
rename activates the file. The helper syncs the directory and authenticates
the active file before retiring the old Keychain item.

A failure before activation leaves the old profile in place. Retry the
preview first. Interruptions can leave an unused key or encrypted staging
file. If retirement fails after activation, the new profile is already active.
Verify it with `xconfig status`. Repeating migration does not remove a
leftover key. Never bulk-delete Keychain entries sharing the service name.

There is no automatic downgrade. An older CLI cannot administer v2.
Existing session clients can keep using the same socket protocol.
An existing direct profile continues to use the original backend.
The explicit macOS `--legacy` option keeps a v1 workflow for a custom
source build. It cannot open v2. To replace a direct profile, create a
separate session profile and enter the values privately before retiring
the old one.
