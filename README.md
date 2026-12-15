# HomeServerManager

A web dashboard for a Linux home server. You install it on the server and open it from any computer on your home network. It shows system stats, a file manager, a process monitor, a terminal and settings. You sign in with your Linux user name and password, and the files and terminal then run as that Linux user, so each person sees only their own files and can do only what they could do over SSH.

![Dashboard](docs/screenshots/02-dashboard.png)

## What it does

- **Dashboard:** live cards for CPU, memory, power and battery, sensors grouped by device, storage, network interfaces and top processes, plus history charts. The history lives in memory, so it starts empty after every restart.
- **Files:** a file manager for your home folder, with trash, rename, copy and move, upload and download, quick look, previews for photos, PDFs (page 1) and videos, a copy-path button and a text editor (find and replace, keeps CRLF line endings, warns when the file changed on disk).
- **Processes:** a live table with search, tree view, sortable columns, signals and nice.
- **Terminal:** a full shell as your user, in the browser (xterm.js 6.0.0, vendored under MIT in `web/static/vendor`).
- **Settings:** appearance, dashboard, files and terminal options, stored in your browser.

Everything sits behind a sign-in page that checks your Linux password through PAM. On the network it is served over HTTPS with a certificate the server makes for itself.

## Install

On the server, as a normal user who can use sudo, with one line:

```sh
curl -fsSL https://raw.githubusercontent.com/DaraSamii/HomeServerManager/main/get.sh | bash -s -- --users dara,parsa
```

Leave out `-s -- --users dara,parsa` to let only yourself sign in. `get.sh` installs git if it is missing, downloads the source into `~/HomeServerManager` (or updates it), and runs `install.sh` there. Read it first if you like: it is 40 lines. The same by hand:

```sh
git clone https://github.com/DaraSamii/HomeServerManager
cd HomeServerManager
./install.sh --users dara,parsa
```

You need Linux with systemd. If Go, gcc, curl, iproute or the PAM headers are missing, the script installs them with apt (Debian/Ubuntu) or dnf (Fedora) and sudo asks for your password. Go must be 1.21 or newer, so that it can download the exact Go version the project asks for (this needs internet on the first build).

The script:

1. builds the program as you (Go downloads the exact toolchain it needs the first time),
2. with sudo, installs it to `/usr/local/bin/homeservermanager`, with the `hsmctl` control script next to it,
3. writes the settings file `/etc/homeservermanager/homeservermanager.conf` (port, users, source folder) and `/etc/pam.d/homeservermanager`, which uses the same password checks as a normal login (`password-auth` on Fedora, `common-auth` on Debian/Ubuntu),
4. starts the `homeservermanager` system service in the background on port 8787, or the next free port, and enables it at boot,
5. opens the port in firewalld or ufw if one is running,
6. prints the addresses to open and the certificate fingerprint:

```
==> HomeServerManager is running on port 8787. These users can sign in: dara,parsa
==> Open one of these on a computer in the same network, and sign in with your Linux user name and password:
    https://192.168.1.20:8787
    https://myserver.local:8787   (if the computer resolves .local names)
The browser warns that the certificate is not trusted: the server made it itself. Before you accept, check
that the browser's SHA-256 fingerprint for it matches this one:
    12:7C:48:...:0B:0C   (yours differs)
```

Copy an address into the browser on your PC. The browser warns that the certificate is not trusted, because the server signed it itself. Open the certificate details, check that its SHA-256 fingerprint matches the one the script printed, then accept and sign in with your Linux user name and password.

**One address for everyone:** one copy runs as root and listens on one port. When a user signs in, it starts a helper process for that user that runs with that user's UID and groups; their files and terminal go through that helper. Only the users named in `--users` can sign in, and only normal accounts (UID 1000 and up).

### Control it with hsmctl

| Task | Command |
|---|---|
| Is it running, and at which addresses? | `hsmctl status` |
| Turn it off (and keep it off after a reboot) | `hsmctl stop` |
| Turn it back on | `hsmctl start` |
| Restart (open terminals close) | `hsmctl restart` |
| Move it to another port (moves the firewall rule too) | `hsmctl port 8790` |
| Who may sign in? | `hsmctl users` |
| Let another Linux user sign in, or stop one | `hsmctl users add parsa`, `hsmctl users remove parsa` |
| Show the settings | `hsmctl config` |
| Read the log, or follow it | `hsmctl logs`, `hsmctl logs -f` |
| Update to the newest version (keeps the port and the users) | `hsmctl update` (as your normal user) |
| Show the installed version | `hsmctl version` |
| Remove it | `hsmctl uninstall` (users' files are not touched) |
| New certificate (e.g. the server got a new IP) | `sudo rm /var/lib/homeservermanager/*.pem`, then `hsmctl restart` |

`hsmctl` uses sudo itself when you are not root. Port and user changes restart the service, which closes open terminals. The settings file holds `PORT`, `USERS` and `SRC` (the source folder `hsmctl update` pulls); if you edit it by hand (`sudoedit /etc/homeservermanager/homeservermanager.conf`), run `hsmctl restart` afterwards.

**Logs:** every sign-in, refused sign-in, sign-out, request (except the dashboard's and process table's polling), helper start and stop goes to `/var/log/homeservermanager/homeservermanager.log`, and also to the system journal (`journalctl -u homeservermanager`). logrotate rotates the file weekly and keeps 8 weeks.

```
login: refused "parsa" from 192.168.1.30: Authentication failure
login: parsa signed in from 192.168.1.30
worker for parsa started (pid 4242, uid 1001)
200 POST /api/files/mkdir user=parsa ip=192.168.1.30 1ms
```

**Upgrading from the per-user version** (one copy per user with an app password): run `./install.sh` again. It stops and removes your old user service and binary. The old app password in `~/.config/homeservermanager` is not used any more. Other users with an old copy remove theirs with `systemctl --user disable --now homeservermanager`.

**Optional tools:** install `ffmpeg` for video previews and `pdftoppm` (poppler-utils) for PDF previews. Without them those files keep their icons, and the install script prints a note.

```sh
sudo apt install ffmpeg poppler-utils    # Debian/Ubuntu
sudo dnf install ffmpeg-free poppler-utils    # Fedora (or ffmpeg from RPM Fusion)
```

### Nothing comes up in the browser

The install script ends only after the service answers on the server itself, so if it printed the addresses, the service runs. Check, in this order:

1. **The address:** it starts with `https://`, not `http://`, and has the port (`:8787`, or the one `hsmctl status` shows).
2. **The network:** the computer with the browser is on the same network as the server: not a guest Wi-Fi, not a VPN, not a phone on mobile data. Only private LAN addresses (192.168.x.x, 10.x.x.x, 172.16-31.x.x) may connect.
3. **The certificate warning** is expected: click Advanced, check the fingerprint, then continue.
4. **What the browser says** (Chrome's wording):
   - *Took too long to respond*: a firewall blocks the port. The script opens it only in firewalld or ufw. With another firewall (nftables, iptables, a router or Wi-Fi isolation), allow TCP on the port yourself.
   - *Refused to connect*: nothing listens at that address or port. Run `hsmctl status`.
   - *only the local network may use this server*: the browser's address is not a private LAN address (VPN).
   - *unknown host name*: open it by the IP address or the `.local` name the script printed. If the server's IP changed, make a new certificate (see the table above).
5. **On the server**, these show whether it listens and answers on the network address, and whether a firewall is active:

   ```sh
   hsmctl status
   sudo ss -tlnp 'sport = :8787'
   curl -sk https://192.168.1.20:8787/api/health; echo " exit=$?"
   sudo ufw status; sudo nft list ruleset | head -40
   hsmctl logs
   ```

6. **On the computer with the browser:** `curl -vk https://192.168.1.20:8787/api/health` (on Windows `curl.exe -vk ...`). If this works but the browser does not, the problem is in the browser; if it times out, the network or a firewall blocks it.

Use your own server's address and port in place of `192.168.1.20:8787`.

## Screenshots

These were taken with a throwaway demo home folder and only demo processes.

| | |
|---|---|
| ![Sign in](docs/screenshots/01-sign-in.png) Sign in | ![Files](docs/screenshots/03-files.png) Files |
| ![Photo preview](docs/screenshots/04-photo-preview.png) Photo preview | ![PDF preview](docs/screenshots/05-pdf-preview.png) PDF preview |
| ![Text editor](docs/screenshots/06-editor.png) Text editor | ![Terminal](docs/screenshots/07-terminal.png) Terminal |
| ![Processes](docs/screenshots/08-processes.png) Processes | ![Settings](docs/screenshots/09-settings.png) Settings |

## Security

- Anyone who knows the password of a user in `--users` gets a shell as that user, and with it sudo if that user has sudo rights. Use strong Linux passwords.
- Only use it on a network you trust. It is not built to face the internet; do not forward the port on your router.
- The main process runs as root, because it needs root to check passwords and to start a process as each user. It does not serve files or terminals itself; the per-user helper does that, with the user's own UID and groups.
- Sign-in tries are rate limited: 5 per client address and 20 in all per 15 minutes. The 20-in-all limit means any device on the network can keep everyone out of the web sign-in by sending wrong passwords. A user name that may not sign in gets the same answer as a wrong password, after 2 seconds (the delay Fedora's PAM adds after a wrong password; other systems may differ, which could show who is on the list).
- If the system's PAM uses faillock (it is off on the Fedora 44 test machine; some systems turn it on), too many wrong passwords here can lock the real Linux account for a while, also for SSH and the console. Anyone on the network who knows an allowed user name can do that on purpose. On Fedora/RHEL, `authselect current` shows `with-faillock` when it is on.
- Passwords travel inside HTTPS with the self-signed certificate, so check the fingerprint once before you accept it.
- Terminals do not open a PAM or logind session (the server calls neither `pam_setcred` nor `pam_open_session`). So limits from `/etc/security/limits.conf` do not apply, the audit log does not record which user acted (no login UID), `XDG_RUNTIME_DIR` is not set, and every user's processes run inside the `homeservermanager` service. `hsmctl restart`, `hsmctl stop` or a crash of the service ends all of them, including `nohup` jobs and tmux sessions started in the web terminal, and one user's runaway processes count against the service. Use SSH for long jobs.
- You stay signed in until you close the browser or log out, for 7 days at most. Sessions live in memory, so a restart signs everyone out.
- The server answers only requests whose Host header is one of its own names or addresses, which blocks DNS rebinding.
- Bound to loopback (`127.0.0.1`), it serves plain HTTP for local development; on any other address it serves HTTPS (TLS 1.2 or newer).

## Development

The UI is plain HTML/CSS/JS in `web/static`, embedded in the binary with `go:embed`, so rebuild after every change there.

```sh
make test                      # go vet, go test and the JS tests (needs node)
make run                       # serves http://127.0.0.1:18787
```

`make run` runs as you, so only you can sign in, with your own Linux password (it uses the `password-auth` PAM file, which exists on Fedora; on Debian/Ubuntu run `bin/homeservermanager serve -pam-service common-auth`). [`PLAN.md`](PLAN.md) holds the goals, architecture, security model, milestones and open questions.

## What is not checked yet

- **Tested on:** Fedora 44 (x86_64) with Chrome and Brave. Not tested: Debian, Ubuntu, arm64, Firefox, Safari or phones. The screenshots come from headless Brave.
- **install.sh, hsmctl and get.sh** were tested with a scratch install folder, inside a user namespace, and with stand-ins for `sudo`, `systemctl`, `firewall-cmd`, `curl`, `openssl` and `git`. On Debian 13, `install.sh` has run once for real: systemd started the service with the port and users from the settings file, and it answered on the server itself; signing in from another computer is not confirmed yet. `curl ... | bash` has not been run against GitHub, and no real firewall was tested. The Debian/Ubuntu PAM file (`common-auth`, `common-account`) is untested.
- **Sign-in and the per-user helper** were tested end to end inside a user namespace with a fake user and the real Fedora PAM stack (`password-auth`): right and wrong password, the helper's UID and groups, file ownership, the terminal, sign-out and shutdown. Not tested: SELinux rules for a real root service, faillock, accounts with expired passwords, LDAP or SSSD users.
- **No outside review:** the security design (a root process that checks passwords through PAM and starts a helper per user, and a self-signed certificate) has not been reviewed by anyone outside the project.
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
