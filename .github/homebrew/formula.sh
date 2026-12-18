#!/usr/bin/env bash
# Prints the Homebrew formula of a release, from formula.rb.tmpl and the
# release's checksums.txt:
#
#   formula.sh v0.8.0 checksums.txt https://github.com/sxwebdev/xconfig/releases/download/v0.8.0
set -euo pipefail

name=${4:-xconfig}
template=formula.rb.tmpl
targets=(darwin_arm64 darwin_amd64 linux_arm64 linux_amd64)
if [[ $name == xconfig-keychain ]]; then
  template=keychain.rb.tmpl
  targets=(darwin_arm64 darwin_amd64)
elif [[ $name != xconfig ]]; then
  exit 2
fi
version="${1#v}"
checksums="$2"
base="$3"

[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "bad version: $1" >&2; exit 1; }

args=(-e "s|@VERSION@|${version}|g" -e "s|@BASE@|${base}|g")
# The tap's first 0.7.0 formula builds from source. Give the binary release
# a higher package version so brew upgrade picks it up, then reset on 0.7.1.
if [[ "$version" == "0.7.0" ]]; then
  args+=(-e 's/^@REVISION@$/  revision 1/')
else
  args+=(-e '/^@REVISION@$/d')
fi

for target in "${targets[@]}"; do
  archive="${name}_${version}_${target}.tar.gz"
  sha="$(awk -v f="$archive" '$2 == f { print $1 }' "$checksums")"
  [[ "$sha" =~ ^[0-9a-f]{64}$ ]] || { echo "no checksum of $archive in $checksums" >&2; exit 1; }
  args+=(-e "s|@SHA_${target}@|${sha}|g")
done

sed "${args[@]}" "$(dirname "$0")/$template"
