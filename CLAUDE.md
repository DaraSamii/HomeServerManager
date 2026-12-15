# HomeServerManager

State: planning only (PLAN.md, docs/mockups). No code, Go not installed on the dev machine (Fedora; `sudo dnf install golang` when M0 starts).

- Plan is the source of truth: PLAN.md. Update it when a decision changes; open questions are Q2-Q5, Q7-Q11, Q13-Q18.
- Decisions by Dara (2026-12-14): Go + Svelte, GPL-3.0, LAN only, self-signed TLS, only `dara` and `parsa`, real Linux accounts via PAM, CasaOS feature parity in milestones M7-M8 (Apps tab dropped 2026-12-14).
- Mockup screenshots: `firefox --headless --window-size=1440,900 --screenshot out.png "file://$PWD/docs/mockups/index.html#dash"` (tabs: dash files term set login; Files also takes `?hidden=1&menu=bg|item|new`).
- Rules: no AI trailers in commits or PRs; work on `feat/<issue#>-...` branches, never push main without Dara; no claims of conformance to a standard or spec that was not read and checked.
