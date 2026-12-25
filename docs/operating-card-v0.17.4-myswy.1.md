# v0.17.4-myswy.1 upgrade card

Start from `v0.17.0-myswy.1` (`cd225f924e8f30ae6056b71ff46641e7d6d0b315`, ledger head `861_comment_delivery_obligation_agent_idx`, 879 pairs / 1,758 SQL files). Upstream is `v0.17.4` (`62f74502cde24882c5cced6ee8d96310112c1274`). Match the approved revision and restore evidence in MYS-3757, MYS-3759 and MYS-3758 to the release before scheduling maintenance.

## NAS server and database

1. Inventory services, ports, volumes, architecture, current digests, disk space, extensions, ledger, update controls, auth, CORS and object storage. Diff rendered Compose privately. Preserve JWT and verification secrets, keys, KMS access and encryption context. Pin both candidate images by digest and check their revisions. Verify the optional upstream collab image at `v0.17.4` separately if enabled.
2. Rehearse on an isolated restore with external effects disabled (using an existing `861` stop-write backup, or if only an `836` backup is retained, first upgrading an isolated copy with `v0.17.0-myswy.1` and saving `source861.dump` as the recovery baseline). Compare business counts, usage, attachment and upload-session associations, and the ordered ledger including timestamps. Restore the `861` backup to another new volume to verify recovery. For the approved cutover, drain tasks, suspend writes and take a verified final backup under an independent supervisor. Retain the old volume, images and configuration.
3. Check the archive digest and `build-info.txt`. From the extracted directory run `sha256sum -c binary.sha256 && sha256sum -c migrate-manifest.sha256`, then `DATABASE_URL="${RESTORED_DSN:?}" ./migrate up` twice on the rehearsal database. Repeat the verified procedure against the approved target during maintenance. Expect **181** then **0** additions, ledger rows growing from **879** to **1,060**, and numeric-ordered head `1058_project_member_chat_workspace_idx`. Preserve all 879 historical versions (`<= 861`) and their `applied_at` timestamps. Count full names, including historical duplicate prefixes (`020–128`). The package ships **1,060 pairs (2,120 SQL files)**. Stop on a foreign, mixed, out-of-order or incomplete ledger. Never edit `schema_migrations` rows.

| Upstream | Fork (+4) | Changes |
| --- | --- | --- |
| 858–862 | 862–866 | Secret scan tables and concurrent indexes, redundant `idx_task_usage_task_id` retirement |
| *(gap 863–867)* | *(gap 867–871)* | Reserved empty slots (unissued upstream) |
| 868–873 | 872–877 | Attachment issue-workspace index replacement, conditional trigram retirements (`pg_bigm` gated), inbox archived-by-issue index |
| *(gap 874–884)* | *(gap 878–888)* | Reserved empty slots (unissued upstream) |
| 885–1054 | 889–1058 | 21 redundant/unused index retirements, 98 legacy foreign-key drops bringing `public` schema to 0 FKs, batched hourly usage rollup, project workbench/member chat/channels, storage cleanup preview, Qoder cleanup, 2FA/passkeys/login challenges, wakeup change actor, claim rank index and `1058_project_member_chat_workspace_idx` |

**4-digit migration ordering (`999 → 1000`)**: Because this release crosses the 3-to-4-digit boundary, **never** use lexical `max(version)` or `LC_ALL=C sort` to inspect the head version (text comparison places `999_*` after `1058_*`). Always order by numeric prefix:

```sql
SELECT version
FROM schema_migrations
ORDER BY split_part(version, '_', 1)::int DESC, version DESC
LIMIT 1;
```

**Foreign-key removal and index verification**: This block drops 98 legacy foreign keys across individual single-table transactions (using short `lock_timeout` / `statement_timeout` fail-fast guards; `migrate down` intentionally does not restore dropped foreign keys), leaving `public` schema with **0** foreign keys. The 29 new concurrent index builds have per-version retry cleanup hooks in `server/cmd/migrate/main.go`. The 25 retired indexes include 3 conditional trigram drops (`874`, `875`, `876`) gated by `whenIndexUsable`: on databases without `pg_bigm` (standard self-host PG), those three migrations record as no-ops and keep the trigram fallback indexes intact.

On interruption, inspect blockers, ledger rows and invalid indexes before retrying the same migrator in a quiet window. After migration, verify:

- `ADMIN_DSN="${RESTORED_DSN:?}" HEAD_VERSION=1058 bash scripts/mys3116-schema-acceptance.sh` passes from the approved checkout.
- Zero rows from `SELECT indexrelid::regclass FROM pg_index WHERE NOT indisready OR NOT indisvalid OR NOT indislive`.
- Zero public foreign keys: `SELECT count(*) FROM pg_constraint WHERE contype = 'f' AND connamespace = 'public'::regnamespace` returns `0`.
- Compare against a fresh empty-DB init of the same candidate SHA (accounting only for optional `pg_bigm`-gated indexes if the extension differs).
- Recheck business baselines, image revisions, health, authenticated reads/writes, storage cleanup preview (`#13356`), `storage.KeyExt` unusual-filename upload/signed download (`#13749`), CLI upload/download hashes at 0, 50 and 100 MiB, empty-file fallback, a real Chromium transfer above the reverse-proxy body limit, CORS and staging cleanup.

## Daemon compatibility and order

| Daemon | Server | Checkpoint |
| --- | --- | --- |
| `v0.17.0-myswy.1` | Candidate (`v0.17.4-myswy.1`) | Verify registration, heartbeat, reconnect, task launch and both success/failure terminal reports during staged rollout. |
| Candidate (`v0.17.4-myswy.1`) | Candidate (`v0.17.4-myswy.1`) | Also verify WS one-shot server capabilities (`#13851`), server-announced run launch (`#13795`), claim first-turn context merge (`#13142`), remote safe self-restart with disconnect wait (`#13145`/`#13770`), `MULTICA_RUN_SCOPE` process-tree cleanup (`#13109`), and `#13627` per-owner task rate limiting. |
| Candidate (`v0.17.4-myswy.1`) | `v0.17.0-myswy.1` | Temporary mixed pair only. Registration, heartbeats and ordinary task execution/terminal reports work. The old server lacks WS capabilities announcement (`#13851`), server-announced run launch (`#13795`), remote daemon self-restart endpoints (`#13145`), and `#13627` owner-aggregated task buckets. |

Upgrade the **NAS server first**, then **1324**, **NAS** and **nasU24** daemons individually under independent supervision (never merge NAS and nasU24 tracking, and never self-stop an agent that supervises the switch). Verify the running binary path, service unit, user, profile and single fork update control source (`zzttzzmyswy/multica`). Drain active tasks before restart, preserve daemon identity and configuration, verify platform checksum and full revision, then confirm a single active daemon process, registration, heartbeats and one real task through terminal state. Pause rollout on failure and restore that daemon's previous binary and configuration.

## Runtime, process cleanup, self-restart, and rate-limit behavior changes

- **Process-tree cleanup (`#13109` / `MULTICA_AGENT_PROCESS_CLEANUP`)**: Upstream `#13109` tags every runtime launch with `MULTICA_RUN_SCOPE` and reaps the full descendant tree (including `setsid`/`nohup`/`&` children and stdio MCP servers) in `waitOwnedProcessTree` before `cmd.Wait()`. The default mode is `run` (full scope); set `MULTICA_AGENT_PROCESS_CLEANUP=group` only as an emergency rollback to leader process-group cleanup without cutting a new release. For Antigravity, the fork retains `CleanupRequired: true` and `TerminalObserved` so daemon cancellation waits synchronously for `waitOwnedProcessTree` and MCP directory removal before returning `cancelled` or launching a follow-up task, while removing the redundant polling tracker (`antigravity_cleanup*.go`). Real Linux `agy 1.6.4` requires no extra flags; upstream also enables `AGY_CLI_DISABLE_AUTO_UPDATE=true` (`#13466`), stable per-conversation MCP directories on resume (`#13596`), `${VAR}` MCP header resolution (`#13126`), and headless Linux file-token fallback (`#13669`).
- **Remote daemon self-restart (`#13145` / `#13770`)**: Runtimes UI can request a daemon self-restart, and the daemon drains/restarts safely with offline recovery wait. Ensure systemd/launchd supervision restarts the same pinned fork binary and no legacy updater timer downgrades it.
- **Per-owner task rate-limit bucketing (`#13627`)**: `RATE_LIMIT_API_TASK_PER_HOUR` now aggregates across all agents owned by the same owner within a workspace rather than bucketing per individual agent. All four hourly limits (`RATE_LIMIT_API_{PAT,SESSION,TASK,UNAUTHENTICATED}_PER_HOUR`) still default to `0` (unlimited). `RATE_LIMIT_API_ACTION` defaults to `enforce` (`observe` measures without rejecting; `off` disables). When enabled with Redis, clients receive `429 RATELIMITED` with `Retry-After` and limit headers; presign refusals do not trigger multipart fallback. Daemon registration and heartbeat remain on separate routes and authentication.

## Recovery

Keep writes suspended if database state is uncertain. The previous `v0.17.0-myswy.1` (`861`) migrator refuses a `1058` ledger before writing any statement. Because migrations `910–1030` drop 98 legacy foreign keys irreversibly (their `.down.sql` files do not recreate constraints), **image-only rollback against a `1058` database is unverified and unsupported**. For database rollback, restore the verified `861` backup into an independent new volume, validate the previous application (`v0.17.0-myswy.1`), configuration, permissions, representative data and a task, reconcile any post-backup writes, then switch connections. Preserve the original volume; never overwrite in place or downgrade migrations on a live database.
