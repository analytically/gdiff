#!/bin/sh
set -eu

REPO="analytically/gdiff"
INSTALL_DIR="${GDIFF_INSTALL_DIR:-$HOME/.local/bin}"
VERSION="${GDIFF_VERSION:-${1:-}}"

need() {
	if ! command -v "$1" >/dev/null 2>&1; then
		echo "gdiff installer: required command not found: $1" >&2
		exit 1
	fi
}

need curl
need tar

os="$(uname -s | tr '[:upper:]' '[:lower:]')"
case "$os" in
	linux|darwin) ;;
	*)
		echo "gdiff installer: unsupported OS: $os (supported: linux, darwin)" >&2
		exit 1
		;;
esac

arch="$(uname -m)"
case "$arch" in
	x86_64|amd64) arch="amd64" ;;
	arm64|aarch64) arch="arm64" ;;
	*)
		echo "gdiff installer: unsupported architecture: $arch (supported: amd64, arm64)" >&2
		exit 1
		;;
esac

if [ -z "$VERSION" ]; then
	VERSION="$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" | sed -n 's/.*"tag_name":[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
	if [ -z "$VERSION" ]; then
		echo "gdiff installer: could not determine latest release tag" >&2
		exit 1
	fi
fi

case "$VERSION" in
	v*) ;;
	*) VERSION="v${VERSION}" ;;
esac

archive="gdiff_${VERSION}_${os}_${arch}.tar.gz"
base_url="https://github.com/${REPO}/releases/download/${VERSION}"

tmpdir="$(mktemp -d)"
trap 'rm -rf "$tmpdir"' EXIT INT TERM

echo "Downloading ${archive}..."
curl -fsSL "${base_url}/${archive}" -o "${tmpdir}/${archive}"
curl -fsSL "${base_url}/SHA256SUMS.txt" -o "${tmpdir}/SHA256SUMS.txt"

expected="$(awk -v file="$archive" '$2 == file || $2 == "*"file { print $1; exit }' "${tmpdir}/SHA256SUMS.txt")"
if [ -z "$expected" ]; then
	echo "gdiff installer: checksum entry for ${archive} not found in SHA256SUMS.txt" >&2
	exit 1
fi

if command -v sha256sum >/dev/null 2>&1; then
	actual="$(sha256sum "${tmpdir}/${archive}" | awk '{ print $1 }')"
elif command -v shasum >/dev/null 2>&1; then
	actual="$(shasum -a 256 "${tmpdir}/${archive}" | awk '{ print $1 }')"
else
	echo "gdiff installer: sha256sum or shasum is required to verify the download" >&2
	exit 1
fi

if [ "$actual" != "$expected" ]; then
	echo "gdiff installer: checksum mismatch for ${archive}" >&2
	echo "  expected: ${expected}" >&2
	echo "  actual:   ${actual}" >&2
	exit 1
fi

tar -xzf "${tmpdir}/${archive}" -C "$tmpdir"
mkdir -p "$INSTALL_DIR"
install -m 0755 "${tmpdir}/gdiff" "${INSTALL_DIR}/gdiff"
if [ -f "${tmpdir}/gdiff-difft" ]; then
	install -m 0755 "${tmpdir}/gdiff-difft" "${INSTALL_DIR}/gdiff-difft"
fi

echo "Installed $("${INSTALL_DIR}/gdiff" --version) to ${INSTALL_DIR}/gdiff"
case ":${PATH}:" in
	*":${INSTALL_DIR}:"*) ;;
	*)
		echo "Note: add ${INSTALL_DIR} to your PATH to run 'gdiff' directly."
		;;
esac
