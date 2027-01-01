#!/bin/sh
# envy installer for Linux and macOS. No Go toolchain needed.
#
#   curl -fsSL https://raw.githubusercontent.com/whoshnri/envy/main/install.sh | sh
#   curl -fsSL https://raw.githubusercontent.com/whoshnri/envy/main/install.sh | sh -s -- --project
#
# Installs three things (each can be skipped):
#   binary  prebuilt envy from the GitHub release, checksum-verified
#   skill   SKILL.md into ~/.claude/skills/envy (or ./.claude/skills/envy with --project)
#   guard   Claude Code hook + deny rules via `envy guard install`
#
# Options:
#   --version vX.Y.Z   release to install (default: latest)
#   --bin-dir DIR      where to put the binary (default: ~/.local/bin, or $ENVY_BIN_DIR)
#   --project          install skill and guard into ./.claude instead of ~/.claude
#   --no-skill         don't install the skill
#   --no-guard         don't install the guard
set -eu

REPO="whoshnri/envy"
VERSION="${ENVY_VERSION:-latest}"
BIN_DIR="${ENVY_BIN_DIR:-$HOME/.local/bin}"
PROJECT=0
SKILL=1
GUARD=1

say() { printf '%s\n' "envy-install: $*"; }
die() { printf '%s\n' "envy-install: error: $*" >&2; exit 1; }

while [ $# -gt 0 ]; do
  case "$1" in
    --version) [ $# -ge 2 ] || die "--version needs a value"; VERSION="$2"; shift 2 ;;
    --bin-dir) [ $# -ge 2 ] || die "--bin-dir needs a value"; BIN_DIR="$2"; shift 2 ;;
    --project) PROJECT=1; shift ;;
    --no-skill) SKILL=0; shift ;;
    --no-guard) GUARD=0; shift ;;
    -h|--help) sed -n '2,19p' "$0" 2>/dev/null || true; exit 0 ;;
    *) die "unknown option: $1" ;;
  esac
done

case "$(uname -s)" in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) die "unsupported OS $(uname -s); on Windows use install.ps1" ;;
esac
case "$(uname -m)" in
  x86_64|amd64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) die "unsupported CPU $(uname -m)" ;;
esac

if [ "$VERSION" = latest ]; then
  base="https://github.com/$REPO/releases/latest/download"
else
  case "$VERSION" in v*) ;; *) VERSION="v$VERSION" ;; esac
  base="https://github.com/$REPO/releases/download/cli/$VERSION"
fi
base="${ENVY_BASE_URL:-$base}" # mirrors and testing

if command -v curl >/dev/null 2>&1; then
  fetch() { curl -fsSL --retry 3 -o "$2" "$1"; }
elif command -v wget >/dev/null 2>&1; then
  fetch() { wget -q -O "$2" "$1"; }
else
  die "need curl or wget"
fi

if command -v sha256sum >/dev/null 2>&1; then
  sha256() { sha256sum "$1" | cut -d' ' -f1; }
elif command -v shasum >/dev/null 2>&1; then
  sha256() { shasum -a 256 "$1" | cut -d' ' -f1; }
else
  die "need sha256sum or shasum to verify the download"
fi

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT INT TERM

verify() { # verify FILE ASSET_NAME
  want="$(awk -v f="$2" '$2 == f || $2 == "*"f {print $1}' "$tmp/checksums.txt")"
  [ -n "$want" ] || die "no checksum listed for $2"
  [ "$(sha256 "$1")" = "$want" ] || die "checksum mismatch for $2; refusing to install"
}

asset="envy_${os}_${arch}.tar.gz"
say "downloading $asset ($VERSION)"
fetch "$base/checksums.txt" "$tmp/checksums.txt" || die "could not download checksums.txt from $base"
fetch "$base/$asset" "$tmp/$asset" || die "could not download $asset"
verify "$tmp/$asset" "$asset"

mkdir -p "$tmp/x" "$BIN_DIR"
tar -xzf "$tmp/$asset" -C "$tmp/x" envy
install -m 0755 "$tmp/x/envy" "$BIN_DIR/envy.new"
mv -f "$BIN_DIR/envy.new" "$BIN_DIR/envy"
envy_bin="$BIN_DIR/envy"
say "installed $("$envy_bin" version) to $envy_bin"

if [ "$PROJECT" = 1 ]; then claude_dir=".claude"; else claude_dir="$HOME/.claude"; fi

if [ "$SKILL" = 1 ]; then
  fetch "$base/SKILL.md" "$tmp/SKILL.md" || die "could not download SKILL.md"
  verify "$tmp/SKILL.md" "SKILL.md"
  mkdir -p "$claude_dir/skills/envy"
  cp "$tmp/SKILL.md" "$claude_dir/skills/envy/SKILL.md"
  say "installed skill to $claude_dir/skills/envy/SKILL.md"
fi

if [ "$GUARD" = 1 ]; then
  if [ "$PROJECT" = 1 ]; then
    "$envy_bin" guard install --project
  else
    "$envy_bin" guard install
  fi
fi

case ":$PATH:" in
  *":$BIN_DIR:"*) ;;
  *) say "note: $BIN_DIR is not on your PATH. Add this to your shell profile:"
     say "  export PATH=\"\$PATH:$BIN_DIR\"" ;;
esac
say "done"
