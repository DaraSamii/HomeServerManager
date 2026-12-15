# HomeServerManager

State (2026-12-15): all five tabs work and are merged to main (PRs #4-#6). Issue #7 adds login, HTTPS and `install.sh` (one systemd user instance per Linux user, own port, app password made with `homeservermanager passwd`); PLAN.md section "M1 login" describes it and overrides the older PAM design.

Go: not in dnf (sudo needs a password), so Go 1.27.5 sits in `~/sdk/go1.27.5`. Use `export PATH=$HOME/sdk/go1.27.5/bin:$PATH`. Run: `make test` (no -race; also run `go test -race ./...`), `make run` (serves `127.0.0.1:18787`, override with `ADDR=`). The server refuses to start without a password file: run `XDG_CONFIG_HOME=<tmp> bin/homeservermanager passwd` once and use the same `XDG_CONFIG_HOME` for `make run`. Port 8787 may be taken on the dev machine by another gateway.

- UI is plain HTML/CSS/JS in `web/static` (css/, js/, vendor/xterm 6.0.0 MIT), embedded with go:embed: rebuild and restart the server after every static edit; sessions live in memory, so sign in again after a restart.
- Check the UI in Chrome, not headless Firefox (it races the first fetch). Do not screenshot Dara's real home folder or Trash; make a throwaway test folder and delete it after. Do not commit screenshots of real process data or real files.
- CSP: `default-src 'self'; style-src 'self' 'unsafe-inline'`. No inline scripts or `on*=` attributes; server text goes through `esc()` or textContent.
- Plan is the source of truth: PLAN.md. Update it when a decision changes; open questions are Q2-Q5, Q7-Q11, Q13-Q18.
- Decisions by Dara (2026-12-14): Go + Svelte, GPL-3.0, LAN only, self-signed TLS, only `dara` and `parsa`, (PAM replaced by per-user instances with an app password, 2026-12-15), CasaOS feature parity in milestones M7-M8 (Apps tab dropped 2026-12-14).
- README screenshots (`docs/screenshots/`): headless Brave (`~/opt/brave.com/brave/brave --headless=new --remote-debugging-port=9333 '--remote-allow-origins=*' --user-data-dir=<tmp>`) driven by a Node 22 CDP script at 1440x900, against a server started in `unshare --user --map-current-user --pid --fork --mount-proc` with a throwaway HOME, so only demo files and demo processes show. The old static mockup is `docs/mockups/index.html` (not in the README any more).
- Rules: no AI trailers in commits or PRs; work on `feat/<issue#>-...` or `fix/<issue#>-...` branches, never push main directly. Dara (2026-12-14): personal project, so issues, PRs, pushes to feature branches and merging PRs need no approval round-trip; still no force push; no claims of conformance to a standard or spec that was not read and checked.
