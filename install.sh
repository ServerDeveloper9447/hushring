#!/usr/bin/env bash
set -euo pipefail

BASE_URL="https://github.com/ServerDeveloper9447/hushring/releases/latest/download"
TMPDIR_WORK=""

cleanup() {
	case "${TMPDIR_WORK:-}" in
	"" | /) ;;
	*) rm -rf -- "$TMPDIR_WORK" ;;
	esac
}
trap cleanup EXIT

require_home() {
	if [ -z "${HOME:-}" ] || [ "$HOME" = "/" ]; then
		echo "error: HOME is unset or '/'; refusing to resolve user paths" >&2
		exit 1
	fi
	HOME="${HOME%/}"
}

resolve_data_home() {
	local dh="${XDG_DATA_HOME:-${HOME}/.local/share}"
	dh="${dh%/}"
	if [ -z "$dh" ] || [ "$dh" = "/" ]; then
		echo "error: invalid XDG_DATA_HOME; refusing to modify /" >&2
		exit 1
	fi
	printf '%s\n' "$dh"
}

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
	if [ "$1" = "uninstall" ]; then
		echo "Opening Windows Installed Apps settings..."
		if command -v cmd.exe >/dev/null 2>&1; then
			cmd.exe //c start "" "ms-settings:appsfeatures"
		else
			echo "Uninstall HushRing from Windows Settings -> Apps -> Installed apps."
		fi
		exit 0
	fi

	need_cmd curl
	local raw_arch="${PROCESSOR_ARCHITEW6432:-${PROCESSOR_ARCHITECTURE:-$(uname -m)}}"
	local arch
	arch="$(detect_arch "$raw_arch")"

	local file="HushRing-Setup-windows-${arch}.exe"
	local base="${TMPDIR:-/tmp}"
	base="${base%/}"
	local out="${base:-/tmp}/${file}"
	TMPDIR_WORK="$(mktemp -d)"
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

uninstall_linux() {
	require_home
	local install_dir="${HOME}/.local/bin"
	local data_home
	data_home="$(resolve_data_home)"

	local removed=0
	for bin in "${install_dir}/hushring" "${install_dir}/hushring-gui"; do
		if [ -e "$bin" ] || [ -L "$bin" ]; then
			rm -f -- "$bin"
			echo "Removed $bin"
			removed=1
		fi
	done

	local desktop="${data_home}/applications/hushring.desktop"
	if [ -e "$desktop" ] || [ -L "$desktop" ]; then
		rm -f -- "$desktop"
		echo "Removed $desktop"
		removed=1
		if command -v update-desktop-database >/dev/null 2>&1; then
			update-desktop-database "${data_home}/applications" >/dev/null 2>&1 || true
		fi
	fi

	for doc in LICENSE THIRD_PARTY_NOTICES.txt; do
		local doc_path="${data_home}/hushring/${doc}"
		if [ -e "$doc_path" ] || [ -L "$doc_path" ]; then
			rm -f -- "$doc_path"
			echo "Removed $doc_path"
			removed=1
		fi
	done

	local cfg_home="${XDG_CONFIG_HOME:-${HOME}/.config}"
	cfg_home="${cfg_home%/}"
	if [ "$removed" -eq 0 ]; then
		echo "HushRing is not installed in ${install_dir}."
	else
		echo "Done. Vaults and config were kept in ${data_home}/hushring and ${cfg_home}/hushring."
	fi
}

install_linux() {
	need_cmd curl
	require_home
	local install_dir="${HOME}/.local/bin"
	local data_home
	data_home="$(resolve_data_home)"
	local want_gui="$1"
	local arch
	arch="$(detect_arch)"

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

	for doc in LICENSE THIRD_PARTY_NOTICES.txt; do
		curl -fsSL "${BASE_URL}/${doc}" -o "${TMPDIR_WORK}/${doc}"
		verify_checksum "$sums" "$doc" "${TMPDIR_WORK}/${doc}"
	done

	mkdir -p "$install_dir" "${data_home}/hushring"
	install -m 0755 "${TMPDIR_WORK}/${cli_asset}" "${install_dir}/hushring"
	echo "Installed CLI to ${install_dir}/hushring"

	if [ "$want_gui" = "yes" ]; then
		install -m 0755 "${TMPDIR_WORK}/${gui_asset}" "${install_dir}/hushring-gui"
		echo "Installed GUI to ${install_dir}/hushring-gui"
	fi

	for doc in LICENSE THIRD_PARTY_NOTICES.txt; do
		install -m 0644 "${TMPDIR_WORK}/${doc}" "${data_home}/hushring/${doc}"
	done
	echo "Installed license files to ${data_home}/hushring/"

	case ":${PATH}:" in
	*":${install_dir}:"*) ;;
	*)
		add_to_path_rc
		export PATH="${install_dir}:${PATH}"
		;;
	esac

	if [ "$want_gui" = "yes" ]; then
		"${install_dir}/hushring" register-gui
	fi

	echo "Done."
}

mode="install"
want_gui=""
for arg in "$@"; do
	case "$arg" in
	--gui) want_gui="yes" ;;
	--no-gui) want_gui="no" ;;
	--uninstall) mode="uninstall" ;;
	*)
		echo "error: unknown option: $arg (use --gui, --no-gui, or --uninstall)" >&2
		exit 1
		;;
	esac
done

if [ "$mode" = "uninstall" ] && [ -n "$want_gui" ]; then
	echo "error: --uninstall cannot be combined with --gui or --no-gui" >&2
	exit 1
fi

case "$(uname -s)" in
Linux)
	if [ "$mode" = "uninstall" ]; then
		uninstall_linux
	else
		install_linux "$want_gui"
	fi
	;;
MINGW* | MSYS* | CYGWIN*)
	install_windows "$mode"
	;;
*)
	echo "error: unsupported OS: $(uname -s)" >&2
	exit 1
	;;
esac
