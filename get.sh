#!/usr/bin/env bash
# One-line install: downloads the source with git into ~/HomeServerManager (or updates it) and runs install.sh.
#
#   curl -fsSL https://raw.githubusercontent.com/DaraSamii/HomeServerManager/main/get.sh | bash
#   curl -fsSL https://raw.githubusercontent.com/DaraSamii/HomeServerManager/main/get.sh | bash -s -- --users dara,parsa
#
# Any options go on to install.sh (see ./install.sh --help).
set -euo pipefail

REPO=https://github.com/DaraSamii/HomeServerManager.git
DIR=${HSM_DIR:-$HOME/HomeServerManager}

die() { printf 'error: %s\n' "$*" >&2; exit 1; }

# All in one function, so bash has read the whole script before it runs anything that might read stdin (curl | bash).
main() {
	[ "$(id -u)" -ne 0 ] || die "run this as your normal user (with sudo rights), not as root: it builds as you and calls sudo itself"
	if ! command -v git >/dev/null; then
		echo "==> Installing git (sudo may ask for your password)"
		if command -v apt-get >/dev/null; then
			{ sudo apt-get update -q && sudo env DEBIAN_FRONTEND=noninteractive apt-get install -y -q git; } || die "could not install git"
		elif command -v dnf >/dev/null; then
			sudo dnf install -y git || die "could not install git"
		else
			die "git is missing; install it and run this again"
		fi
	fi

	if [ -d "$DIR/.git" ]; then
		echo "==> Updating the source in $DIR"
		git -C "$DIR" pull --ff-only
	elif [ -e "$DIR" ]; then
		die "$DIR exists but is not a git clone; move it away, or set HSM_DIR to another folder"
	else
		echo "==> Downloading the source into $DIR"
		git clone -q "$REPO" "$DIR"
	fi
	exec "$DIR/install.sh" "$@"
}
main "$@"
