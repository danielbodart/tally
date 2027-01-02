#!/bin/sh
# Checks the copies in this directory. With ARCHIVE, also the large files there.
#
#   third_party/verify.sh [ARCHIVE]
#   third_party/verify.sh --write      # after a change that you want
set -eu
archive=${1:-}
cd "$(dirname "$0")"
files() { find . -type f ! -name SHA256SUMS ! -name '*.pyc' | LC_ALL=C sort; }
if [ "$archive" = --write ]; then
  files | tr '\n' '\0' | xargs -0 sha256sum > SHA256SUMS
  exit
fi
sha256sum --quiet -c SHA256SUMS
[ "$(files)" = "$(sed 's/^[0-9a-f]*  //' SHA256SUMS)" ] || { echo "Error: third_party/SHA256SUMS does not list each file" >&2; exit 1; }
if [ -n "$archive" ]; then
  sums=$PWD/harmony-ng/archive.sha256
  cd "$archive"
  sha256sum --quiet -c "$sums"
  echo "archive: ok"
fi
echo "third_party: ok"
