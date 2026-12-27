# HomeServerManager: implementation plan (v0.1)

Status: draft for Dara's review, written 2026-12-14. Code now exists for M0 and early M2-M4; see the status notes under section 7.

HomeServerManager is a web UI for one Debian/Ubuntu home server. It has four areas: a live dashboard, a file manager, a browser terminal and settings. One Go binary serves the API and the embedded web UI and runs as a systemd service. License: GPL-3.0.

The main risk is security: the app gives a shell and file access over HTTP. Whoever gets a session runs commands as that Linux user, and a bug in the small root helper would be worse. Section 3 decides how to limit that, and section 8 lists the choices only Dara can make.

## Decisions made by Dara (2026-12-14)

- Stack: Go backend, web UI embedded; Debian/Ubuntu with systemd; GPL-3.0; repo `DaraSamii/HomeServerManager`, public.
- Network: local Wi-Fi/LAN only, self-signed TLS, no public port.
- **Who can log in: Dara and Parsa only**, each with their own real Linux account (PAM). Each person sees only what their Linux account can see; the app must not let one read the other's folders (section 3).
- **Feature scope: everything CasaOS offers** (section 1b has the feature map, built from CasaOS's own README and API files). Delivered in milestones; v0.1 is still M0-M5, storage and notifications follow in M7-M8.
- **Apps tab dropped** (Dara, 2026-12-14: "not necessary"). No Docker app manager, no app store; milestone M6 is removed and the apps rows of section 1b are marked dropped. Navigation is Dashboard, Files, Terminal, Settings. (Network, a read-only tab, was added before Settings on 2026-12-25. The same day Dara approved seven additions: Docker ports that bypass ufw, what changed, certificate expiry, internet health, VPN use per device, devices at home, blocked attempts. Changing firewall rules or VPN devices from the page is left out; alerts belong to M8.)
- Dashboard: the plain-text status block is replaced by separate visual cards (System, Temperature, Battery, Network, Storage, Processes and services); no min/max/avg text; temperature is a compact tile.
- **Processes tab added** (Dara, 2026-12-14: "make tab of processes with most of the vital options of KDE System Monitor"). Fifth tab, built first as live code (branch `feat/processes-tab`). KDE System Monitor's features are listed from memory and not checked against the program.
- Files (Dolphin-style): Open Terminal Here, show-hidden toggle, Create New menu, search, view modes, sort, details panel, right-click menus for background and items.
- Dashboard: donut (pie) charts for CPU and RAM that split user and system shares; status panel with icons; history line charts; appearance sliders (opacity, darkness, blur).
- Still open: Q2, Q4, Q5, Q8-Q11 (server hardware, port, logging, design refs, public IP, file roots). New: Linux usernames of Dara and Parsa, and which of them is admin (Q13, Q14).

(Earlier decisions "run as Dara's login user" and "several app users, one Linux user" are replaced by the PAM model in section 3.)

## M1 login: what was built (2026-12-15, issues #7 and #9)

Issue #7 built one instance per Linux user with an app password. Issue #9 replaced that with Linux sign-in through PAM, close to the design of sections 2 and 3 but smaller. Where those sections disagree with this one, this one holds.

- **One root process, one port, one URL.** `install.sh` installs `/usr/local/bin/homeservermanager` and a system service (`/etc/systemd/system/homeservermanager.service`) that runs `serve -addr 0.0.0.0:<port> -users a,b` as root. There is no separate unprivileged web process and no `hsm` system user: the root process serves HTTP, checks passwords and starts workers. It does not serve files or terminals itself.
- **Sign-in = Linux user name + Linux password.** The root process calls PAM (cgo, `-lpam`) with service `homeservermanager`, then `pam_acct_mgmt`, so expired and locked accounts are refused. `/etc/pam.d/homeservermanager` includes `password-auth` (Fedora/RHEL) or `common-auth`/`common-account` (Debian/Ubuntu; untested). Only names in `-users` may sign in, and only accounts with UID 1000 and up, not 65534. A name not on the list waits 2 s and gets the same answer as a wrong password.
- **Per-user workers.** On a user's first request the root process starts `homeservermanager worker` with that user's UID, GID and groups (from `/etc/passwd` and `/etc/group`), a clean environment (HOME, USER, LOGNAME, SHELL, LANG, PATH) and a unix socket passed as fd 3. `/api/` requests of that session are proxied to it, without the cookie. `NoNewPrivileges` is not set, so `sudo` works in the terminal. The worker exits when the root process closes its stdin (on shutdown).
- **Sessions:** random token in cookie `hsm_<port>` (HttpOnly, Secure on HTTPS, SameSite=Strict); the session remembers the user name. No Max-Age, so it ends when the browser closes; the server forgets a session after 7 days at most. Sessions live in memory. Login is rate limited: 20 failed tries per client IP per 15 minutes (5 until issue #41; 20 is a weaker guard against guessing, chosen so that typing mistakes do not lock people out) (no overall cap since issue #20); a successful sign-in gives the try back.
- **Logs:** sign-ins, refusals, sign-outs, worker starts and exits and every request except dashboard and process polling go to stderr (the journal) and to `/var/log/homeservermanager/homeservermanager.log` (mode 0640), rotated weekly by logrotate.
- **Control:** `hsmctl status|start|stop|restart|port N|users [add|remove NAME]|config|logs [-f]|update|version|uninstall` (issue #13). Settings (`PORT`, `USERS`, `LINKS`, `SRC`) live in `/etc/homeservermanager/homeservermanager.conf`, which the unit reads with `EnvironmentFile=`; hsmctl edits that file and restarts. `get.sh` is the one-line install (`curl ... | bash`): it clones to `~/HomeServerManager` and runs install.sh. When a systemd drop-in makes the service listen on 127.0.0.1 behind a reverse proxy, hsmctl and install.sh check health over plain HTTP and do not open the port in the firewall. install.sh sets up the firewall on the first install only: an update that keeps its port changes no rule, and SSH is allowed only when the installer itself turns ufw on.
- **Network:** loopback gets plain HTTP for development; any other listen address gets a self-signed certificate (TLS 1.2+, valid 5 years) in `/var/lib/homeservermanager`, made on first start. No `--insecure-http` flag and no `config.json`. Requests from outside loopback, private and link-local ranges are refused, and an unknown Host header gets 421 (DNS rebinding).
- **Not done from section 3:** TOTP, CSRF token header (SameSite=Strict and the Host/Origin checks are the defence), audit log separate from the log above, admin role, systemd hardening options, the home-folder mode check. Terminals get no PAM session (no `pam_setcred`/`pam_open_session`): no logind session, no `limits.conf`, no login UID for audit, no `XDG_RUNTIME_DIR`, and users' processes live in the service's cgroup, so a service restart ends them all. If the system's PAM has faillock, web sign-in failures count toward it.
- `install.sh` and `hsmctl` sit in the repo root, not `deploy/`; the `deploy/` units of section 5 do not exist.

## Unchecked facts in this plan

These library and platform facts come from memory. Nobody has checked them for this plan. Each must be checked at the milestone that uses it, before code depends on it.

| Fact | Check at |
|---|---|
| Go's `os.Root` (added in Go 1.24) confines file operations to one directory and refuses symlinks that escape it; Go 1.25 added more methods (Rename, RemoveAll, MkdirAll, Chmod, ...). | M3: read the Go release notes and `os` docs for the pinned Go version |
| `github.com/coder/websocket` rejects cross-origin handshakes unless `OriginPatterns` allows them. | M1: read package docs, add a test |
| A Go PAM binding (candidate `github.com/msteinert/pam/v2`) can check a Linux password and needs cgo + libpam dev headers; the broker may be the only cgo part. Whether `syscall.Credential` with supplementary groups gives a worker exactly the user's access is also unchecked. | M1: try it on the server (Q16) |
| gopsutil v4 works with `CGO_ENABLED=0` on linux/amd64 and linux/arm64, and reads temperatures from `/sys/class/hwmon`. | M0/M2: build both, run on the server |
| `smartctl -j` (smartmontools) prints JSON and needs root for most disks. | M2: run on the server |
| `creack/pty` works without cgo on Linux. | M4 |
| `backdrop-filter` works in current Firefox, Chrome and Safari (iOS). | M2: test on Dara's actual browsers and phone |

No part of this plan claims to follow a standard or specification. Where the code touches one (TOTP, cookies, WebSocket, freedesktop trash), the plan uses a library or does something simpler and says so.

---

## 1. Goals and non-goals for v0.1

### Goals
- One static binary, `homeservermanager`, for linux/amd64 and linux/arm64, with the web UI embedded. Installs with one script as systemd services on Debian/Ubuntu.
- Login page. Only usernames on the allowlist (`dara`, `parsa`; confirm in Q13) can sign in, with their Linux password via PAM. Optional TOTP, sessions, CSRF protection, login rate limit, audit log. Requests from outside the local network are refused.
- Per-user isolation: file manager and terminal run as the signed-in Linux user. Dara cannot see Parsa's private files through the app, and the reverse, because Linux file permissions say so, not because of path checks alone.
- Dashboard with live values and in-memory history (last 24 hours, ranges 5 min / 1 h / 6 h / 24 h) for: uptime and clock, CPU (total, user, system, iowait, per core, load, temperature), RAM and swap, storage (per mount usage, per disk IO, SMART health if readable), network (per interface throughput, internet latency, public IP if enabled), battery (if present), top processes, OS and kernel info, systemd service states.
- Dashboard **donut charts** for CPU (user / system / iowait / idle) and RAM (used / available, with swap beside it), each with the percentage in the centre.
- Dashboard **cards instead of one text block** (Dara: the single status panel was hard to read): System (clock, host, OS, kernel, uptime, boot time), Temperature (compact tile with one mini bar per sensor), Battery (battery icon, AC/power), Network (down/up sparklines, internet latency pill, interface and public IP), Storage (bar per mount with icons, disk IO chips), Processes and services (counts as chips, top processes with bars), each with icons. Optional later: a "copy as text" button.
- Dashboard **history line charts** for CPU, RAM and swap, and temperature (one line per sensor), plus disk IO and network, with range picker and hover readout. No min/max/avg text (Dara, 2026-12-14).
- **Processes tab** (KDE System Monitor style, from memory): live table refreshed every 2 s with name, user, PID, CPU % (100 = one core), memory (RSS), shared memory, disk read/write per second, status, threads, nice, start time, command; search; "My processes / All" filter; tree view; choose columns; sort by header; pause; summary chips (CPU, memory, load, process count); actions Terminate, Kill (two clicks), Stop, Continue, Hang Up, Interrupt and set nice, on the user's own processes only. Not built: per-process network, GPU, history graphs per process, open-files list, ionice, CPU affinity.
- File manager (Dolphin-style; Dolphin features are written from memory, not checked against Dolphin): browse, breadcrumb, back/forward/up/refresh, places and devices sidebar, optional details panel (size, modified, owner, permissions), view modes (icons, compact, details), sort, **show hidden files toggle** (dotfiles dimmed), **search box**, **Create New menu** (folder, text file, HTML file, link, shell script), **Open Terminal Here** (toolbar and context menu; opens a terminal tab in the current folder, `POST /api/term/sessions {cwd}`), rename, move/copy, paste, delete to trash, restore, compress (zip, tar.gz), copy path, upload, download (folders as .zip), multi-select, drag and drop, image and text preview, properties. **Right-click menus**: background (Create New, Paste, Open Terminal Here, Show Hidden Files, Sort By, View Mode, Add to Places, Properties) and item (Open, Open Terminal Here for folders, Cut, Copy, Rename, Move to Trash, Compress, Copy Path, Download, Properties). No "Open With": the server has no desktop apps. Works as the signed-in user.
- Terminal: real PTY over WebSocket as the signed-in user, several tabs, resize, sessions survive a page reload for a set time.
- Settings: password hint (changed with `passwd`, not in the app), TOTP, wallpaper upload and pick, **appearance sliders**: panel opacity (0-100 %), panel darkness, blur strength, wallpaper dimming, wallpaper blur, accent colour, corner radius, font size, with live preview and reset; widget layout, bind address/port/TLS, admin-only server settings, about page.
- Glass look (frosted panels over a user wallpaper), works on a phone screen.

### Non-goals for v0.1 (deferred)
- (Storage, sharing and notifications are no longer deferred forever: M7-M8, see section 1b. The app store and Docker apps are dropped.)
- Starting, stopping or restarting systemd services. v0.1 is read-only for them; nothing in v0.1 controls containers (Docker apps dropped).
- Metric history on disk, alerts, notifications. History (24 h) lives in RAM and resets on restart; at 5 s steps this is about 17k points per series, a few MB in total (estimate, measure at M2).
- Server-side thumbnail generation, video/PDF preview, content search, file indexing.
- Editing text files in the browser (preview only). Candidate for v0.2.
- Editing permissions or owners (view only).
- Creating or deleting Linux accounts from the UI. Accounts are made with `adduser` on the server.
- Remote access from outside the LAN (CasaOS has a ZeroTier page; not planned here), ACME/Let's Encrypt, built-in reverse proxy.
- Self-update. The about page shows the version and a link; updating means rerunning the install script.
- Plugins, i18n, multi-server management, mobile app.
- Releases on GitHub. CI builds and tests only; releases need Dara's go-ahead.

---

## 1b. CasaOS feature map

Dara asked for everything CasaOS does. Sources read on 2026-12-14: the README of `IceWhaleTech/CasaOS` (license shown by GitHub: Apache-2.0), the OpenAPI file of `CasaOS-AppManagement`, the OpenAPI file of `CasaOS` (core), and the route file names in `CasaOS/route/v1` (`cloud.go driver.go file.go notify.go samba.go ssh.go system.go zerotier.go`). Not read: the source code behind those routes, the web UI, or a running CasaOS. Where the table says "name only", the plan guesses from a file or route name and the behaviour must be checked first.

| CasaOS feature | Evidence | Here | Milestone |
|---|---|---|---|
| System widgets: CPU, memory, disk, network utilisation | README ("system/app widgets"); core routes `/cpu /mem /disk /network /utilization` | Dashboard, richer (donuts, history, status panel) | M2 |
| Widget configuration | routes `/widget/config` | Widget layout per user | M2 |
| File manager: upload, download, search, size, count, copy/move tasks | README; routes `/upload /download /search /size /count /task` | Files tab | M3 |
| Terminal / SSH in the browser | route `/wsssh`, `/ssh-login` (name only) | Local PTY terminal as the user | M4 |
| App store with one-click install; several app stores can be registered; categories | README; AppManagement `/appstore`, `/categories`, `/apps` | Dropped | dropped (Dara, 2026-12-14) |
| Installed apps are compose apps: install, settings, uninstall, start/stop/restart, containers list, logs, health check, update images | AppManagement `/compose`, `/compose/{id}/status|containers|logs|healthcheck` | Same, via the Docker CLI/API | dropped (Dara, 2026-12-14) |
| Upgradable apps list | AppManagement `/apps/upgradable` | Same | dropped (Dara, 2026-12-14) |
| Custom install, Docker-run to compose conversion | AppManagement `/convert`; README ("any Docker app") | Paste `docker run` or compose | dropped (Dara, 2026-12-14) |
| Drives / storage management | route file `driver.go` (name only) | Disks, mounts, SMART; format and mount with confirmation | M7 |
| Samba file sharing | route file `samba.go` (name only) | Per-user Samba shares | M7 |
| Cloud drives / network storage | route file `cloud.go` (name only) | Mount remote storage; decide at M7 which protocols | M7 |
| Notifications / events | route file `notify.go`; UserService `/events` | In-app notifications (disk full, failed unit, app update) | M8 |
| Update from the UI | README ("Settings ... Update") | Check for a new release; install stays a manual, confirmed step | M8 |
| ZeroTier remote access | route file `zerotier.go`, `/zt` | Not planned (LAN only) | none |
| Users (UserService) | repo `CasaOS-UserService` | Linux accounts via PAM (section 3) | M1 |
| Server name, port, proxy settings | routes `/server-info /port /proxy` | Settings | M5 |

Licensing and naming: CasaOS is Apache-2.0 and this project is GPL-3.0. No CasaOS code or UI assets are copied. The project does not use the CasaOS name, logo or assets in its UI.

---

## 2. Architecture

Three kinds of process, one binary (`homeservermanager web | broker | worker`):

```mermaid
flowchart LR
  B[Browser: Svelte UI, LAN only] -- HTTPS + WSS --> W
  subgraph W[web process, user hsm, no root]
    H[router, TLS, LAN check, sessions, CSRF] --> M[metrics collector + ring buffers]
    H --> E[embedded web/dist]
  end
  H -- unix socket: login request --> K
  subgraph K[broker process, root, small]
    PAM[PAM check + allowlist dara, parsa] --> SP[start worker as that uid/gid + groups]
  end
  SP --> U1[worker as dara]
  SP --> U2[worker as parsa]
  H -- unix socket + token --> U1
  H -- unix socket + token --> U2
  U1 --> F1[files + trash + settings in /home/dara, PTY shell as dara]
  U2 --> F2[files + trash + settings in /home/parsa, PTY shell as parsa]
  M --> P[/proc, /sys, statfs, smartctl]
```

- **web** (user `hsm`, never root): serves the UI, checks the source IP, owns sessions and the metrics. It never opens a user's files itself.
- **broker** (root, as small as possible): the only code that sees a password in a privileged process. It checks the allowlist, runs PAM, and starts one **worker** per signed-in user with that user's uid, gid and supplementary groups (`syscall.Credential`, unchecked until M1).
- **worker** (the signed-in Linux user): file operations, trash, per-user settings and wallpapers (stored in the user's own home), and the terminal PTY. Linux file permissions, not our path checks, decide what Dara or Parsa can read. Dara's worker cannot open `/home/parsa` if the mode is 0700 (Debian/Ubuntu default for new users depends on the `adduser` version; Q15 asks to check with `ls -ld /home/*`).

A collector goroutine in the web process samples metrics every 2 seconds into ring buffers. Handlers read the buffers; they never sample on request. Terminal sessions are owned by the worker, so a reload can reattach.

### Go package layout

```
cmd/homeservermanager/main.go   subcommands: web, broker, worker, version
internal/config/                load config.json (allowlist, bind, TLS, admin); atomic write
internal/netguard/              source-IP check (private ranges only)
internal/auth/                  sessions, CSRF, rate limit, TOTP secrets, audit hooks
internal/broker/                root side: PAM, allowlist, worker spawn, unix-socket protocol
internal/worker/                user side: files, trash, settings, terminal, unix-socket server
internal/audit/                 append-only JSON-lines audit log
internal/metrics/               collector, ring buffers, one file per source:
                                cpu.go mem.go disk.go net.go battery.go smart.go
                                systemd.go procs.go host.go
internal/server/                router, middleware, handlers, WebSocket, TLS self-signed cert
web/                            Svelte app; web/embed.go holds //go:embed dist
```

`go:embed` cannot reach parent directories, so `embed.go` sits in `web/` and exports an `fs.FS`.

### Libraries

Go (target: latest stable Go at M0, at least 1.24 for `os.Root`):

| Library | Why |
|---|---|
| standard library `net/http` | Router with method patterns (Go 1.22+), TLS, `http.ServeContent` for ranged downloads, `crypto/x509` for the self-signed cert. No web framework needed. |
| `github.com/shirou/gopsutil/v4` | CPU, memory, disk, network, process, host, temperature in one well-used package. Writing all of `/proc` parsing ourselves costs more than the dependency. |
| `github.com/creack/pty` | Standard choice for PTYs in Go; small. |
| `github.com/coder/websocket` | Small, context-aware, maintained (successor of nhooyr.io/websocket). Preferred over gorilla/websocket for its origin check default (unchecked, see top table). |
| `github.com/pquerna/otp` | TOTP generation and check, plus otpauth URL for QR. Avoids writing TOTP ourselves from a spec nobody here has read. |

Not used, on purpose: SQLite (JSON files cover the data, see below), go-systemd/D-Bus (parse `systemctl list-units --plain --no-legend` instead), a battery library (read `/sys/class/power_supply/*/` directly, about 40 lines).

### Storage: JSON, no database

Web state, `/var/lib/homeservermanager/` (owned by `hsm`, systemd `StateDirectory=`):
- `config.json`: allowlist (`dara`, `parsa`), admin name, bind/TLS, trusted subnets, shared folders. Mode 0600. Written atomically.
- `audit.log`: JSON lines, rotated at 10 MiB, keep 5.
- `tls/cert.pem`, `tls/key.pem`: self-signed cert if Dara does not supply one.
- Sessions live in memory only. A restart logs everyone out.

Per-user state lives **in that user's home**, written by their worker: `~/.config/homeservermanager/settings.json` (appearance sliders, widget layout, TOTP secret if enabled), `~/.local/share/homeservermanager/wallpapers/`. So Parsa's wallpaper and settings are as private as the rest of their home.

SQLite would earn its place with disk metric history. Not in v0.1.

### API

All under `/api`. JSON in and out. Every route except `POST /api/auth/login` and `GET /api/health` needs a session. Every non-GET route also needs the CSRF header (section 3).

Auth (no users endpoint: accounts are Linux accounts)
- `POST /api/auth/login` {user, password, totp?} -> sets cookie, returns CSRF token. The web process forwards the password to the broker over a unix socket and does not store it.
- `POST /api/auth/logout`
- `GET  /api/auth/me` (user, admin flag)
- `POST /api/auth/totp/setup`, `/enable` {code}, `/disable` {password} (optional, per user)
- Password change is not in the app: use `passwd` in the terminal.

Dashboard
- `GET /api/system/info` (hostname, OS, kernel, arch, CPU model, boot time)
- `GET /api/metrics/history?series=cpu,mem,...` (ring buffer contents)
- `WS  /api/ws/metrics` (server pushes a snapshot every 2 s; client can send `{"subscribe":[...]}` to cut payload on phones)
- `GET /api/services` (systemd unit list)
- `GET /api/processes` -> `{summary, procs, uid}` (built; the server sorts nothing, the UI sorts and filters)
- `GET /api/links` -> `[{name, url}]` (built, no session necessary, answered by the front). These are the buttons on the dashboard and below the sign-in form, from `LINKS` in the settings file.
- `GET /api/network` -> `{now, firewall, ports, links, vpn, gateways, dns, bypasses, certs, internet, use, devices, blocked, blockedErr, changes}` (built; the fields from `certs` on come from the watcher in `internal/metrics/watch.go`, which samples every minute and keeps its history in `network.json` in the state folder; each port has `reach`, who the firewall lets in; each VPN peer has `name`, from its profile file; read-only, answered by the root front process, not the worker)
- `POST /api/processes/{pid}/signal` {signal: TERM|KILL|STOP|CONT|HUP|INT} and `POST /api/processes/{pid}/nice` {nice: -20..19} (built; refuse pid <= 1, the server itself and other users' processes)

Files (run by the signed-in user's worker; `root` is `home` or a shared-folder id, `path` is relative to it)
- `GET  /api/files/roots`
- `GET  /api/files/list?root=&path=`
- `GET  /api/files/stat?root=&path=`
- `GET  /api/files/download?root=&path=` (Range supported; folders as streamed .zip via `archive/zip`)
- `GET  /api/files/preview?root=&path=` (images up to 25 MiB, text up to 1 MiB)
- `POST /api/files/mkdir`, `/api/files/touch`, `/api/files/rename`
- `POST /api/files/move`, `/api/files/copy` {items[], dest, onConflict: skip|rename|overwrite}
- `POST /api/files/trash` {items[]}; `GET /api/files/trash?root=`; `POST /api/files/trash/restore`; `POST /api/files/trash/empty`
- `PUT  /api/files/upload?root=&path=&name=` (raw body stream, one file per request; the client runs several in parallel and shows progress)
- `GET  /api/files/search?root=&path=&q=` (filename substring, max 500 hits, 10 s timeout)
- Long copy/move jobs: `GET /api/files/jobs`, `DELETE /api/files/jobs/{id}`

Terminal
- `GET    /api/term/sessions`
- `POST   /api/term/sessions` {cwd?} -> {id}   (`cwd` = Open Terminal Here; the worker checks it is a directory the user can enter)
- `DELETE /api/term/sessions/{id}`
- `WS     /api/ws/term/{id}` (binary frames = PTY bytes; text frames = control JSON `{"resize":[cols,rows]}`)

Settings
- `GET/PUT /api/settings` (appearance, layout; per user, stored in the user's home)
- `GET/PUT /api/settings/server` (bind, port, TLS, allowlist, shared folders, public IP; admin only; needs password re-entry; bind/TLS changes apply on restart)
- `GET/POST/DELETE /api/wallpapers[/{name}]`
- `GET /api/audit?limit=200` (admin sees all, others see their own entries)
- `GET /api/health` (no auth, returns only `ok`)
- `GET /api/about` (version, commit, build date, Go version)

---

## 3. Security model

Threat: anyone on the LAN who learns Dara's or Parsa's Linux password can run commands as that user. The root broker is the part where a bug costs the most. The design aims to (a) accept only Dara and Parsa, only from the local network, (b) make Linux, not our code, enforce who sees which files, (c) keep root code tiny, and (d) record what happened.

### 3.1 Who runs as whom
- **web**: system user `hsm`, no shell, no sudo, no home files of anyone. A bug here exposes the metrics and the session table, not the users' files.
- **broker**: root. Does three things only: PAM check, allowlist check, start a worker. It has no HTTP, no file code, no terminal code. Target size: a few hundred lines, so one person can read all of it. Hardened with systemd options that fit a root daemon (`ProtectSystem=strict`, `PrivateTmp`, `NoNewPrivileges` is possible here because the broker never runs `sudo`; to confirm at M1) and a socket only the group `hsm` can open.
- **worker**: started by the broker with the user's uid, gid and supplementary groups, and `NoNewPrivileges` **not** set, because the terminal must be able to run `sudo` exactly like an SSH session of that user. The worker is the user, nothing more: what the user can read over SSH, the worker can read; what they cannot, it cannot.
- Isolation between Dara and Parsa therefore rests on the Linux modes of their homes. Required: `/home/dara` and `/home/parsa` mode 0700 (or 0750 with different groups). The install script checks this and prints a warning, it does not change modes. Test in section 6: a worker as `dara` gets "permission denied" for `/home/parsa`, through the file API and through a `../` and a symlink attempt.
- A person with `sudo` can read everything anyway. If Dara has sudo, Dara can read Parsa's files in the terminal; if Parsa should be sure of the opposite, Parsa must not have sudo, or Dara must be told. Written plainly in the README.
- SMART needs root: broker-side helper `smartctl -j -a` for known `/dev/` names only, called by web through the broker. Alternative: sudoers rule. Decide at M2 (Q5).

### 3.2 Network

(Superseded where it differs: see "M1 login" at the top for the certificate lifetime, the missing `--insecure-http` flag and `config.json`, and the firewall step.)
- Default bind: `127.0.0.1:8787` on a fresh install. The install script asks "Listen on the local network?"; yes sets the bind to a LAN address (not `0.0.0.0` by default, so a second network card or VPN does not accidentally expose it).
- **Source-IP check on every request and WebSocket**: allowed are loopback, RFC 1918 ranges (10/8, 172.16/12, 192.168/16), IPv4 link-local, IPv6 ULA (fc00::/7) and link-local, plus extra subnets in `config.json`. Anything else gets the connection closed before TLS handshake output or a 403. This is a second line behind the router and the firewall; the install script also prints the `ufw` command that limits the port to the LAN subnet but does not run it. A router that forwards the port from the internet to the server would still arrive from a public IP and be refused. Not checked: behaviour when the server sits behind a NAT64 or a reverse proxy (the proxy's IP would be private).
- Wi-Fi vs wired: the server cannot tell them apart and does not try. "Local Wi-Fi only" means "local network only".
- The server refuses to start on a non-loopback address without TLS unless started with `--insecure-http` (warning on every start).
- TLS: Dara's cert if given, else a self-signed ECDSA P-256 cert generated at first start, valid for hostname and LAN IPs, 10 years. The browser warns once; the about page shows the SHA-256 fingerprint.
- No internet exposure. Remote access: Tailscale/WireGuard or SSH tunnel, outside this app (Q3).

### 3.3 Accounts and passwords
- There is no app-level user table and no app password. Login = Linux username + Linux password, checked by PAM in the broker.
- **Allowlist**: only usernames in `config.json` (`dara`, `parsa`; exact names Q13) may log in. Any other name fails with the same message as a wrong password, so the login page does not reveal which Linux accounts exist. `root` and system users are refused even if someone adds them to the list by mistake (UID below 1000 is rejected).
- Password handling: the browser sends it over TLS to the web process, which passes it on the broker socket and discards it. It is never written to a log or to disk. It does exist in the web process's memory for a moment (accepted trade-off; mentioned in 3.10).
- PAM service name: our own file `/etc/pam.d/homeservermanager` (copy of the `login` stack, content decided at M1, not yet written or tested). Account locks and expiry from the system's own PAM stack apply.
- TOTP is optional per user (`pquerna/otp`), secret kept in the user's home. Ten recovery codes, stored hashed. Q7: on by default or optional.
- If a password is wrong, PAM's own delay is not relied on; our rate limit (3.6) is.

### 3.4 Sessions
- Token: 32 bytes from `crypto/rand`, base64url. The server stores only its SHA-256, in memory.
- Cookie `hsm_session`: `HttpOnly`, `Secure` when TLS, `SameSite=Strict`, `Path=/`.
- Idle timeout 2 hours, absolute lifetime 7 days (both settable). Logout and password change end all of that user's sessions and kill their terminals.
- Sensitive actions (server settings, user changes, TOTP disable, empty trash) need password re-entry within the last 10 minutes.

### 3.5 CSRF and origin
- `SameSite=Strict` stops most cross-site requests. As a second layer, every non-GET request must carry `X-CSRF-Token` equal to a per-session random token returned at login and from `/api/auth/me`. Plain HTML forms cannot set that header.
- Every non-GET request and every WebSocket handshake must have an `Origin` header whose host:port equals the request `Host`. Missing or different Origin: 403.
- GET handlers never change state.
- Response headers on every page: `Content-Security-Policy: default-src 'self'; img-src 'self' blob: data:; style-src 'self' 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`. The inline-style allowance is needed by Svelte transitions; check at M2 whether it can be dropped.

### 3.6 Rate limits
- Login: per source IP and per username, in memory. After 5 failures in 15 minutes, delay grows (1, 2, 4 ... up to 60 s per attempt). After 20 failures, the username locks for 15 minutes. Failures go to the audit log.
- Correct password but wrong TOTP counts as a failure.
- No rate limit on authenticated API calls in v0.1, beyond max 8 terminal sessions and 4 concurrent copy jobs per user.
- Behind a reverse proxy the source IP is the proxy's. `serve -proxy` (issue #41) trusts `X-Forwarded-For` only from a loopback peer and uses its last entry. `serve -hosts` adds the proxy's public name to the Host check. Limit: every loopback peer is trusted, so local users can choose their address and pass the sign-in limit; a unix socket that only the proxy can open would fix this. With `-proxy`, `LocalOnly` is only as good as the proxy: a second proxy in front of it (a tunnel, `tailscale serve`) would make internet clients look local.

### 3.7 Files
- Runs inside the user's worker. The default root is the user's home. Extra **shared folders** (for example `/srv/shared`) are listed in the config with a label and read-only flag; whether a user may use one is decided by the folder's Linux group and mode, not by our config. Full `/` is not offered in v0.1.
- Each root is opened as an `os.Root` in the worker, so `..`, absolute paths and symlinks pointing outside fail inside the Go runtime (unchecked, see top table). This protects the user from their own mistakes and from web bugs; it is not what separates Dara from Parsa. That is the uid of the worker.
- Handlers also reject NUL bytes and clean the path with `path.Clean`; a path that still starts with `..` or `/` returns 400.
- Symlinks: listed with their target text; a target outside the root shows as "outside allowed roots" and cannot be opened.
- Move/copy across roots: copy then delete, never through an outside path. Read-only roots reject writes with 403.
- Trash: `~/.hsm-trash/` in each user's home with `files/` and `info/<name>.json` (original path, deletion time); per-user, so nobody sees someone else's deleted files. Same filesystem as home so trashing is a rename; for a shared folder on another disk the trash is `.hsm-trash/` at the top of that folder, with the folder's own permissions. Own layout, not the freedesktop Trash spec (not read).
- Permanent delete only through "Empty trash", which needs the user's password again (checked through the broker).
- Uploads: streamed to `.<name>.hsm-upload-<random>`, renamed when complete, removed on error. Max size default 20 GiB; refused if free space would drop below 1 GiB. Names: no `/`, no NUL, not `.`/`..`, max 255 bytes. Files are created with the user's umask, so permissions are the user's usual ones.
- Downloads: `Content-Disposition: attachment`, `X-Content-Type-Options: nosniff`. HTML/SVG previews are served as `text/plain` or blocked.

### 3.8 Terminal
- The worker starts the user's login shell from `/etc/passwd` with `-l`, in their home, `TERM=xterm-256color`. It is the same as an SSH login of that user, `sudo` included.
- A session belongs to its user; the web process only relays bytes for a session whose owner equals the logged-in user.
- Detached sessions live 30 minutes (settable), then SIGHUP to the process group.
- The audit log records open, attach, close; not keystrokes or output (Q8).
- **Risk, stated plainly:** a web terminal is a shell reachable over HTTP. Everything in 3.2 to 3.6 protects it; there is no further sandbox around it.

### 3.9 Audit log
Written by the web process (user `hsm`), so a compromised web process can edit it, and users cannot. Records: login success/failure (user, IP, reason), logout, session expiry, password/TOTP change, settings change (old -> new, secrets masked), terminal open/close, every file write (mkdir, rename, move, copy, trash, restore, empty, upload, delete) with root and path. Visible in Settings. Not tamper-proof against a compromised web process; also sent to the systemd journal via stderr.

### 3.10 What this model does not cover
- A compromised browser or stolen unlocked device with a live session.
- A bug in the broker or in PAM handling: that is root. Mitigation is small code and a review of the broker by someone other than its author; not done yet.
- The password passing through the web process's memory.
- Users with `sudo` (see 3.1).
- Attacks from other users on the same LAN if Dara chooses `--insecure-http`.
- Bugs in Go, gopsutil, creack/pty or the kernel.
- No external security review or penetration test is planned. Tests in section 6 check the rules above, not the absence of other holes.

---

## 4. Frontend

Framework: **Svelte 5 + TypeScript + Vite.**
Svelte compiles to small bundles without a runtime virtual DOM and has built-in stores and transitions, which covers live widgets and glass animations with fewer packages than React would need (router, state, animation libs).

Frontend dependencies: `svelte`, `vite`, `@sveltejs/vite-plugin-svelte`, `typescript`, `svelte-check`, `@xterm/xterm`, `@xterm/addon-fit`, `@playwright/test` (dev). No UI kit, no chart library (sparklines are SVG polylines, about 30 lines), no router library (hash router, about 40 lines).

### Structure

```
web/
  index.html
  src/
    main.ts
    App.svelte                 shell: wallpaper, top bar, tab dock, route switch
    lib/api.ts                 fetch wrapper: CSRF header, 401 -> login
    lib/ws.ts                  reconnecting WebSocket with backoff
    lib/stores.ts              session, settings, metrics (from WS), toasts
    lib/router.ts              hash router: #/dashboard #/files #/terminal #/settings
    lib/format.ts              bytes, durations, percentages
    styles/tokens.css          design tokens (below)
    styles/base.css
    components/                Glass.svelte  Button  IconButton  Input  Toggle  Slider
                               Modal  ContextMenu  Toast  Sparkline  Gauge  ProgressBar
                               Tabs  EmptyState  ConfirmDialog
    routes/Login.svelte
    routes/Dashboard.svelte    widget grid + edit mode
    widgets/                   Clock  Uptime  Cpu  CpuCores  Load  Temperature  Memory
                               Storage  DiskIO  Smart  Network  Internet  Battery
                               Processes  SystemInfo  Services
    routes/Files.svelte
    files/                     Sidebar(places, roots)  Breadcrumb  Toolbar  FileGrid
                               FileList  FileItem  Preview  UploadQueue  TrashView
                               SearchBar  PropertiesPanel  ConflictDialog
    routes/Terminal.svelte     session tabs + xterm per tab
    routes/Settings.svelte
    settings/                  Account  Security(TOTP)  Users  Appearance  Wallpaper
                               FileRoots  Layout  Network  Audit  About
  embed.go
```

### Design tokens (`tokens.css`)

```css
:root {
  --font: -apple-system, BlinkMacSystemFont, "SF Pro Text", "Inter", system-ui, "Segoe UI", Roboto, sans-serif;
  --font-mono: ui-monospace, "SF Mono", "JetBrains Mono", Menlo, monospace;
  --radius-s: 10px; --radius-m: 16px; --radius-l: 24px;
  --gap: 16px; --pad: 18px;
  --glass: 0.6;                      /* user setting 0..1, scales blur and opacity */
  --blur: calc(28px * var(--glass));
  --panel-bg: rgb(255 255 255 / calc(0.25 + 0.35 * var(--glass)));
  --panel-border: rgb(255 255 255 / 0.35);
  --panel-shadow: 0 8px 32px rgb(0 0 0 / 0.18), inset 0 1px 0 rgb(255 255 255 / 0.4);
  --text: #1d1d1f; --text-2: rgb(29 29 31 / 0.65);
  --accent: #0a84ff; --ok: #30d158; --warn: #ff9f0a; --bad: #ff453a;
  --dim: rgb(0 0 0 / 0.15);          /* veil over wallpaper for contrast */
}
[data-theme="dark"] {
  --panel-bg: rgb(30 30 32 / calc(0.35 + 0.35 * var(--glass)));
  --panel-border: rgb(255 255 255 / 0.12);
  --text: #f5f5f7; --text-2: rgb(245 245 247 / 0.6);
  --dim: rgb(0 0 0 / 0.35);
}
```

SF Pro is not bundled (Apple's license limits it to Apple platforms); the stack uses it where the system has it. The colors are close to Apple's system colors by eye; they are not taken from an Apple document.

`Glass.svelte` = `background: var(--panel-bg); backdrop-filter: blur(var(--blur)) saturate(160%); border: 1px solid var(--panel-border); border-radius: var(--radius-l); box-shadow: var(--panel-shadow)`. Fallbacks: if `backdrop-filter` is unsupported (`@supports not`), the panel gets an opaque background. If `prefers-reduced-transparency` matches (where browsers support it) or glass intensity is 0, blur is off. Appearance sliders set CSS variables on `<html>`: `--panel-alpha` (opacity), `--panel-tint` (darkness: white-to-black mix applied to the panel colour), `--blur`, `--dim`, `--wall-blur`. Low opacity can make text unreadable, so text colour switches by measured panel luminance and the sliders have a minimum that keeps a contrast ratio of at least 4.5:1 against the darkest and lightest wallpaper pixels behind a panel (check the method at M2; computing it is our own approach, not a standard procedure we followed). Text contrast is checked by eye on 3 wallpapers (light, dark, busy) at M2.

### Wallpaper
- Fixed full-screen `<div>` behind the app with `background-image` from `/api/wallpapers/{name}` and the `--dim` veil on top.
- Ships with 3 built-in wallpapers (CC0 or self-made; source recorded in `web/public/wallpapers/SOURCES.md`).
- Upload: JPEG/PNG/WebP, max 20 MiB, type checked by magic bytes server-side. Stored as uploaded; the browser scales it.
- Per user setting. Phones get the same image; Q9 if a separate phone wallpaper is wanted.

### Widgets
- Each widget is a Svelte component with `id`, `title`, allowed sizes (`s` 1x1, `m` 2x1, `l` 2x2) and the metric series it reads from the metrics store.
- Dashboard is a CSS grid: 4 columns on desktop, 2 on tablet, 1 on phone; `grid-auto-flow: dense`.
- Layout = ordered list `[{id, size, hidden}]`, saved per user via `PUT /api/settings`.
- Edit mode ("Edit" button): widgets wiggle, show size and hide buttons; reorder by HTML5 drag and drop on desktop and by up/down buttons on touch (HTML5 drag and drop is unreliable on mobile).
- Widgets whose data is missing (no battery, no SMART access) hide themselves and show in the edit-mode list as "not available on this server".
- Clicking a widget opens a detail modal with a larger line chart of its history (range picker up to 24 h).
- Charts: drawn as inline SVG paths by a small own component (no chart library) to keep the bundle small; downsampled to about 600 points per line for the chosen range. Revisit if hover/zoom needs grow.

### Files UI behaviour
- Places sidebar = configured roots + bookmarks (Home, Downloads etc. only if inside a root) + Trash.
- Views: grid (image thumbnails via `/api/files/preview`, lazy loaded with `loading="lazy"`) and list (name, size, modified, mode, owner).
- Select: click, Ctrl/Cmd-click, Shift-click, Ctrl+A, rubber-band on desktop; long-press enters select mode on touch.
- Drag files onto a folder = move (hold Ctrl = copy); drag from the desktop OS into the window = upload.
- Keys: Enter open, F2 rename, Delete trash, Ctrl+C/X/V, Backspace up. Context menu on right click and long-press: background menu and item menu as in `docs/mockups` (files-menu.png, files-item.png). Ctrl+H toggles hidden files (shortcut from memory of Dolphin, unchecked). The toggle is remembered per user in `~/.config/homeservermanager/`.

### Terminal UI behaviour
- Tabs bar with "+", one xterm.js instance per tab, `addon-fit` sends resize on window or tab change.
- On reload the client lists sessions and reattaches; the server replays the last 256 KiB of output.
- Phone: an extra key row (Esc, Tab, Ctrl, arrows) above the keyboard.

---

## 5. Repo, build, install, CI

### Repo layout

```
HomeServerManager/
  cmd/homeservermanager/
  internal/...
  web/
  deploy/homeservermanager-web.service
  deploy/homeservermanager-broker.service
  deploy/pam.homeservermanager
  deploy/install.sh
  deploy/uninstall.sh
  e2e/                        Playwright tests
  docs/security.md            section 3, kept current
  Makefile
  go.mod go.sum
  LICENSE                     GPL-3.0 full text
  README.md
  CLAUDE.md                   project state for Claude sessions
  .github/workflows/ci.yml
```

### Makefile targets
- `make web`: `npm ci && npm run build` in `web/` -> `web/dist`.
- `make build`: `make web`, then (the broker needs cgo for PAM, see Q16; if it cannot be avoided the build is `CGO_ENABLED=1` and amd64/arm64 cross builds need a cross toolchain or build on CI runners per arch) `go build -trimpath -ldflags "-s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT)" -o bin/homeservermanager ./cmd/homeservermanager`.
- `make build-all`: same for `GOARCH=amd64` and `GOARCH=arm64`, output `bin/homeservermanager-linux-{amd64,arm64}` (cgo makes cross-compiling harder; unchecked).
- `make test`: `go vet ./... && go test -race ./...` and `npm run check` (svelte-check).
- `make e2e`: build, start the binary on a temp state dir with a temp file root, run Playwright.
- `make dev`: Go server with `--dev` (serves from Vite dev server proxy) + `vite` dev.

`web/dist` is not committed. `go build` without `make web` fails with a clear message, because `embed.go` needs `dist/index.html`; a placeholder `dist/.keep` plus a check in `main` avoids a confusing empty UI.

### systemd units (`deploy/`)

`homeservermanager-web.service` (draft, not tested):

```ini
[Unit]
Description=HomeServerManager web
After=network-online.target homeservermanager-broker.service
Requires=homeservermanager-broker.service

[Service]
User=hsm
Group=hsm
ExecStart=/usr/local/bin/homeservermanager web --state /var/lib/homeservermanager
StateDirectory=homeservermanager
StateDirectoryMode=0700
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
Restart=on-failure
RestartSec=3
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
```

`homeservermanager-broker.service` runs `homeservermanager broker` as root with `RuntimeDirectory=homeservermanager` (socket `/run/homeservermanager/broker.sock`, mode 0660, group `hsm`). Its hardening options are decided at M1: it must be able to `setuid` to users, so `User=` stays root and the options are `ProtectSystem=strict`, `PrivateTmp`, `ProtectKernel*`; whether it still can open PAM modules with those is unchecked. Workers are children of the broker (`KillMode=control-group` ends them with it) and have **no** sandbox options because the terminal must behave like a normal login.

Binding a port below 1024 would need `AmbientCapabilities=CAP_NET_BIND_SERVICE`; the default 8787 does not.

### Install script (`deploy/install.sh`)
Run with sudo on the server. Steps:
1. Check: systemd present, arch x86_64 or aarch64, Debian/Ubuntu (`/etc/os-release`); warn otherwise.
2. Ask the Linux usernames allowed to log in (default suggestion: `dara`, `parsa`; they must exist, the script does not create them). Mark one admin.
3. Check `ls -ld /home/<user>`: warn if another allowed user could read it (mode with "others" bits).
4. Create system user `hsm` (no login). Copy the binary to `/usr/local/bin/homeservermanager`.
5. Write both unit files and `/etc/pam.d/homeservermanager`, `systemctl daemon-reload`.
6. Ask "Listen on the local network with TLS? [y/N]", which interface address, write `config.json`.
7. Print the `ufw allow from <lan-subnet> to any port 8787` command; do not run it.
8. Optional, asked separately: smartctl helper.
9. `systemctl enable --now`, print the URL and TLS fingerprint.

Rerunning upgrades the binary and keeps `config.json`. `uninstall.sh` stops and removes units, binary and PAM file, and asks before deleting the state dir. User files and `~/.config/homeservermanager` are never touched.

### GitHub Actions CI (`ci.yml`)
On push and pull request:
- Job `go`: setup-go (version from `go.mod`), setup-node, `make web`, `go vet`, `go test -race ./...`, `make build-all`, upload both binaries as workflow artifacts (7 days).
- Job `e2e`: needs `go`; installs Playwright Chromium, runs `make e2e`.
No release workflow, no secrets, no deploy. A tag-triggered release job waits for Dara's go-ahead.

---

## 6. Testing plan

### Go unit tests
| Package | Tests | Proves | Does not prove |
|---|---|---|---|
| `files` | Run in a worker started as a real test user (CI container with two users `alice` and `bob`, homes 0700): alice's worker gets permission denied for `/home/bob` by path, by `../`, and via a symlink inside alice's home pointing to bob's. Table of hostile paths: `../x`, `a/../../x`, `/etc/passwd`, `%2e%2e` after URL decoding, NUL byte, symlink to `/etc`, symlink chain leaving the root, symlink inside root, dir symlink loop, name `..`, 255+ byte name. Expect: rejected or confined. Also trash/restore round trip, upload temp cleanup on abort, read-only root rejects writes, cross-root move. | Linux permissions plus our handlers and `os.Root` reject the listed cases on the CI filesystem. | Absence of race conditions (a symlink swapped mid-operation is left to `os.Root`; we do not test it), behaviour on other filesystems (NTFS/exFAT/NFS mounts on the server). |
| `auth` | Session create/expire (idle and absolute) with a fake clock, logout kills sessions, rate-limit delays and lockout, TOTP with fixed time, recovery code single use. | The rules in 3.4-3.6 as written. | Resistance to timing attacks beyond using constant-time compare. |
| `netguard` | Table of source IPs: 127.0.0.1, 10.1.2.3, 172.16.0.1, 172.32.0.1 (refused), 192.168.1.5, 169.254.1.1, 8.8.8.8 (refused), ::1, fd00::1, fe80::1, 2001:db8::1 (refused), IPv4-mapped IPv6 forms; configured extra subnet. | The allow/refuse rule on the listed addresses. | Behaviour behind NAT or a proxy. |
| `broker` | Allowlisted name passes the name check, unknown name, `root`, UID below 1000, empty name and name with `/` or NUL all fail with the same error; PAM is replaced by a fake in unit tests. | Name rules. | PAM itself and a real login (manual, needs the server). |
| `server` middleware | Non-GET without CSRF header -> 403; wrong Origin -> 403; WS handshake with foreign Origin -> 403; no cookie -> 401; refuse non-loopback bind without TLS. | Each middleware rule fires. | That every route is wrapped; covered by the route table test below. |
| `metrics` | Ring buffer wrap-around; parsers for `systemctl` output and `/sys/class/power_supply` with fixture files; collector survives a source returning errors. | Parsing of the fixtures we captured. | Correct numbers on Dara's hardware; fixtures come from whatever machines we capture them on. |
| `worker terminal` | Start `/bin/sh` in a PTY, write `echo hi`, read `hi`; resize; detach and reattach replays scrollback; idle reaper closes the PTY. | PTY plumbing on Linux CI. | Behaviour of Dara's shell config, full-screen apps (vim, htop) rendering. |
| `config` | Atomic write survives a simulated crash (temp file left behind is ignored); unknown fields kept. | Config file is not truncated by our own write path. | Power loss on the real disk. |

### API tests (`httptest`, Go)
- Route table test: list every registered route and assert each one except login/health returns 401 without a session. Catches a forgotten middleware.
- Happy-path calls for every endpoint with a temp root.
- Upload over the size limit -> 413; upload when free space is low (fake statfs) -> 507.
- Download with Range header returns 206 and the right bytes.
Proves: the HTTP contract the UI relies on. Does not prove: browser behaviour, TLS, proxies.

### Playwright smoke test (Chromium, headless, in CI)
1. Log in as test user `alice`; log in as `bob` and check bob cannot see alice's file; a name not on the allowlist is refused with the same message as a wrong password.
2. Dashboard shows a CPU percentage that changes within 5 s.
3. Files: create folder, upload a small file, rename it, trash it, restore it, download it and compare bytes.
4. Terminal: open tab, type `echo hsm-ok`, see `hsm-ok`; reload, see it again.
5. Settings: switch to dark theme, reload, theme persists.
6. Log out; `/#/files` redirects to login.
Proves: the main flows work end to end in Chromium against the real binary. Does not prove: Firefox/Safari, phones, glass rendering, visual quality, the real server.

### Manual checklist on the home server (Dara + Claude, after M5)
- [ ] Install script on the server; service starts after reboot.
- [ ] Default bind: not reachable from another LAN device; reachable after switching to LAN+TLS.
- [ ] TLS fingerprint in browser matches the about page.
- [ ] Login from laptop and phone on the home Wi-Fi; wrong password 6 times shows the delay; audit log shows it.
- [ ] Dara logs in as `dara`, Parsa as `parsa`: each sees only their own home; Dara tries `/home/parsa` in the file manager and the terminal (works only if Dara has sudo or the mode allows it; result written down).
- [ ] From a device outside the LAN (phone on mobile data, if the port were forwarded; or `curl --interface` from a public-IP source if available): connection refused or 403.
- [ ] A third Linux account (not allowlisted) cannot log in with the right password.
- [ ] Every dashboard value compared with `htop`, `free -h`, `df -h`, `ip -s link`, `sensors`, `smartctl -a`, `upower -d` (if battery), `systemctl --failed`.
- [ ] Temperatures and battery present or cleanly hidden.
- [ ] Files: copy a 5+ GiB file between home and a shared folder; upload a 1 GiB file from phone; symlink pointing outside root cannot be opened; trash then restore.
- [ ] Terminal: `sudo -v` asks for password; `htop` and `vim` render; resize window; reload keeps session; phone key row works.
- [ ] Glass look on Dara's desktop browser(s) and phone; readable on light and dark wallpapers; CPU/GPU load of the open dashboard tab looks acceptable.
- [ ] Memory use of the service after 24 h (expected under 100 MiB; to be measured).
- [ ] Uninstall script leaves the system clean.
Proves: it works on this one server with these browsers. Does not prove: other distros, other hardware, security against an attacker.

Tests are written by Claude (AI). The manual checklist is the only part that a human runs. Both facts go into the README and any PR text.

---

## 7. Milestones

Sizes: S = about 1 session, M = 2-3 sessions, L = 4+ sessions (Claude working sessions, rough).

**M0: skeleton (S)**
Repo, `go.mod`, Makefile, Svelte+Vite hello page embedded in the binary, `version` and `serve` subcommands, unit file, CI green on both arches, LICENSE, README stub, CLAUDE.md.
Done when: `make build-all` produces two binaries; amd64 one serves the page on 127.0.0.1:8787; CI passes.

**M0 status (2026-12-14):** partly done on `feat/processes-tab`. Deviations from the text above: the embedded UI is plain HTML/CSS/JS in `web/static` (Svelte is decided at M2); no unit file, CI or `make build-all` yet; the server refuses any non-loopback listen address because there is no login until M1; processes are read by the server's own Linux user, not per-user workers, so "All processes" lists everyone (names, PIDs, CPU, memory) but command lines and actions are limited to the server's user. Real per-user isolation arrives with the M1 broker.

**Live tabs status (2026-12-14, branch `feat/live-tabs`):** early versions of M2-M4 run on loopback as the server's own user, behind a one-time token printed at start (cookie `hsm_token`), until M1 brings the login.
- Dashboard (`internal/metrics/system.go`, `web/static/js/dash.js`): cards on a 12-column grid (`w3`...`w12`, wide cards span 12 below 1200 px). Battery reads `energy_now/full/full_design`, `cycle_count` and Mains `online`; `charge_*` batteries show no Wh. Sensors are grouped by driver name (CPU, Storage, GPU, Wi-Fi, Board, then any other chip) and coloured from good to critical by the sensor's own crit value (fallback 95 °C). History lives in memory only. Memory splits as Used = Total − Available, Cache = Available − Free, so Used + Cache + Free = Total; the page shows Used and Available, because Cache can be freed (Buffers + Cached counted shmem and overlapped Used). Processes tree mode colours each root and each root's child that has children as a group. Tree guide lines take the group colour and start under the centre of the parent's icon. Core temperatures are mapped from coretemp core IDs to the CPU numbers in `/sys/devices/system/cpu/cpu*/topology/core_id` and grouped as Performance, Efficient and Low-power efficient cores (from the kernel PMU lists `cpu_core`, `cpu_atom`, `cpu_lowpower`; checked only on Dara's hybrid Intel laptop). acpitz is shown as "Firmware sensor", NVMe Composite as "Drive (overall)". Top processes are two small tables (by CPU, by memory) with both CPU and memory per row, the sorted column in bold. Disk activity shows the range's average and peak read/write and, per drive, the current rate and totals since boot (moved there from Storage). Network connections show plain names (Wi-Fi, LAN, Mobile data, VPN, Docker network, Container) with the kernel name under them: Wi-Fi means `/sys/class/net/<name>/phy80211` exists, other real cards count as LAN, or as Mobile data if the name starts with `ww`; virtual ones are named from their name prefix.
- Files (`internal/files`, `web/static/js/files.js`): an `os.Root` on the home folder, trash, operations, upload/download, quick look (PDF, video and audio play in the app; the download route allows same-origin framing), copy-path button, file icons by format (a page with a coloured extension tag: PDF, Word, sheet, slide, e-book, text families), thumbnails in the icon grid and side pane (`GET /api/files/thumb`: page 1 of a PDF by pdftoppm, a video frame or a scaled image by ffmpeg, both optional, at most two at once, no disk cache), PDF quick look on touch devices as page pictures (`GET /api/files/pdf`: page count by pdfinfo, one page by pdftoppm; phone browsers do not show a PDF in a frame), path bar that accepts full `/home/<user>/...` paths, and a text editor (`editor.js`; save via `PUT /api/files/save?path=&mtime=` returns 409 on a stale mtime, 4 MiB cap, atomic rename).
- Wallpaper upload (`internal/server/wallpaper.go`): `PUT/GET /api/wallpaper`, 25 MiB cap, raster images only (no SVG), stored as `<UserConfigDir>/homeservermanager/wallpaper`. Shortcut: one picture per server account; moves to per-user storage with the M1 login.
- Terminal (`internal/term`, `web/static/js/term.js`): PTY sessions streamed over SSE, xterm.js 6.0.0 with fit and web-links add-ons vendored in `web/static/vendor` (MIT, versions in `VERSIONS`). xterm.js needs `style-src 'unsafe-inline'` in the CSP.
- Installable web app: `web/static/manifest.json` and `web/static/icons` (PNGs rendered from `favicon.svg`; the maskable and Apple ones without the rounded corners). No service worker: the dashboard is useless offline, and a cache could serve old pages after an update.
- Still plain JS, not Svelte; the Svelte decision waits for M2 proper. JS tests: `web/proc_test.mjs` (Node's built-in runner, run by `make test`; kept outside `web/static` so it is not served). Phone layout: the rules are at the end of `web/static/css/app.css`; checked 2026-12-24 in Chromium with emulated touch at 412x839, 360x640 and 800x360, not on a real phone or iOS. xterm.js does not scroll on touch, so `term.js` does it. On touch, one tap in Files opens (files in quick look), the ⋮ button of a row has its menu, and Select in it turns taps into multi-select; the terminal has the key row under it. Files, Settings and Terminal checked the same way at 400x780 and 360x780. Not done: rubber-band selection, folder drag-upload.

**M1: login, broker, security base (L)**
Config JSON, allowlist, `netguard`, broker with PAM and worker start, web-to-broker socket, login page, sessions, CSRF, Origin checks, rate limit, audit log, security headers, bind/TLS rules with self-signed cert, route-table test, two-user isolation test in a container. Check the M1 rows of the top table, and try the PAM binding and cgo build first (Q16), before writing the rest.
Done when: `auth`, `server`, `netguard`, `broker` unit tests and the route table test pass; the two-user test passes; manual check that LAN bind without TLS is refused and a non-allowlisted account cannot log in.
Review: the broker is read in full by Dara or another person before M1 is called done.

**M2: glass shell and dashboard (L)**
App shell, tokens, wallpaper (built-ins + upload), theme switch, collector with all sources, metrics WebSocket, all widgets, widget layout edit, detail modal, phone layout.
Done when: each widget shows data on Dara's dev machine (Fedora, so Debian-specific bits are checked in M5); missing-data widgets hide; Playwright dashboard step passes; screenshots on desktop and phone width reviewed by Dara.

**M3: files (L)**
Home and shared-folder roots, `os.Root` in the worker, list/grid views, all operations from section 1, trash, uploads with progress, downloads (incl. folder zip), preview, search, permissions panel, keyboard and drag and drop.
Done when: the `files` test table passes; Playwright files step passes; manual test of drag and drop on desktop and long-press on phone.

**M4: terminal (M)**
Worker-side session manager, PTY, WebSocket, tabs, resize, reattach with scrollback, idle reaper, phone key row.
Done when: `terminal` tests and Playwright terminal step pass; `vim` and `htop` render in Firefox and Chromium.

**M5: settings, TOTP, install, field test (M)**
Remaining settings pages, TOTP with recovery codes, password re-entry for sensitive actions, install/uninstall scripts, docs/security.md, README with limitations, run the manual checklist on the home server, fix findings.
Done when: the manual checklist is complete on the home server and Dara accepts it. Tag v0.1 only with Dara's go-ahead.

**After v0.1 (CasaOS parity, see section 1b).** Rough sizes, each starts with reading the CasaOS source for that feature before copying behaviour:
- **M6 Apps: dropped** (Dara, 2026-12-14). The number stays unused so M7 and M8 keep their names.
- **M7 Storage and sharing (L):** disks and mounts view (read-only first), SMART detail, format/mount with confirmation, Samba shares per user, network/cloud mounts for the protocols Dara picks.
- **M8 Notifications and updates (M):** in-app notifications (disk almost full, failed unit, app update), release check, update helper.

Total for v0.1 (M0-M5): roughly 17-22 working sessions; M7-M8 add about 6-9. M1 (broker) and M3 (files) carry the most risk.

---

## 8. Open questions for Dara

Q1. (Answered: real Linux accounts via PAM, web part unprivileged, root broker, per-user workers; see section 3.)

Q2. Port: is 8787 free and fine? Is CasaOS still installed, and should both run side by side during testing (CasaOS usually takes port 80)?

Q3. Access path: LAN only, or also from outside? If outside: Tailscale/WireGuard (recommended), SSH tunnel, or a reverse proxy you already run (which one, with which cert)?

Q4. Hardware and OS of the home server (needed for M2 and the manual test): exact distro and version, CPU model and architecture (amd64 or arm64), disks (count, type HDD/SSD/NVMe, any USB disks, RAID/LVM/ZFS?), battery present (laptop?), GPU, temperature sensors visible in `sensors`?

Q5. Privileged extras: install the passwordless sudoers rule for `smartctl` only?

Q6. (Answered: Dara and Parsa only, each their own Linux user.)

Q7. TOTP: optional, or required for LAN-exposed installs?

Q8. Terminal logging: log only open/close (planned), or also full session recordings (privacy and disk cost)?

Q9. Design: any reference screenshots or wallpapers you want? Separate wallpaper for phone? Which browsers and phone do you use (needed for the glass check)?

Q10. Public IP: it needs a request to an outside service. Off by default (planned)? Which service do you trust (e.g. your own VPS, ipify, Cloudflare trace)? Same for the internet-latency target (planned: TCP connect to a host you choose, default 1.1.1.1:443, because ICMP ping needs extra privileges).

Q11. File roots to configure on the server: which folders (home, data disks, media)? Should `/` ever be offered?

Q12. Maintenance: GitHub owner/org for the repo, public from day one or private until v0.1? Do you want contributions from others (affects how much docs/CI we need)?

Q13. Exact Linux usernames of Dara and Parsa on the home server (planned: `dara`, `parsa`)? Which one is admin (server settings)?

Q14. Does either of you have `sudo`? If Dara has it, Dara can read Parsa's files in the terminal; is that acceptable, or should Parsa's files be encrypted or the terminal limited for Dara? (A web app cannot prevent a sudo user from reading files.)

Q15. Home folder modes: please run `ls -ld /home/*` on the server. If another user can read `/home/parsa` the isolation does not hold until the mode is 0700.

Q16. PAM and cgo: OK to depend on `libpam0g-dev` and a cgo build for the broker? Alternative: no cgo, a small helper that calls an existing system tool for the password check; to be checked at M1 which is feasible.

Q17. (dropped with the Apps tab.)

Q18. Local network: which subnet(s) does your home network use (for example 192.168.1.0/24)? Anything beyond the standard private ranges that should be allowed (a VPN)?
