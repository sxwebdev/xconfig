#!/usr/bin/env bash
# Build the independent macOS helper. Snapshots carry throwaway signatures.
set -euo pipefail
version=${1:?version}
mode=${2:?snapshot or release}
[[ "$version" =~ ^v1\.[0-9]+\.[0-9]+$ ]]
[[ $mode == snapshot || $mode == release ]]
out=.artifacts/keychain
mkdir -p "$out"
: > "$out/checksums.txt"
for arch in arm64 amd64; do
  dir="$out/$arch"
  mkdir -p "$dir"
  GOOS=darwin GOARCH=$arch CGO_ENABLED=1 go build -trimpath \
    -ldflags "-s -w -X main.version=$version" -o "$dir/xconfig-keychain" ./cmd/xconfig-keychain
  go run ./internal/securecli/sign xconfig-keychain "$version" "$arch" \
    "$dir/xconfig-keychain" "$dir/xconfig-keychain.json" "$mode"
  archive="xconfig-keychain_${version#v}_darwin_$arch.tar.gz"
  COPYFILE_DISABLE=1 tar -czf "$out/$archive" -C "$dir" xconfig-keychain xconfig-keychain.json
  (cd "$out" && shasum -a 256 "$archive" >> checksums.txt)
done
bash .github/homebrew/formula.sh "$version" "$out/checksums.txt" \
  "https://github.com/sxwebdev/xconfig/releases/download/cmd/xconfig-keychain/$version" \
  xconfig-keychain > "$out/xconfig-keychain.rb"
ruby -c "$out/xconfig-keychain.rb"
