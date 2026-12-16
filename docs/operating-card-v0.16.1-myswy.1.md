# v0.16.1-myswy.1 upgrade card

Start from `v0.14.1-myswy.3` (`a919e2a4860f5e4def67618567cb7e73127d585c`). The upstream release is `v0.16.1` (`c0409c2666eeb36b8f8cad3ff52a5b09aa55f31b`). Match the accepted revision and rehearsal evidence in MYS-3550 and MYS-3549 to the published release before scheduling maintenance.

## NAS server and database

1. Record actual services, ports, volumes, image digests, free space, database extensions and ledger, object storage, CORS, authentication and update controls. Diff the rendered Compose configuration privately. Preserve JWT and verification secrets, wrapped keys, KMS access and encryption context. Pin both release images by digest and verify architecture and revision. If enabled, check the optional upstream collab image at v0.16.1 separately.
2. Drain tasks and suspend writes. Have an independent supervisor take and verify a final backup. Keep the old volume, images and configuration. Rehearse on an isolated restore with external effects disabled. Record representative data, usage totals, attachment/session associations and the ordered ledger including timestamps. Test restoration to a second new volume for rollback.
3. Check both manifests with `sha256sum -c binary.sha256 && sha256sum -c migrate-manifest.sha256`. From the extracted directory run `DATABASE_URL="$RESTORED_DSN" ./migrate up` twice. Expect 54 then 0 additions, ending at `836_activity_log_status_changed_idx`. Upstream 779–832 occupy 783–836. All prior versions through 782 and their timestamps must stay intact. Stop on foreign, mixed or incomplete ledgers. Never rewrite version rows.
4. Run `ADMIN_DSN="$RESTORED_DSN" HEAD_VERSION=836 bash scripts/mys3116-schema-acceptance.sh`. Check all indexes for readiness and validity, pinned comments, folder hierarchy, document visibility, MCP OAuth, Lark, CLI login codes and the business baselines. Compare conditional objects with a fresh install.
5. Migration 828 builds the unique active-agent name index concurrently. Migration 829 drops the old workspace-wide constraint under an exclusive lock with a 2 s lock timeout and a 10 s statement timeout. Migration 830 is a forward no-op. If interrupted, inspect locks, ledger and invalid indexes before retrying the same runner in a quiet window. The rollback index build in 830 down fails when archived and active names overlap.
6. After approval, repeat the verified procedure under maintenance on NAS. Validate backend and web revisions, health, signed-in reads and writes, and object storage. Compare CLI download hashes for 0, 50 and 100 MiB. Confirm empty-file fallback, a Chromium upload above the proxy limit, CORS and eventual staging cleanup in an isolated workspace.

## Daemon compatibility and order

| Daemon | Server | Upgrade checkpoint |
| --- | --- | --- |
| 0.14.1-myswy.3 | Candidate | Keep the per-runtime heartbeat path available during rollout. Verify registration, lease renewal and terminal reports. |
| Candidate | Candidate | Check WebSocket acknowledgements and terminal reports. HTTP fallback groups runtimes and honors the server interval. Verify reconnect and retry recovery. |
| Candidate | 0.14.1-myswy.3 | Check legacy heartbeat fallback, claim and both terminal outcomes. Use only as a temporary mixed pair. |

Check terminal states in the task runs API and the queue. The candidate server removes redundant task completion and failure activities (upstream #12704). A missing activity row alone does not indicate a failed handoff.

Upgrade the NAS server first. Drain and update **1324**, **NAS** and **nasU24** individually in that order. Keep the supervisor independent of each service. Verify each running path, user, profile, old version and single fork updater first. Preserve registration and configuration. Check the platform archive checksum, restart while idle and confirm the full revision, registration, heartbeat, task completion and absence of duplicate processes before proceeding. Pause on failure and restore that daemon's prior binary and configuration.

## Recovery

If the database state is unclear, keep writes stopped and retain evidence. The previous migrator rejects the new ledger. Restore the verified 782 backup on a new volume, verify the old application with its original configuration, permissions, representative data and a task, reconcile post-backup writes, then switch connections. Keep the original volume intact. Do not downgrade in place or assume an image-only rollback is safe.
