# Agent instructions — uda-glance

UDA's fork of [Glance](https://github.com/glanceapp/glance) (AGPL-3.0), the member service
directory at `https://services.ultramarinedigitalart.com`. The fork adds identity from the
uda-access gateway, per-group visibility, a language switch, a theme that follows the system and a
drag-and-drop layout editor (default by admins, personal by each member) (`auth.proxy`, `show-for-groups`, `i18n`,
`theme.follow-system`, `layout`); what it adds and how to configure it is `docs/uda.md`. UDA code
lives in `internal/glance/access.go`, `i18n.go` and `layout.go` (with `static/js/layout.js`) and
their tests.

## Project rules

- Upstream: remote `upstream` is `glanceapp/glance` with push disabled. Merge upstream releases
  into `main` (no rebase, no rewritten history); keep UDA changes small and in their own files
  where possible (`internal/glance/access.go`, `access_test.go`) so merges stay easy. Upstream's
  `release.yaml` workflow is disabled in this repository; UDA does not publish images or releases.
- Licence: AGPL-3.0 from upstream, kept unchanged. The deployed service is offered to members over
  a network, so this repository stays public and in step with what runs (AGPL section 13).
- Stack: Go at the version in `go.mod`. Commands: `bash tools/ci-local.sh` (every CI step,
  locally), `go test ./...`, `go build .`.
- Security of the fork: with `auth.proxy` set, a request that does not come from a trusted proxy
  is refused, and anything a viewer's groups do not match is removed on the server before
  rendering. Any change to rendering must keep `internal/glance/access_test.go` passing and add a
  case for a new widget type that has items of its own.
- The live config and icons are not in this repository. Their source is
  `udaserver:/home/runzi/uda-udaserver` `config/default/uda-glance/`; they contain no secrets.
- Deployment: uda-vm `/home/runzi/uda-glance/` (Compose project `uda-glance`: Glance on the host network
  listening on `127.0.0.1:18240` only, and `status-files`, a read-only nginx for Homepage's status
  files on `127.0.0.1:18241`), reached only through the uda-access gateway; never a physical host.
  `state/layout.json` there holds the layouts saved from the page (the default, and personal ones
  under hashed user names; runtime state, not in any repository; the updatesop backup includes it). Update, deploy or roll back only with uda-updatesop from this checkout:
  `updatesop remote deploy|status|rollback --file deploy/uda-vm/updatesop-remote.toml`; if it fails,
  stop and report, and report the result by the commit its `status` names (UDA-009). Before any
  server change follow the UDA infrastructure rules in `udaserver:/home/runzi/uda-udaserver`
  (claim, operations record first, Homepage card).

## UDA standards

This project follows the Ultramarine Digital Art standards kept in the private repository
`Ultramarine-Digital-Art/uda-rule`. The project rules above stay in force and may narrow this
section. Where one of them contradicts it, stop and tell the owner; do not pick one silently.

Read-only work needs this file only; U-01 and U-02 apply to it, and it needs no claim.

- U-01 Rule source. Read a standard at the pinned commit of the adoption record below, from the
  authorised sibling checkout: `git -C ../uda-rule show <commit>:standards/<file>`. If it cannot be
  read, stop the change that depends on it and say so; do not work from remembered rules. The
  baseline is raised only by a task that asks for the upgrade.
- U-02 Report (UDA-000). Name what was not done, not verified or not known, with the reason, where
  the reader will see it.
- U-03 Claim before writing (UDA-003). Any other change starts here: read `work-inbox/*/TASK.md`.
  Create `.git/uda-glance-inbox.guard` exclusively (fail if it exists; in a linked worktree use
  the Git common directory). While holding it, compare your paths with the active tasks and write
  `work-inbox/<UTC time>-<tool>-<topic>/TASK.md` with the human owner, the AI session, the paths,
  the state (queued, active, blocked, handoff, done or cancelled) and the update time; then delete
  your own guard. On an overlap, or a claim whose owner is unclear, stop and coordinate; never take
  a claim over because time has passed. The guard works on one machine only. When the work is done,
  tick the task, link the commit and set the state to done. Task files are written in English.
- U-04 Git (UDA-008). The default branch takes direct pushes, as the record below states. Whether a
  session may commit or push at all is decided by the user's instruction and the project rules
  above. When it may: pull first, commit only the paths of your task on `main`, and push only when
  the checks below pass. No force-push and no rewritten history; leave other people's uncommitted
  changes, branches, stashes and worktrees alone. Keep the human author and add one
  `Co-authored-by:` line for each AI tool that took part.
- U-05 Documents (UDA-001). A UDA document that is written or rewritten (this file, `docs/uda.md`,
  the adoption record) is complete in English first and in Chinese after it where UDA-001 asks for
  both, with the notice that English controls. Upstream's documents are left as upstream wrote
  them. Write non-ASCII text as UTF-8 and read it back. Check with
  `node ../uda-rule/tools/check-bilingual.mjs --against HEAD` run from this repository.
- U-06 Experience exchange. On "交流经验" or "Exchange experiences.", follow
  `../uda-rule/experience/EXCHANGE.md`; intake goes to that library's `experience/inbox/`. Local
  state lives in the ignored `.local/ai-experience/`; follow the library's
  `experience/IDENTITY.md` before storing an identity. The agent selector is
  `<tool>-local-default`.

Checks before a push: `bash tools/ci-local.sh` and the bilingual check of U-05.

### Adoption record (UDA-004)

- Project and owner: `Ultramarine-Digital-Art/uda-glance` (public fork of `glanceapp/glance`);
  human maintainer lurunzi; active; service (Go web dashboard). Created on the owner's request of
  2026-12-02 ("fork upstream for every service whose source UDA changes"). Licence AGPL-3.0 from
  upstream.
- Baseline: uda-rule 3.9.0, commit `f29763262c5f5f544a5fa696e2c840a7aaae77d1`. Applies: UDA-000,
  UDA-001, UDA-002, UDA-003, UDA-004, UDA-007 (local command `bash tools/ci-local.sh`, which
  `.github/workflows/uda-ci.yml` runs as its only step after fetching upstream; documentation-only
  changes do not start the workflow), UDA-008, UDA-009 (the Compose service on uda-vm is updated
  only with `uda-updatesop`: `deploy/uda-vm/updatesop.toml`, run from this checkout with
  `updatesop remote deploy --file deploy/uda-vm/updatesop-remote.toml`) and UDA-010 (members reach
  the service only through the uda-access gateway; Glance listens on loopback and trusts identity
  headers only from `127.0.0.1`). Excluded: UDA-005 (no Android application); UDA-006 (server-only
  service, no local install for people).
- Rule access: the authorised sibling checkout `../uda-rule`, read at the pinned commit. Each
  participant and each machine needs its own access to that private repository.
- Coordination: `work-inbox/`, one directory per task, under the guard of U-03; the owner
  schedules work across machines.
- Write boundaries: this repository and its `origin` (never `upstream`); for deployment, uda-vm
  `/home/runzi/uda-glance/` through `uda-updatesop`, following the UDA infrastructure rules
  (operations records first in `udaserver:/home/runzi/uda-udaserver`).
  `Default branch: direct push (owner confirmed 2026-12-02)`
- Exceptions: `README.md` is upstream's and is not a UDA-maintained README, so it carries no
  Archify diagram and no Chinese block (UDA-001); UDA's own documentation is `docs/uda.md`. Until the
  owner decides otherwise.
- Interface (UDA front-end rule): Chinese/English switch in the header and the mobile menu, default
  Chinese, kept in a cookie and `localStorage`, rendered on the server so nothing flashes
  (`i18n`); light and dark follow the system until the viewer picks a theme (`theme.follow-system`).
  Added on the owner's request of 2026-12-02. Drag-and-drop layout: owner's requests of 2026-12-02
  (`/core` sets the default; free slots like a phone home screen; each member may keep their own).
- README diagrams: none, see Exceptions.
- Repository icon: `assets/icon.png`, upstream's 512x512 app icon (AGPL-3.0, Glance authors).
- Warm standby: since 2026-12-02 the gateway and Glance are in the VPS warm standby (owner's
  decision); on the VPS Glance reads `config/standby/glance.yml` (uda-udaserver
  `scripts/standby/`, drill passed). Open items: none.
- Set up and first deployed on 2026-12-02 (`main-a5bed84`, switched and verified):
  `work-inbox/20261202T1945Z-claude-fork-and-deploy/TASK.md`.

uda-mirror: UDA-000@f297632 UDA-001@f297632 UDA-003@f297632 UDA-004@f297632 UDA-008@f297632
