#!/usr/bin/env bash
# Tests scripts/release-json.sh: the file it writes is the one flake.nix
# reads, with each hash in the SRI form
# `nix hash convert --hash-algo sha256 --to sri` gives (worked out with it
# once, and written here, since ./run check runs where there may be no
# nix), and a SHA256SUMS missing an architecture, or a version that is not
# one, makes nothing. Run by ./run check.
set -euo pipefail
unset CDPATH

script=$(cd "$(dirname "$0")" && pwd)/release-json.sh
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

failures=0
fail() { echo "FAIL: $*" >&2; failures=$((failures + 1)); }

# The SHA-256 of "a", "b" and "c".
cat >"$work/SHA256SUMS" <<'SUMS'
ca978112ca1bbdcafac231b39a23dc4da786eff8147c4e72b9807785afee48bb  tally-linux-x64
3e23e8160039594a33894f6564e1b1348bbd7a0088d42c4acb73eeaed59c009d  tally-linux-arm64
2e7d2c03a9507ae265ecf5b5356885a53393a2029d241394997265a1a25aefc6  tally.service
SUMS

cat >"$work/want.json" <<'JSON'
{
  "version": "0.8.8",
  "assets": {
    "x86_64-linux": {
      "url": "https://github.com/danielbodart/tally/releases/download/v0.8.8/tally-linux-x64",
      "hash": "sha256-ypeBEsobvcr6wjGzmiPcTaeG7/gUfE5yuYB3ha/uSLs="
    },
    "aarch64-linux": {
      "url": "https://github.com/danielbodart/tally/releases/download/v0.8.8/tally-linux-arm64",
      "hash": "sha256-PiPoFgA5WUoziU9lZOGxNIu9egCI1CxKy3PurtWcAJ0="
    }
  }
}
JSON

if ! "$script" 0.8.8 "$work/SHA256SUMS" >"$work/got.json"; then
    fail "a release's SHA256SUMS: refused"
elif ! diff -u "$work/want.json" "$work/got.json"; then
    fail "a release's SHA256SUMS: not the release.json flake.nix wants"
fi

grep -v linux-arm64 "$work/SHA256SUMS" >"$work/short"
if "$script" 0.8.8 "$work/short" >/dev/null 2>&1; then
    fail "a SHA256SUMS without linux-arm64: accepted"
fi

if "$script" v0.8.8 "$work/SHA256SUMS" >/dev/null 2>&1; then
    fail "a version with a v: accepted"
fi

if [ $failures -gt 0 ]; then
    exit 1
fi
echo "release-json: ok"
