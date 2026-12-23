#!/bin/sh
# Installs the mia CLI from GitHub Releases. No root or Go toolchain needed.
#
#   curl -fsSL https://raw.githubusercontent.com/henriquemanduca/mia/main/install.sh | sh
#
# Environment variables:
#   MIA_VERSION   release tag to install, e.g. v0.1.0 (default: latest release)
#   INSTALL_DIR   target directory (default: ~/.local/bin)
#   MIA_BASE_URL  releases URL, for mirrors (default: the GitHub repository)
set -eu

err() {
  echo "mia install: $*" >&2
  exit 1
}

has() {
  command -v "$1" >/dev/null 2>&1
}

fetch() {
  if has curl; then
    curl -fsSL -o "$2" "$1"
  else
    wget -qO "$2" "$1"
  fi
}

# Everything runs from main, called on the last line, so a truncated download
# of this script executes nothing.
main() {
  base="${MIA_BASE_URL:-https://github.com/henriquemanduca/mia/releases}"
  version="${MIA_VERSION:-latest}"
  dir="${INSTALL_DIR:-${HOME:?HOME is not set}/.local/bin}"

  os=$(uname -s)
  [ "$os" = Linux ] || err "unsupported system: $os (only Linux is supported)"

  arch=$(uname -m)
  case "$arch" in
    x86_64 | amd64) arch=amd64 ;;
    aarch64 | arm64) arch=arm64 ;;
    *) err "unsupported architecture: $arch (only amd64 and arm64 are supported)" ;;
  esac

  has curl || has wget || err "curl or wget is required"
  for cmd in tar gzip sha256sum mktemp; do
    has "$cmd" || err "$cmd is required"
  done

  if [ "$version" = latest ]; then
    url="$base/latest/download"
  else
    url="$base/download/$version"
  fi

  file="mia_linux_$arch.tar.gz"
  tmp=$(mktemp -d)
  new=
  trap 'rm -rf "$tmp"; [ -z "$new" ] || rm -f "$new"' EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM

  echo "Downloading mia ($version, linux/$arch)..."
  fetch "$url/$file" "$tmp/$file" || err "could not download $url/$file"
  fetch "$url/checksums.txt" "$tmp/checksums.txt" || err "could not download $url/checksums.txt"

  grep "  $file\$" "$tmp/checksums.txt" >"$tmp/sum" || err "no checksum published for $file"
  (cd "$tmp" && sha256sum -c sum >/dev/null 2>&1) || err "checksum mismatch for $file; nothing was installed"

  tar -xzf "$tmp/$file" -C "$tmp" mia
  chmod 755 "$tmp/mia"
  "$tmp/mia" version >/dev/null || err "the downloaded binary does not run on this system"

  # Copy next to the target, then rename: replaces a running mia safely.
  mkdir -p "$dir" || err "cannot create $dir"
  new="$dir/.mia.new.$$"
  cp "$tmp/mia" "$new" || err "cannot write to $dir (set INSTALL_DIR to another directory)"
  mv -f "$new" "$dir/mia"
  new=

  echo "Installed to $dir/mia"
  "$dir/mia" version

  case ":$PATH:" in
    *":$dir:"*) ;;
    *)
      echo
      echo "$dir is not in your PATH. Add this line to your shell profile:"
      echo "  export PATH=\"$dir:\$PATH\""
      ;;
  esac
}

main "$@"
