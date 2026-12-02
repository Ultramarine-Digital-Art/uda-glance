# Fork Glance for UDA and deploy it on uda-vm

- Human owner: lurunzi
- AI session: Claude Code (Opus 5.5), Orca workspace uda-udaserver/NetBird
- Paths: whole repository (initial set-up); uda-vm `/home/runzi/uda-glance/`
- State: done
- Updated: 2026-12-02T20:25Z

## Steps

- [x] Fork `glanceapp/glance` to `Ultramarine-Digital-Art/uda-glance`; upstream push disabled
- [x] `auth.proxy` and `show-for-groups` with tests (`internal/glance/access*.go`)
- [x] UDA adoption files, local CI, uda-vm deployment files
- [x] Disable upstream `release.yaml` in this repository (disabled_manually)
- [x] First deployment with uda-updatesop: `main-a5bed84`, switched and verified; gateway entry
      `https://services.ultramarinedigitalart.com` (uda-access `32880fb`); record uda-udaserver `8bd7353`
      `运维/2026-12-02-成员服务目录services上线.md`

## Not covered

- Per-group view with real member sign-ins (owner); covered by tests and header requests on uda-vm.
- Glance and the gateway are not in the VPS warm standby (owner decision).
