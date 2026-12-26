#!/usr/bin/env bash
set -euo pipefail

BASE_URL="https://github.com/ServerDeveloper9447/hushring/releases/latest/download"
INSTALL_DIR="${HOME}/.local/bin"
TMPDIR_WORK=""

need_cmd() {
	if ! command -v "$1" >/dev/null 2>&1; then
		echo "error: '$1' is required but not installed" >&2
		exit 1
	fi
}

verify_checksum() {
	sums_file="$1"
	target_name="$2"
	target_path="$3"
	if ! command -v sha256sum >/dev/null 2>&1; then
		echo "warning: sha256sum not found, skipping checksum verification for $target_name" >&2
		return 0
	fi
	expected="$(awk -v f="$target_name" '$2 == f { print $1 }' "$sums_file")"
	if [ -z "$expected" ]; then
		echo "error: checksum for $target_name not found in SHA256SUMS.txt" >&2
		exit 1
	fi
	actual="$(sha256sum "$target_path" | awk '{ print $1 }')"
	if [ "$expected" != "$actual" ]; then
		echo "error: checksum mismatch for $target_name" >&2
		exit 1
	fi
}

detect_arch() {
	local raw="${1:-$(uname -m)}"
	case "$raw" in
	x86_64 | amd64 | AMD64)
		echo "amd64"
		;;
	aarch64 | arm64 | ARM64)
		echo "arm64"
		;;
	*)
		echo "error: unsupported architecture: $raw" >&2
		exit 1
		;;
	esac
}

add_to_path_rc() {
	rc=""
	case "${SHELL:-}" in
	*/zsh) rc="${HOME}/.zshrc" ;;
	*/bash) rc="${HOME}/.bashrc" ;;
	*)
		if [ -f "${HOME}/.profile" ]; then
			rc="${HOME}/.profile"
		fi
		;;
	esac
	if [ -z "$rc" ]; then
		echo "Add this to your shell config to put hushring on PATH:"
		echo "  export PATH=\"\$HOME/.local/bin:\$PATH\""
		return 0
	fi
	if [ -f "$rc" ] && grep -Eq '^[[:space:]]*[^#].*\.local/bin' "$rc"; then
		return 0
	fi
	printf '\nexport PATH="$HOME/.local/bin:$PATH"\n' >>"$rc"
	echo "Added ~/.local/bin to PATH in $rc (restart your shell or run: source $rc)"
}

install_windows() {
    raw_arch="${PROCESSOR_ARCHITEW6432:-${PROCESSOR_ARCHITECTURE:-$(uname -m)}}"
	arch="$(detect_arch "$raw_arch")"

	local file="HushRing-Setup-windows-${arch}.exe"
	local out="${TMPDIR:-/tmp}/${file}"
	TMPDIR_WORK="$(mktemp -d)"
	trap 'rm -rf "$TMPDIR_WORK"' EXIT
	local sums="${TMPDIR_WORK}/SHA256SUMS.txt"

	echo "Downloading $file..."
	curl -fsSL "${BASE_URL}/SHA256SUMS.txt" -o "$sums"
	curl -fsSL "${BASE_URL}/${file}" -o "$out"
	verify_checksum "$sums" "$file" "$out"

	win_path="$out"
	if command -v cygpath >/dev/null 2>&1; then
		win_path="$(cygpath -w "$out")"
	fi

	echo "Launching installer..."
	if command -v cmd.exe >/dev/null 2>&1; then
		cmd.exe //c start "" "$win_path"
	else
		"$out" &
	fi
	exit 0
}

install_linux() {
	arch="$(detect_arch)"

    want_gui=""
	for arg in "$@"; do
		case "$arg" in
		--gui) want_gui="yes" ;;
		--no-gui) want_gui="no" ;;
		*)
			echo "error: unknown option: $arg (use --gui or --no-gui)" >&2
			exit 1
			;;
		esac
	done

	if [ -z "$want_gui" ]; then
		if [ -r /dev/tty ] && [ -w /dev/tty ] && ( : >/dev/tty ) 2>/dev/null; then
			printf "Install HushRing GUI as well? [y/N]: " >/dev/tty
			read -r ans </dev/tty || ans=""
			case "$(printf '%s' "$ans" | tr '[:upper:]' '[:lower:]')" in
			y | yes) want_gui="yes" ;;
			*) want_gui="no" ;;
			esac
		else
			want_gui="no"
		fi
	fi

	TMPDIR_WORK="$(mktemp -d)"
	trap 'rm -rf "$TMPDIR_WORK"' EXIT

	sums="${TMPDIR_WORK}/SHA256SUMS.txt"
	curl -fsSL "${BASE_URL}/SHA256SUMS.txt" -o "$sums"

	cli_asset="hushring-linux-${arch}"
	echo "Downloading $cli_asset..."
	curl -fsSL "${BASE_URL}/${cli_asset}" -o "${TMPDIR_WORK}/${cli_asset}"
	verify_checksum "$sums" "$cli_asset" "${TMPDIR_WORK}/${cli_asset}"

	gui_asset="hushring-gui-linux-${arch}"
	if [ "$want_gui" = "yes" ]; then
		echo "Downloading $gui_asset..."
		curl -fsSL "${BASE_URL}/${gui_asset}" -o "${TMPDIR_WORK}/${gui_asset}"
		verify_checksum "$sums" "$gui_asset" "${TMPDIR_WORK}/${gui_asset}"
	fi

	mkdir -p "$INSTALL_DIR"
	install -m 0755 "${TMPDIR_WORK}/${cli_asset}" "${INSTALL_DIR}/hushring"
	echo "Installed CLI to ${INSTALL_DIR}/hushring"

	if [ "$want_gui" = "yes" ]; then
		install -m 0755 "${TMPDIR_WORK}/${gui_asset}" "${INSTALL_DIR}/hushring-gui"
		echo "Installed GUI to ${INSTALL_DIR}/hushring-gui"
	fi

	case ":${PATH}:" in
	*":${INSTALL_DIR}:"*) ;;
	*)
		add_to_path_rc
		export PATH="${INSTALL_DIR}:${PATH}"
		;;
	esac

	if [ "$want_gui" = "yes" ]; then
		"${INSTALL_DIR}/hushring" register-gui
	fi

	echo "Done."
}

need_cmd curl

case "$(uname -s)" in
Linux)
	install_linux "$@"
	;;
MINGW* | MSYS* | CYGWIN*)
	install_windows
	;;
*)
	echo "error: unsupported OS: $(uname -s)" >&2
	exit 1
	;;
esac
