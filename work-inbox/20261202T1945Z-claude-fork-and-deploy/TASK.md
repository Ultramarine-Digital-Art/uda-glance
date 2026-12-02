# Fork Glance for UDA and deploy it on uda-vm

- Human owner: lurunzi
- AI session: Claude Code (Opus 5.5), Orca workspace uda-udaserver/NetBird
- Paths: whole repository (initial set-up); uda-vm `/home/runzi/uda-glance/`
- State: active
- Updated: 2026-12-02T19:55Z

## Steps

- [x] Fork `glanceapp/glance` to `Ultramarine-Digital-Art/uda-glance`; upstream push disabled
- [x] `auth.proxy` and `show-for-groups` with tests (`internal/glance/access*.go`)
- [x] UDA adoption files, local CI, uda-vm deployment files
- [ ] Disable upstream `release.yaml` in this repository
- [ ] First deployment with uda-updatesop and gateway entry (claimed in uda-udaserver
      `reports/work-claims/20261202T1945Z-claude-services-glance.md`)
