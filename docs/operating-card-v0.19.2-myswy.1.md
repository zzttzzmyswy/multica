# v0.19.2-myswy.1 upgrade card

Start from `v0.17.4-myswy.2` (`3a6a7adb0d8f47d53872904d598ac5841857ef69`, ledger head `1058_project_member_chat_workspace_idx`, 1,060 pairs / 2,120 SQL files; server and schema baseline identical to `v0.17.4-myswy.1`). Upstream is `v0.19.2` (`88c2c27dfcafa429ed3a039a801a4921a18b630f`, spanning `v0.18.0`, `v0.19.0`, `v0.19.1`, and `v0.19.2`). Match the approved revision, image digests, and isolated restore rehearsal evidence to the published release before scheduling maintenance.

## Server and database

1. Inventory running services, ports, volumes, architecture, current digests, free disk space on the PostgreSQL data filesystem, installed extensions, migration ledger, update controls, auth, CORS, and object storage. Diff the rendered Compose configuration privately. Preserve JWT and verification secrets, encryption keys, KMS access, and encryption context. Pin both candidate images by immutable digest (`ghcr.io/zzttzzmyswy/multica-backend@sha256:...` and `ghcr.io/zzttzzmyswy/multica-web@sha256:...`) and verify their embedded revisions.
2. Rehearse on an isolated restore with external effects disabled (`--network none --read-only` or equivalent isolated container without production object storage, KMS, or outbound notifications). Use an existing `1058` stop-write backup; if only an earlier verified stop-write backup (such as `861`) is archived, first upgrade an isolated copy with `v0.17.4-myswy.1` to `1058` and save a clean `source1058.dump` baseline before testing `1058 -> 1090`. Record PostgreSQL version, extensions, ordered ledger checksum (`version`, `applied_at`), public foreign-key count (`0`), index count, business counts, usage rollup baseline, and sanitized `workspace_share_link` baseline counts (total rows, active rows, active rows created before `2026-11-29 00:00:00+00`, rows without `expires_at` or `max_uses`). Restore the `1058` backup into a separate new volume to verify recovery. For the approved cutover, drain active tasks, suspend writes, and take a verified final `1058` backup under an independent supervisor. Retain the previous volume, images, and configuration.
3. Verify the static `migrate` archive digest and `build-info.txt`. From the extracted directory run `sha256sum -c binary.sha256 && sha256sum -c migrate-manifest.sha256`, then run `DATABASE_URL="${RESTORED_DSN:?}" ./migrate up` **twice** on the rehearsal database (and repeat the verified procedure on the approved target during maintenance). Expect **32** then **0** additions, ledger rows growing from **1,060** to **1,092**, and numeric-ordered head `1090_task_usage_hourly_agent_lookup`. All 1,060 historical versions (`<= 1058`) and their `applied_at` timestamps must remain byte-for-byte unchanged, and historical empty slots (`847–850`, `858–859`, `867–871`, `878–888`) must remain empty. Count full names, including historical duplicate prefixes (`020–128`). The package ships **1,092 pairs (2,184 SQL files)**. Stop on any foreign, mixed, out-of-order, or incomplete ledger. Never edit `schema_migrations` rows.

| Upstream | Fork (+4) | Changes |
| --- | --- | --- |
| 1055–1058 | 1059–1062 | Sub-issue delivery events (`changed`/`ran`) and validated check constraint, `issue.status_changed_at`, unstaged sibling filter in `effective_issue_blocker` |
| 1059–1066 | 1063–1070 | Concurrent indexes for unread run comment lookup (`comment.source_task_id`), browser push subscriptions (`browser_push` + 2 concurrent indexes), failed webhook dedupe, agent-authored comment/issue/task lookup (3 concurrent indexes) |
| 1067–1070 | 1071–1074 | Storage/entitlement overage per-limit notification tracking, user account suspension columns, **share link code hashing & bounds (`1073_share_link_code_hash`)** + unique concurrent index (`1074_share_link_code_hash_uidx`) |
| 1071–1076 | 1075–1080 | Unused-attachment cleanup preview support, concurrent index on `app_action_request`, member join source, revoked workspace invitation status, `user_acquisition` table and concurrent index |
| 1077–1082 | 1081–1086 | Two-factor run protection (`two_factor_policy`, `two_factor_policy_change`, `two_factor_grant` + concurrent index), scheduled verification code send tracking + concurrent index, channel binding token `user_name`, `agent_instruction_change` approval table |
| 1083–1086 | 1087–1090 | Dirty-agent hourly usage recompute (`rollup_task_usage_hourly_batch`), concurrent normalized issue title index, local PR reporter column, and `1090_task_usage_hourly_agent_lookup` |

**4-digit migration ordering**: Never use lexical `max(version)` or `LC_ALL=C sort` to inspect the head version. Always order by numeric prefix:

```sql
SELECT version
FROM schema_migrations
ORDER BY split_part(version, '_', 1)::int DESC, version DESC
LIMIT 1;
```

**Irreversible in-place data mutation (`1073_share_link_code_hash`)**: Migration `1073_share_link_code_hash` (upstream `1069_share_link_code_hash`) performs an irreversible in-place update on `workspace_share_link`:

- Active share links created before `2026-11-29 00:00:00+00` are deactivated (`is_active = false`).
- Remaining active share links with `code_hash IS NULL` receive a SHA-256 `code_hash`, have `expires_at` backfilled to `now() + 7 days` if unset and capped at `now() + 30 days`, and have `max_uses` backfilled to `use_count + 100` if unset.
- `migrate down` intentionally does **not** restore deactivated links or original expiry/use limits, and refuses to roll back while any `code_sealed` rows exist (`agent_secrets decrypt` is required before any down migration).

**Concurrent indexes and lock-timeout hardening**: The 32 new migrations add **0** foreign keys (public schema stays at `0` FKs) and **13** new `CREATE INDEX CONCURRENTLY` builds (`1063, 1065, 1066, 1067, 1068, 1069, 1070, 1074, 1076, 1080, 1082, 1085, 1088`), each registered in `concurrentIndexCleanups` in `server/cmd/migrate/main.go` so an interrupted build cleans up any `INVALID` leftover automatically on retry. The migrator also integrates advisory lock wait and concurrent index DDL timeout handling (`acquireMigrationLock` / `execConcurrentIndexDDL`) while preserving the pre-write allowlist ledger guard.

On interruption, inspect blockers, ledger rows, and invalid indexes before retrying the same migrator in a quiet window. After migration, verify:

- `ADMIN_DSN="${RESTORED_DSN:?}" HEAD_VERSION=1090 bash scripts/mys3116-schema-acceptance.sh` passes from the approved checkout.
- Zero rows from `SELECT indexrelid::regclass FROM pg_index WHERE NOT indisready OR NOT indisvalid OR NOT indislive`.
- Zero public foreign keys: `SELECT count(*) FROM pg_constraint WHERE contype = 'f' AND connamespace = 'public'::regnamespace` returns `0`.
- Compare against a fresh empty-DB init of the same candidate SHA (accounting only for optional `pg_bigm`-gated indexes if the extension differs).
- Recheck sanitized `workspace_share_link` before/after counts, business baselines, image revisions, health, authenticated reads/writes, storage quota overage notification, unused-attachment `storage_cleanup_preview`, project-chat direct upload scoping, HTTP security headers (confirming CORS and presigned S3 PUT are unaffected), CLI upload/download hashes at 0, 50, and 100 MiB, empty-file fallback, a real Chromium transfer above the reverse-proxy body limit, and staging cleanup.

## Daemon compatibility and upgrade order

| Daemon | Server | Checkpoint |
| --- | --- | --- |
| `v0.17.4-myswy.1` / `.2` | Candidate (`v0.19.2-myswy.1`) | Verify high-concurrency multi-agent registration, heartbeat, reconnect, task launch, and both success/failure terminal reports during staged rollout. |
| Candidate (`v0.19.2-myswy.1`) | Candidate (`v0.19.2-myswy.1`) | Also verify WS poll-backoff reconnect, live model discovery, remote safe self-restart, two-factor run protection & agent instruction change confirmation (off by default, enforced when enabled), and Antigravity stdin prompt delivery / process-tree cleanup. |
| Candidate (`v0.19.2-myswy.1`) | `v0.17.4-myswy.1` / `.2` | Temporary mixed pair only. Registration, heartbeats, and ordinary task execution/terminal reports work. The older server lacks the new two-factor run protection endpoints, agent instruction change approval routes, and live model discovery extensions. |

Upgrade the **server first**, then upgrade each host's daemon individually under independent supervision (never merge distinct host instances and never stop the daemon supervising the cutover). Verify the running binary path, service unit, user, profile, and single fork update source (`zzttzzmyswy/multica`). Drain active tasks before restart, preserve daemon identity and configuration, verify platform checksum and full revision, then confirm a single active daemon process, registration, heartbeats, and one real task through terminal state. Pause rollout on failure and restore that daemon's previous binary and configuration.

## Runtime, updater, security, and behavior changes

- **Self-hosted release source and updater**: Every distribution release is published as a `prerelease: true` tag (`vX.Y.Z-myswy.N`) on `zzttzzmyswy/multica`. The updater preserves `ReleaseRepository = "zzttzzmyswy/multica"`, GitHub release-list discovery for `-myswy.N` prereleases (never depending on `/releases/latest` redirects), `BrewInstallBlockedError`, and `MULTICA_RELEASE_API_BASE_URL` / `MULTICA_RELEASE_DOWNLOAD_BASE_URL` mirror overrides, while integrating pre-download install-directory writability checks (`checkUpdateDirWritable`).
- **Antigravity runtime (`agy`)**: Prompts are now delivered via stdin using `--input-format stream-json` rather than command-line `-p` (avoiding argv length limits and process-list exposure), alongside managed Stop hook recovery for whitespace-only direct-chat turns, duplicate MCP name tolerance, headless Linux file-token fallback when Secret Service lacks a default/login collection, cached model validation skipping redundant `agy models` probes, truncated network error retry, subagent tool-call counting, and interim narration exclusion. The fork retains `CleanupRequired: true` and `TerminalObserved` synchronous cancellation handover.
- **Two-factor run protection and agent instruction changes**: Both protections are off by default for existing workspaces and introduce no regression when unconfigured. When enabled, protected runtime executions and agent instruction edits require explicit confirmation before proceeding.
- **Storage, cleanup, and HTTP security headers**: Direct uploads align with storage quota overage notifications to owners/admins, unused-attachment detection in `storage_cleanup_preview`, project-chat session scoping (blocking archived project chats and returning actor-bound revocable proxy download URLs for project-chat attachments), `LocalStorage` strict upload-directory containment, migrated local-key preservation on S3, and standard HTTP hardening headers.
- **Inline math rendering**: Strict single-dollar inline math support without currency false positives is preserved across markdown, editor, and rich-content views.

## Recovery

Keep writes suspended if database state is uncertain. The previous `v0.17.4-myswy.1` (`1058`) migrator refuses a `1090` ledger before executing any statement. Because `1073_share_link_code_hash` mutates `workspace_share_link` rows irreversibly in place (and its `.down.sql` does not restore deactivated links or original expiry/use bounds), **image-only rollback against a `1090` database is unsupported**. For database rollback, restore the verified `1058` stop-write backup into an independent new volume, validate the previous application (`v0.17.4-myswy.2` / `v0.17.4-myswy.1`), configuration, permissions, `workspace_share_link` state, representative data, and a task, reconcile any post-backup writes, then switch connections. Preserve the original volume; never overwrite in place or downgrade migrations on a live database.
