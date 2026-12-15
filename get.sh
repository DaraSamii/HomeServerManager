#!/usr/bin/env bash
# One-line install: clone the source into ~/HomeServerManager (or update it), then run install.sh.
#
#   curl -fsSL https://raw.githubusercontent.com/DaraSamii/HomeServerManager/main/get.sh | bash
#
# Options after "bash -s --" go to install.sh, e.g. bash -s -- --port 8790.
set -euo pipefail

REPO=https://github.com/DaraSamii/HomeServerManager.git
DIR=${HSM_DIR:-$HOME/HomeServerManager}

die() { printf 'error: %s\n' "$*" >&2; exit 1; }

# All in one function, so bash has read the whole script before it runs anything that might read stdin (curl | bash).
main() {
	[ "$(id -u)" -ne 0 ] || die "do not run as root: run as your normal user with sudo rights"
	if ! command -v git >/dev/null; then
		echo "==> Installing git"
		if command -v apt-get >/dev/null; then
			{ sudo apt-get update -q && sudo env DEBIAN_FRONTEND=noninteractive apt-get install -y -q git; } || die "could not install git"
		elif command -v dnf >/dev/null; then
			sudo dnf install -y git || die "could not install git"
		else
			die "git not found. Install it, then run again."
		fi
	fi

	if [ -d "$DIR/.git" ]; then
		echo "==> Updating $DIR"
		git -C "$DIR" pull --ff-only
	elif [ -e "$DIR" ]; then
		die "$DIR exists and is not a git clone. Move it, or set HSM_DIR."
	else
		echo "==> Downloading into $DIR"
		git clone -q "$REPO" "$DIR"
	fi
	exec "$DIR/install.sh" "$@"
}
main "$@"
