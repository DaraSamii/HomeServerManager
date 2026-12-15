# HomeServerManager

State: plan and mockups plus M0 code on `feat/processes-tab` (Processes tab: `internal/metrics`, `internal/server`, `web/static`, `cmd/homeservermanager`). No login yet, so the server only listens on loopback.

Go: not in dnf (sudo needs a password), so Go 1.27.5 sits in `~/sdk/go1.27.5`. Use `export PATH=$HOME/sdk/go1.27.5/bin:$PATH`. Run: `make test`, `make run`. Port 8787 may be taken on the dev machine by another gateway; use `-addr 127.0.0.1:18787`. Headless Firefox screenshots race the first fetch of the live Processes tab, so check it in Chrome. Do not commit screenshots of real process data.

- Plan is the source of truth: PLAN.md. Update it when a decision changes; open questions are Q2-Q5, Q7-Q11, Q13-Q18.
- Decisions by Dara (2026-12-14): Go + Svelte, GPL-3.0, LAN only, self-signed TLS, only `dara` and `parsa`, real Linux accounts via PAM, CasaOS feature parity in milestones M7-M8 (Apps tab dropped 2026-12-14).
- Mockup screenshots: `firefox --headless --window-size=1440,900 --screenshot out.png "file://$PWD/docs/mockups/index.html#dash"` (tabs: dash files term set login; Files also takes `?hidden=1&menu=bg|item|new`).
- Rules: no AI trailers in commits or PRs; work on `feat/<issue#>-...` branches, never push main without Dara; no claims of conformance to a standard or spec that was not read and checked.
