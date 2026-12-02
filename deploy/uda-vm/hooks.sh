#!/bin/sh
# uda-updatesop hooks for uda-glance on uda-vm. Run by updatesop in project_dir
# (/home/runzi/uda-glance) as `sh updatesop/source/deploy/uda-vm/hooks.sh <phase>`.
# Glance keeps no data: the backup is the compose file and the live config, so a rollback also
# brings back the config that the previous build ran with.
set -eu

case "${1:-}" in
  preflight)
    if [ ! -s config/glance.yml ]; then echo glance_config_missing; exit 1; fi
    echo ok
    ;;
  backup)
    : "${UPDATESOP_BACKUP_DIR:?}"
    cp -p compose.yaml "$UPDATESOP_BACKUP_DIR/compose.copy.yaml"
    tar -cf "$UPDATESOP_BACKUP_DIR/config.tar" config assets
    ;;
  verify)
    curl -sf http://127.0.0.1:18240/api/healthz > /dev/null
    # Through the gateway's address only: any other source is refused.
    test "$(curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:18240/)" = 200
    ;;
  restore)
    : "${UPDATESOP_BACKUP_DIR:?}"
    test -s "$UPDATESOP_BACKUP_DIR/config.tar"
    tar -xf "$UPDATESOP_BACKUP_DIR/config.tar"
    ;;
  *)
    echo "usage: hooks.sh preflight|backup|verify|restore" >&2
    exit 2
    ;;
esac
