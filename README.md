# HomeServerManager

A web dashboard for a Linux home server. You install it on the server and open it from any computer on your home network. It shows system stats, a file manager, a process monitor, a terminal and settings. It runs as your own Linux user, so it sees only your files and can do only what you can do.

![Dashboard](docs/screenshots/02-dashboard.png)

## What it does

- **Dashboard:** live cards for CPU, memory, power and battery, sensors grouped by device, storage, network interfaces and top processes, plus history charts. The history lives in memory, so it starts empty after every restart.
- **Files:** a file manager for your home folder, with trash, rename, copy and move, upload and download, quick look, previews for photos, PDFs (page 1) and videos, a copy-path button and a text editor (find and replace, keeps CRLF line endings, warns when the file changed on disk).
- **Processes:** a live table with search, tree view, sortable columns, signals and nice.
- **Terminal:** a full shell as your user, in the browser (xterm.js 6.0.0, vendored under MIT in `web/static/vendor`).
- **Settings:** appearance, dashboard, files and terminal options, stored in your browser.

Everything sits behind a sign-in page with an app password. On the network it is served over HTTPS with a certificate the server makes for itself.

## Install

On the server, as the user whose files the dashboard should show (not root):

```sh
git clone https://github.com/DaraSamii/HomeServerManager
cd HomeServerManager
./install.sh
```

You need Linux with systemd, Go 1.21 or newer (`sudo apt install golang-go` on Debian/Ubuntu, `sudo dnf install golang` on Fedora) and git. The script:

1. builds the program into `~/.local/bin/homeservermanager` (Go downloads the exact toolchain it needs the first time),
2. asks you to choose an app password (at least 8 characters; this is not your Linux password),
3. starts a systemd user service on port 8787, or the next free port, and turns on lingering so it starts at boot,
4. opens the port in firewalld or ufw if one is running (it asks for sudo),
5. prints the addresses to open and the certificate fingerprint:

```
==> HomeServerManager is running for alice on port 8787. Open one of these on a computer in the same network:
    https://192.168.1.20:8787
    https://myserver.local:8787   (if the computer resolves .local names)
```

Copy an address into the browser on your PC. The browser warns that the certificate is not trusted, because the server signed it itself. Open the certificate details, check that its SHA-256 fingerprint matches the one the script printed, then accept and sign in with your app password.

### Options and upkeep

| Task | Command |
|---|---|
| Pick a port | `./install.sh --port 8790` |
| Update | `git pull && ./install.sh` (keeps your port and password) |
| Remove | `./install.sh --uninstall` (keeps `~/.config/homeservermanager`; delete it to remove the password and certificate) |
| See logs | `journalctl --user -u homeservermanager` |
| Restart | `systemctl --user restart homeservermanager` |
| Change a forgotten password | `homeservermanager passwd`, then restart |
| New certificate (e.g. the server got a new IP) | delete `cert.pem` and `key.pem` in `~/.config/homeservermanager`, then restart |

**More than one person:** each Linux user clones the repo and runs `./install.sh` in their own account. The second one gets the next free port (8788, ...). Each instance has its own password and sees only that user's files.

**Optional tools:** install `ffmpeg` for video previews and `pdftoppm` (poppler-utils) for PDF previews. Without them those files keep their icons.

## Screenshots

These were taken with a throwaway demo home folder and only demo processes.

| | |
|---|---|
| ![Sign in](docs/screenshots/01-sign-in.png) Sign in | ![Files](docs/screenshots/03-files.png) Files |
| ![Photo preview](docs/screenshots/04-photo-preview.png) Photo preview | ![PDF preview](docs/screenshots/05-pdf-preview.png) PDF preview |
| ![Text editor](docs/screenshots/06-editor.png) Text editor | ![Terminal](docs/screenshots/07-terminal.png) Terminal |
| ![Processes](docs/screenshots/08-processes.png) Processes | ![Settings](docs/screenshots/09-settings.png) Settings |

## Security

- Anyone with the app password gets a shell as your user. Pick a strong one.
- Only use it on a network you trust. It is not built to face the internet; do not forward the port on your router.
- Sign-in tries are rate limited: 5 per client address and 20 in all per 15 minutes. You stay signed in until you close the browser or log out, for 7 days at most. Sessions live in memory, so a restart signs everyone out.
- The server answers only requests whose Host header is one of its own names or addresses, which blocks DNS rebinding.
- Bound to loopback (`127.0.0.1`), it serves plain HTTP for local development; on any other address it serves HTTPS (TLS 1.2 or newer).

## Development

The UI is plain HTML/CSS/JS in `web/static`, embedded in the binary with `go:embed`, so rebuild after every change there.

```sh
make test                      # go vet, go test and the JS tests (needs node)
./bin/homeservermanager passwd # once, if you have no password yet
make run                       # serves http://127.0.0.1:18787
```

Use `XDG_CONFIG_HOME=/some/tmp/dir` on both commands to keep the dev password apart from an installed one. [`PLAN.md`](PLAN.md) holds the goals, architecture, security model, milestones and open questions.

## What is not checked yet

- **Tested on:** Fedora 44 (x86_64) with Chrome and Brave. Not tested: Debian, Ubuntu, arm64, Firefox, Safari or phones. The screenshots come from headless Brave.
- **install.sh** was tested with a fake home folder and stand-ins for `systemctl`, `loginctl` and `firewall-cmd`, not with real systemd or on Debian/Ubuntu.
- **No outside review:** the security design (one instance per Linux user, an app password, a self-signed certificate) has not been reviewed by anyone outside the project.
- Browsers do not separate cookies by port. Another HTTPS service on the same host could receive the session cookie or send same-site requests.
- Tailscale addresses (100.64.0.0/10) are refused; only loopback, private LAN and link-local addresses may connect.
- The certificate's names and addresses are fixed when it is made. After a change, make a new one (see the table above).
- Uploads are limited only by free disk space.
- Saving a file writes a temporary file and renames it, which breaks hard links and drops extended attributes. A file with mixed line endings is saved with CRLF everywhere.
- The text editor refuses files over 4 MiB and binary files, cannot save through a symbolic link, and opens non-UTF-8 files read-only.
- The trash layout (`~/.local/share/Trash`) was written from memory and not checked against the freedesktop.org trash specification. The keyboard shortcuts were chosen to feel like Dolphin's and were not checked against KDE's.
- Sensor groups (CPU, Storage, Wi-Fi, Board) are matched by common Linux driver names and were seen on one laptop only. Battery energy and health read `energy_*` files only; batteries that report `charge_*` show no Wh. The sensor tooltips were written from memory, not from driver documentation.
- The Content-Security-Policy allows inline styles (`style-src 'unsafe-inline'`), which xterm.js needs.
- Browser details in code comments (right-click event values, which shortcuts the browser keeps, which video formats play) were seen in Chrome only.
- Library facts in `PLAN.md` are written from memory; the plan lists each with the milestone where it gets checked. The CasaOS comparison in `PLAN.md` section 1b comes from CasaOS's public README, OpenAPI files and route file names, not its source code.
- The project makes no claim to follow any standard or specification.
- The plan, code, tests, install script and screenshots were made by an AI assistant (Claude), which also ran the manual browser checks.

## License

GPL-3.0, see [`LICENSE`](LICENSE).
