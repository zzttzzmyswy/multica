# v0.17.0-myswy.1 upgrade card

Start from `v0.16.1-myswy.1` (`d6e0fc013f48bb5fb7a9f9243240c4883d12888b`, ledger head `836_activity_log_status_changed_idx`). Upstream is `v0.17.0` (`1d0a81802feb37dd60091fd7c365a6035c1ed99e`). Match the approved revision and restore evidence in MYS-3607 and MYS-3608 to the release before scheduling maintenance.

## NAS server and database

1. Inventory services, ports, volumes, architecture, current digests, disk space, extensions, ledger, update controls, auth, CORS and object storage. Diff rendered Compose privately. Preserve JWT and verification secrets, keys, KMS access and encryption context. Pin both candidate images by digest and check their revisions. Verify the optional upstream collab image at `v0.17.0` separately.
2. Rehearse on an isolated restore with external effects disabled. Compare business counts, usage, attachment and upload-session associations, and the ordered ledger including timestamps. Restore the old backup to another new volume to verify recovery. For the approved cutover, drain tasks, suspend writes and take a verified final backup under an independent supervisor. Retain the old volume, images and configuration.
3. Check the archive digest and `build-info.txt`. From the extracted directory run `sha256sum -c binary.sha256 && sha256sum -c migrate-manifest.sha256`, then `DATABASE_URL="${RESTORED_DSN:?}" ./migrate up` twice on the rehearsal database. Repeat the verified procedure against the approved target during maintenance. Expect 19 then 0 additions and head `861_comment_delivery_obligation_agent_idx`. Preserve the 860 historical versions and timestamps. Count full names, including historical duplicate prefixes. The package has 879 pairs (1,758 SQL files). Stop on a foreign, mixed or incomplete ledger. Never edit version rows.

| Upstream | Fork | Changes |
| --- | --- | --- |
| 833–842 | 837–846 | Five issue deletion lookups, usage covering index, comment question fields, unsettled delegated failure index, skill visibility and status parking |
| 847–853 | 851–857 | Autopilot trigger lookup, comment delivery obligations with unique and due indexes, runtime rate limit lookup, schedule change timestamp and nullable parking compatibility |
| 856–857 | 860–861 | Obligation cleanup indexes by workspace/issue and agent |

The +4 mapping leaves 847–850 and 858–859 empty. Migrations 846 and 857 use a 2 s lock timeout and 10 s statement timeout for catalog changes on `issue_status` requiring ACCESS EXCLUSIVE. No table backfill is required. Check the enabled `trg_issue_status_parks_agent_disabled_at` trigger and nullable `COALESCE(parks_agent, key = 'backlog')` behavior. On interruption, inspect blockers, ledger and invalid indexes before retrying the same migrator in a quiet window. The 13 concurrent builds have retry cleanup hooks.

Run `ADMIN_DSN="${RESTORED_DSN:?}" HEAD_VERSION=861 bash scripts/mys3116-schema-acceptance.sh` from the approved checkout. Compare with a fresh install, including conditional objects. Require zero rows from `SELECT indexrelid::regclass FROM pg_index WHERE NOT indisready OR NOT indisvalid`. Recheck business baselines, image revisions, health, authenticated reads and writes. Compare CLI upload/download hashes at 0, 50 and 100 MiB, empty-file fallback, a real Chromium transfer above the proxy limit, CORS and staging cleanup.

## Daemon compatibility and order

| Daemon | Server | Checkpoint |
| --- | --- | --- |
| 0.16.1-myswy.1 | Candidate | Verify registration, heartbeat, reconnect and both terminal reports during staged rollout. |
| Candidate | Candidate | Also verify startup cleanup, environment snapshots and Pi/omp deferred cleanup confirmation. |
| Candidate | 0.16.1-myswy.1 | Temporary mixed pair only. Registration and ordinary task reports can work. The old server lacks the process-cleanup-confirmed endpoint and the new REST limiter. |

Upgrade the NAS server first, then **1324**, **NAS** and **nasU24** individually under independent supervision. Verify the running binary, user, profile and single fork update source. Drain before restart, preserve identity and configuration, check the platform checksum and full revision, then verify one active instance, registration, heartbeats and a real task through terminal state. Pause rollout on failure and restore that daemon's previous binary and configuration.

Managed Antigravity MCP requires `agy >= 1.5.31` for the built-in runtime. Upgrade any older offline client before using managed MCP. Print mode loads a private per-run `.agents/mcp_config.json` via `--add-dir`. Use stdio or Streamable HTTP with headers. Legacy SSE is omitted with a notice. Rename conflicts with global or working-directory entries before rollout. Check skill expansion, session resume, cancellation with active children and removal of temporary credentials. Use separate temporary directories for independent daemons on the same host because startup cleans matching directories.

The hourly limits `RATE_LIMIT_API_{PAT,SESSION,TASK,UNAUTHENTICATED}_PER_HOUR` each default to 0 (unlimited). Preserve defaults unless intentionally configured with Redis. `RATE_LIMIT_API_ACTION` defaults to `enforce`. Use `observe` to measure first or `off` to disable. Check the exposed limit headers and honor `Retry-After` on HTTP 429 `RATELIMITED`. A limited presign request must not trigger a multipart fallback. Daemon registration and heartbeat use separate authentication and routes.

## Recovery

Keep writes suspended if database state is uncertain. The previous migrator rejects the 861 ledger. For database rollback restore the verified 836 backup into a new volume, validate the previous application, configuration, permissions, representative data and a task, reconcile any later writes, then switch connections. Preserve the original volume. No in-place downgrade or unverified image-only rollback.
