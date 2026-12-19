#!/bin/sh
# model-buddy installer.
#   curl -fsSL https://raw.githubusercontent.com/crathgeb/model-buddy/main/scripts/install.sh | sh
#
# Environment:
#   MODEL_BUDDY_VERSION  install a specific version (X.Y.Z or vX.Y.Z) instead of the latest
#   INSTALL_DIR          install directory (default: /usr/local/bin if writable, else ~/.local/bin)
#   MODEL_BUDDY_BASE_URL override the GitHub repo URL (testing)
set -eu

REPO_URL="${MODEL_BUDDY_BASE_URL:-https://github.com/crathgeb/model-buddy}"

say() { printf '%s\n' "$*"; }
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

need() { command -v "$1" >/dev/null 2>&1 || die "required command not found: $1"; }

need curl
need tar
need uname
need mktemp

case "$(uname -s)" in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  *) die "unsupported OS: $(uname -s) (supported: darwin, linux)" ;;
esac

case "$(uname -m)" in
  x86_64 | amd64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) die "unsupported architecture: $(uname -m) (supported: amd64, arm64)" ;;
esac

# Resolve the version. The /releases/latest redirect avoids the GitHub API rate limit.
version="${MODEL_BUDDY_VERSION:-}"
if [ -z "$version" ]; then
  say "Resolving latest model-buddy release..."
  location="$(curl -fsSI -o /dev/null -w '%{redirect_url}' "$REPO_URL/releases/latest")" ||
    die "could not resolve latest release from $REPO_URL/releases/latest"
  version="${location##*/}"
  [ -n "$version" ] || die "latest release redirect did not include a tag"
fi
version="${version#v}"
case "$version" in
  [0-9]*.[0-9]*.[0-9]*) ;;
  *) die "invalid version: $version (want MAJOR.MINOR.PATCH)" ;;
esac
case "$version" in
  *[!0-9.]*) die "invalid version: $version (want MAJOR.MINOR.PATCH)" ;;
esac

archive="model-buddy_${version}_${os}_${arch}.tar.gz"
base="$REPO_URL/releases/download/v${version}"

tmp="$(mktemp -d 2>/dev/null || mktemp -d -t model-buddy)"
trap 'rm -rf "$tmp"' EXIT INT TERM HUP

say "Downloading model-buddy v${version} (${os}/${arch})..."
curl -fsSL -o "$tmp/$archive" "$base/$archive" || die "download failed: $base/$archive"
curl -fsSL -o "$tmp/checksums.txt" "$base/checksums.txt" || die "download failed: $base/checksums.txt"

# Verify SHA-256.
expected="$(awk -v f="$archive" '{ n = $2; sub(/^\*/, "", n); if (n == f) { print $1; exit } }' "$tmp/checksums.txt")"
[ -n "$expected" ] || die "no checksum entry for $archive in checksums.txt"
if command -v sha256sum >/dev/null 2>&1; then
  actual="$(sha256sum "$tmp/$archive" | awk '{print $1}')"
elif command -v shasum >/dev/null 2>&1; then
  actual="$(shasum -a 256 "$tmp/$archive" | awk '{print $1}')"
else
  die "need sha256sum or shasum to verify the download"
fi
[ "$expected" = "$actual" ] || die "checksum mismatch for $archive (expected $expected, got $actual)"

tar -xzf "$tmp/$archive" -C "$tmp" model-buddy || die "archive does not contain model-buddy"
[ -f "$tmp/model-buddy" ] || die "archive does not contain model-buddy"

# Choose the install directory.
if [ -n "${INSTALL_DIR:-}" ]; then
  dir="$INSTALL_DIR"
elif [ -d /usr/local/bin ] && [ -w /usr/local/bin ]; then
  dir=/usr/local/bin
else
  dir="$HOME/.local/bin"
fi
mkdir -p "$dir" || die "cannot create $dir"
[ -w "$dir" ] || die "$dir is not writable (set INSTALL_DIR to another location)"

# Stage next to the destination, then rename atomically.
staged="$dir/.model-buddy.install.$$"
cp "$tmp/model-buddy" "$staged" || die "cannot write to $dir"
chmod 0755 "$staged"
mv -f "$staged" "$dir/model-buddy" || { rm -f "$staged"; die "cannot install to $dir/model-buddy"; }

say "Installed model-buddy v${version} to $dir/model-buddy"
case ":$PATH:" in
  *":$dir:"*) ;;
  *) say "Note: $dir is not on your PATH. Add it, e.g.:  export PATH=\"$dir:\$PATH\"" ;;
esac
say "Run 'model-buddy ui' to get started, and 'model-buddy update' to upgrade later."
