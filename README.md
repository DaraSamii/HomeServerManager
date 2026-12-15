# HomeServerManager

A planned web UI for a Debian/Ubuntu home server: a glass-style dashboard, a file manager, a process monitor, a browser terminal and settings. Two people, Dara and Parsa, sign in with their own Linux accounts on the local network and see only their own files.

## Status: all five tabs work on one machine, with no login yet

A Go server with the UI embedded in the binary (plain HTML/CSS/JS in `web/static`) serves these tabs:

- **Dashboard:** live cards for CPU, memory, power and battery, sensors grouped by device with heat colours, storage, network interfaces and top processes, plus history charts. The history is kept in server memory, so it starts empty after every restart.
- **Processes:** a live table with search, tree view, sortable columns, signals and nice.
- **Files:** a file manager for the server user's home folder, with trash, rename, copy and move, upload and download, quick look, previews for photos, PDFs (page 1) and videos, a copy-path button and a text editor (find and replace, CRLF kept on save, a conflict check when the file changed on disk).
- **Terminal:** a full shell, run as the server user, in xterm.js 6.0.0 (vendored under MIT in `web/static/vendor`).
- **Settings:** appearance, dashboard, files and terminal options, stored in the browser.

**There is no login yet (M1).** The server prints a one-time token URL at start and refuses to listen on anything but loopback. Anyone who has the token gets a shell as the server user.

Tested: Go unit tests (`make test`, also with `-race`) and manual runs in Chrome on Fedora 44 (x86_64). Not tested: Debian/Ubuntu, arm64, Firefox, Safari or phones. The KDE System Monitor and Dolphin feature lists were written from memory.

```
make run        # prints http://127.0.0.1:8787/?token=...
```

Static files are embedded with `go:embed`, so rebuild after every change under `web/static`.

Optional tools: `pdftoppm` (poppler-utils) and `ffmpeg` draw the PDF and video previews in Files. Without them those files keep their icons; small images still preview.

- [`PLAN.md`](PLAN.md): goals, architecture, security model, milestones, open questions.
- [`docs/mockups/`](docs/mockups): a static HTML mockup (`index.html`) and screenshots. All numbers in it are made up.

| Dashboard | Login |
|---|---|
| ![dashboard](docs/mockups/dash.png) | ![login](docs/mockups/login.png) |
| ![files](docs/mockups/files.png) | ![files with right-click menu](docs/mockups/files-menu.png) |

## What is not checked yet

- Nothing has run on the home server yet. The mockup in `docs/mockups` was only looked at in headless Firefox screenshots.
- The trash layout (`~/.local/share/Trash`) was written from memory and not checked against the freedesktop.org trash specification. The keyboard shortcuts were chosen to feel like Dolphin's and were not checked against KDE's.
- Sensor groups (CPU, Storage, Wi-Fi, Board) are matched by common Linux driver names and were only seen on one laptop. Battery energy and health read `energy_*` files only; batteries that report `charge_*` show no Wh.
- The text editor refuses files over 4 MiB and binary files, cannot save through a symbolic link, and opens non-UTF-8 files read-only.
- The Content-Security-Policy allows inline styles (`style-src 'unsafe-inline'`), which xterm.js needs.
- Library facts in the plan (`os.Root`, `coder/websocket` origin check, a Go PAM binding, gopsutil without cgo, `smartctl -j`, `creack/pty`, `backdrop-filter` support) are written from memory. `PLAN.md` lists each one with the milestone where it gets checked.
- The CasaOS comparison in `PLAN.md` section 1b comes from CasaOS's public README, its two OpenAPI files and its route file names on GitHub. The source code and a running CasaOS were not read, so entries marked "name only" are guesses. Compatibility with CasaOS app manifests is not claimed.
- The plan makes no claim to follow any standard or specification.
- The security design (a small root broker, PAM login, one worker process per user) has had no review and no test. A user with `sudo` can read other users' files regardless of this app.
- The sensor tooltips (what "Package", "acpitz" or an NVMe "Composite" reading means) were written from memory, not from the driver documentation.
- Browser details noted in code comments (right-click event values, which shortcuts the browser keeps, which video formats play) were seen in Chrome only.
- The plan, mockup, code and tests were written by an AI assistant (Claude). The manual Chrome checks were also run by the assistant.

## Not affiliated with CasaOS or IceWhale

HomeServerManager is a separate project. It does not use CasaOS code, logos or assets. CasaOS is Apache-2.0 licensed.

## License

GPL-3.0, see [`LICENSE`](LICENSE).
