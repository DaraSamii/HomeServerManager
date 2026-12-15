# HomeServerManager

A planned web UI for a Debian/Ubuntu home server: a glass-style dashboard, a file manager, a process monitor, a browser terminal and settings. Two people, Dara and Parsa, sign in with their own Linux accounts on the local network and see only their own files.

## Status: plan, mockups, and one working tab (Processes)

The Processes tab is real code: a Go server reads `/proc` every 2 s and a plain HTML/JS page shows the table (search, tree view, sortable columns, Terminate/Kill/Stop/Continue/Hang Up/Interrupt, nice). **There is no login yet, so the server refuses to listen on anything but loopback.** It only controls processes of the Linux user that runs it. The KDE System Monitor feature list was written from memory. Tested: Go unit tests (`make test`) and a manual run in Chrome on Fedora; not tested on Debian/Ubuntu or arm64.

```
make run        # serves http://127.0.0.1:8787/#proc
```

- [`PLAN.md`](PLAN.md): goals, architecture, security model, milestones, open questions.
- [`docs/mockups/`](docs/mockups): a static HTML mockup (`index.html`) and screenshots. All numbers in it are made up.

| Dashboard | Login |
|---|---|
| ![dashboard](docs/mockups/dash.png) | ![login](docs/mockups/login.png) |
| ![files](docs/mockups/files.png) | ![files with right-click menu](docs/mockups/files-menu.png) |

## What is not checked yet

- Nothing has been built, run on a server or tested. The mockup was only looked at in headless Firefox screenshots.
- Library facts in the plan (`os.Root`, `coder/websocket` origin check, a Go PAM binding, gopsutil without cgo, `smartctl -j`, `creack/pty`, `backdrop-filter` support) are written from memory. `PLAN.md` lists each one with the milestone where it gets checked.
- The CasaOS comparison in `PLAN.md` section 1b comes from CasaOS's public README, its two OpenAPI files and its route file names on GitHub. The source code and a running CasaOS were not read, so entries marked "name only" are guesses. Compatibility with CasaOS app manifests is not claimed.
- The plan makes no claim to follow any standard or specification.
- The security design (a small root broker, PAM login, one worker process per user) has had no review and no test. A user with `sudo` can read other users' files regardless of this app.
- The plan and mockup were written with AI assistance (Claude).

## Not affiliated with CasaOS or IceWhale

HomeServerManager is a separate project. It does not use CasaOS code, logos or assets. CasaOS is Apache-2.0 licensed.

## License

GPL-3.0, see [`LICENSE`](LICENSE).
