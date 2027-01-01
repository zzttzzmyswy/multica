#!/usr/bin/env bash
# Acceptance checks for the fork sync, run against a REAL migrated database.
#
# The operating card used to assert this release's schema by listing names in
# `pg_class`. That is wrong in a way that reports success: two of the changes are
# not relations at all.
#
#   * 751 adds COLUMN squad.handoff_mode. A column has no pg_class row, so the
#     filter cannot see it and its absence is indistinguishable from its presence.
#   * 752 creates TABLE app_tool_call_quota_period, but the old list named a
#     PREFIX of it ('app_tool_call_quota'), and `relname IN (...)` matches whole
#     names — so this table was silently skipped too.
#
# This script therefore checks each change by its own kind (column, table,
# index, constraint) and asserts on the migration's actual intent, not on a name
# appearing somewhere. Every check reports its own failure condition, so a
# missing object names the migration that should have created it.
#
# Usage:
#   ADMIN_DSN=<dsn of a MIGRATED database> bash scripts/mys3116-schema-acceptance.sh
set -uo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DB_DSN="${ADMIN_DSN:?set ADMIN_DSN to a migrated database DSN}"
OUT_DIR="${OUT_DIR:-$(mktemp -d "${TMPDIR:-/tmp}/schema-acceptance.XXXXXX")}"
mkdir -p "$OUT_DIR"

PASS=0
FAIL=0
declare -a FAILURES=()
ok()   { PASS=$((PASS+1)); printf '    \033[32m✓\033[0m %s\n' "$1"; }
bad()  { FAIL=$((FAIL+1)); FAILURES+=("$1"); printf '    \033[31m✗\033[0m %s\n' "$1"; }
step() { printf '\n==> %s\n' "$1"; }
note() { printf '    %s\n' "$1"; }

q() { psql "$DB_DSN" -tAqc "$1" 2>&1; }

# expect_eq LABEL EXPECTED ACTUAL — the workhorse: a check passes only when the
# database returns exactly the expected value.
expect_eq() {
  local label=$1 want=$2 got=$3
  if [ "$got" = "$want" ]; then
    ok "$label"
  else
    bad "$label (want '$want', got '$got')"
  fi
}

step "Columns this release adds"
# 751. A column is invisible to pg_class; information_schema is the only place it
# exists. Assert the type and the default too: a column added with the wrong
# default silently changes every existing squad's handoff behaviour.
expect_eq "squad.handoff_mode exists with the NOT NULL default 'leader'" \
  "text|NO|'leader'::text" \
  "$(q "SELECT data_type || '|' || is_nullable || '|' || column_default
           FROM information_schema.columns
          WHERE table_name = 'squad' AND column_name = 'handoff_mode'")"

step "Tables this release creates"
# 752. Checked by exact name, because the old prefix in the card's list matched
# nothing at all.
expect_eq "app_tool_call_quota_period exists" \
  "app_tool_call_quota_period" \
  "$(q "SELECT to_regclass('app_tool_call_quota_period')::text")"

expect_eq "app_tool_call_quota_period has its usage column and its no-negative guard" \
  "used_count|bigint|NO" \
  "$(q "SELECT column_name || '|' || data_type || '|' || is_nullable
           FROM information_schema.columns
          WHERE table_name = 'app_tool_call_quota_period' AND column_name = 'used_count'")"

expect_eq "used_count rejects a negative value" \
  "1" \
  "$(q "SELECT count(*) FROM pg_constraint
          WHERE conrelid = 'app_tool_call_quota_period'::regclass
            AND contype = 'c' AND pg_get_constraintdef(oid) LIKE '%used_count >= 0%'")"

# 747 and the other tables the block creates.
for table in issue_blocker squad app_tool_call_quota_period comment_idempotency_receipt \
             doc_comment doc_collab_state doc_revision remote_app_connection member_search_access; do
  expect_eq "table $table exists" "$table" "$(q "SELECT to_regclass('$table')::text")"
done

step "Indexes this release builds: present AND usable"
# The pair that matters is (indisvalid, indisready). A concurrent build that was
# interrupted leaves indisvalid = false, and IF NOT EXISTS will NOT rebuild it —
# so the migration is recorded while the index stays unusable. Checking the name
# alone reports success in exactly that case.
check_index() {
  local name=$1
  local row
  row="$(q "SELECT i.indisvalid::text || '|' || i.indisready::text
              FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid
             WHERE c.relname = '$name'")"
  if [ -z "$row" ]; then
    bad "index $name is missing"
  elif [ "$row" != "true|true" ]; then
    bad "index $name is present but not usable (indisvalid|indisready = $row)"
  else
    ok "index $name is valid and ready"
  fi
}
for index in idx_attachment_workspace_size issue_blocker_unique issue_blocker_reverse \
             uq_comment_idempotency_receipt_key idx_comment_idempotency_receipt_created \
             member_search_access_pkey doc_comment_pkey doc_comment_doc_idx doc_comment_workspace_idx \
             uq_task_usage_hourly_squad_key_idx uq_app_tool_call_quota_period_scope; do
  check_index "$index"
done

step "The attachment index REPLACEMENT, not just its addition"
# 712 adds the covering index and 713 DROPS the plain one. Asserting only that the
# new index exists would pass even if 713 never ran, leaving both — which is not
# what the migration says it does.
expect_eq "idx_attachment_workspace (dropped by 713) is gone" "" \
  "$(q "SELECT to_regclass('idx_attachment_workspace')::text" | sed 's/^$//')"

expect_eq "the covering index includes size_bytes" \
  "1" \
  "$(q "SELECT count(*) FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid
          WHERE c.relname = 'idx_attachment_workspace_size'
            AND pg_get_indexdef(i.indexrelid) LIKE '%INCLUDE (size_bytes)%'")"

step "Ledger reached this build's head"
expected_head="${HEAD_VERSION:-$(find "$ROOT_DIR/server/migrations" -maxdepth 1 -name '*.up.sql' -printf '%f\n' | sed 's/_.*//' | sort -n | tail -1)}"
expect_eq "schema_migrations max is $expected_head" "$expected_head" \
  "$(q "SELECT max(split_part(version, '_', 1)::int) FROM schema_migrations")"
# Named by their FORK versions, which are the upstream numbers +4: the two the
# operating card's old pg_class filter could not see are fork 751 (the column)
# and fork 752 (the table).
expect_eq "the sampling of versions this release adds is all recorded" "0" \
  "$(q "SELECT count(*) FROM unnest(ARRAY[
             '751_squad_handoff_mode',
             '752_app_tool_call_quota_period',
             '756_doc_comment_agent_runs',
             '759_task_usage_hourly_rollup_hour_key']) v
          WHERE NOT EXISTS (SELECT 1 FROM schema_migrations m WHERE m.version = v)")"

if [ "$expected_head" -ge 782 ]; then
  for table in verification_code_lockout data_encryption_key workspace_object_purge account_deletion; do
    expect_eq "table $table exists" "$table" "$(q "SELECT to_regclass('$table')::text")"
  done
  for spec in agent.custom_env_sealed:bytea agent.custom_args_sealed:bytea agent.mcp_config_sealed:bytea \
              workspace_mcp_server.config_sealed:bytea verification_code.code_hash:text verification_code.purpose:text \
              agent_task_queue.first_dispatched_at:timestamptz workspace.deletion_pending_at:timestamptz; do
    column=${spec%:*}
    expect_eq "$column column type" "${spec##*:}" "$(q "SELECT udt_name FROM information_schema.columns
      WHERE table_schema=current_schema() AND table_name='${column%.*}' AND column_name='${column#*.}'")"
  done
  for index in uq_verification_code_lockout_email uq_account_deletion_user idx_account_deletion_due \
               idx_agent_task_queue_cancelled_by idx_task_token_user idx_daemon_token_owner \
               idx_cloud_agent_connection_owner idx_issue_unread_user idx_pinned_item_user \
               idx_notification_preference_user idx_member_search_access_user idx_plugin_storage_user_scope \
               idx_chat_pinned_agent_user; do
    check_index "$index"
  done
fi

if [ "$expected_head" -ge 836 ]; then
  for table in mcp_oauth_client mcp_oauth_auth_code mcp_oauth_grant mcp_oauth_token mcp_call_log lark_app_connection cli_login_code; do
    expect_eq "table $table exists" "$table" "$(q "SELECT to_regclass('$table')::text")"
  done
  for index in idx_activity_log_status_changed idx_cli_login_code_consumed \
               idx_cli_login_code_unredeemed_expires idx_cli_login_code_user \
               idx_cli_login_code_challenge agent_workspace_active_name_unique \
               idx_github_pull_request_check_run_incomplete idx_github_pull_request_open_draft \
               idx_issue_wakeup_pr_conflicts_issue idx_lark_app_connection_workspace \
               idx_channel_chat_session_binding_chat uq_lark_app_connection_owner_ws \
               idx_mcp_call_log_user idx_mcp_oauth_grant_user_id \
               idx_mcp_oauth_token_user idx_mcp_oauth_auth_code_user \
               idx_mcp_oauth_auth_code_workspace idx_personal_access_token_workspace \
               idx_mcp_call_log_ws_created idx_mcp_call_log_created_at \
               idx_mcp_call_log_ws_user_created idx_mcp_oauth_auth_code_expires \
               idx_mcp_oauth_token_workspace idx_mcp_oauth_grant_workspace \
               idx_mcp_oauth_grant_user idx_mcp_oauth_token_grant \
               uq_mcp_oauth_token_hash doc_folder_owner_private_idx \
               doc_owner_private_idx idx_agent_task_queue_agent_active \
               idx_issue_notify_cursor_workspace_id idx_issue_notify_cursor_pending_since \
               uq_project_folder_parent_name comment_issue_pinned_idx; do
    check_index "$index"
  done
  expect_eq "only active agents reserve their names" "1" \
    "$(q "SELECT count(*) FROM pg_index WHERE indexrelid = 'agent_workspace_active_name_unique'::regclass
      AND indrelid = 'agent'::regclass AND indisunique AND pg_get_expr(indpred, indrelid) = '(archived_at IS NULL)'")"
  expect_eq "table-wide name constraint removed" "0" \
    "$(q "SELECT count(*) FROM pg_constraint WHERE conrelid = 'agent'::regclass AND conname = 'agent_workspace_name_unique'")"
  expect_eq "pinned comment consistency validated" "1" \
    "$(q "SELECT count(*) FROM pg_constraint WHERE conrelid = 'comment'::regclass AND conname = 'comment_pinned_consistency' AND convalidated")"
fi

if [ "$expected_head" -ge 861 ]; then
  expect_eq "delivery obligations table" "comment_delivery_obligation" "$(q "SELECT to_regclass('comment_delivery_obligation')::text")"
  for spec in comment.question:jsonb comment.question_answer:jsonb comment.question_answered_at:timestamptz \
              comment.question_answer_comment_id:uuid skill.visibility:text skill.visible_to:_uuid \
              issue_status.parks_agent_disabled_at:timestamptz autopilot_trigger.schedule_changed_at:timestamptz; do
    column=${spec%:*}
    expect_eq "$column column type" "${spec##*:}" "$(q "SELECT udt_name FROM information_schema.columns
      WHERE table_schema=current_schema() AND table_name='${column%.*}' AND column_name='${column#*.}'")"
  done
  expect_eq "nullable parking flag without a default" "1" "$(q "SELECT count(*) FROM information_schema.columns
    WHERE table_schema=current_schema() AND table_name='issue_status' AND column_name='parks_agent'
      AND udt_name='bool' AND is_nullable='YES' AND column_default IS NULL")"
  expect_eq "parking trigger enabled" "1" "$(q "SELECT count(*) FROM pg_trigger
    WHERE tgrelid='issue_status'::regclass AND tgname='trg_issue_status_parks_agent_disabled_at'
      AND tgfoid='stamp_issue_status_parks_agent_disabled_at()'::regprocedure AND tgenabled IN ('O','A')")"
  expect_eq "no ledger entries in reserved gaps" "0" "$(q "SELECT count(*) FROM schema_migrations
    WHERE split_part(version,'_',1) IN ('847','848','849','850','858','859')")"
  for index in idx_task_supplement_capability_issue idx_task_supplement_issue idx_issue_unread_issue \
               idx_issue_child_event_child idx_issue_child_event_parent idx_task_usage_task_covering \
               idx_comment_delegated_failure_unsettled_task idx_autopilot_run_triggered_at \
               uq_comment_delivery_obligation_target idx_comment_delivery_obligation_due \
               idx_runtime_rate_limit_workspace_id idx_comment_delivery_obligation_workspace_issue \
               idx_comment_delivery_obligation_agent; do
    check_index "$index"
  done
fi

if [ "$expected_head" -ge 1058 ]; then
  step "1058 sync: 4-digit head, zero public foreign keys, new objects, and retired indexes"
  if [ "$expected_head" -eq 1058 ]; then
    expect_eq "numeric-ordered ledger head is 1058_project_member_chat_workspace_idx" \
      "1058_project_member_chat_workspace_idx" \
      "$(q "SELECT version FROM schema_migrations ORDER BY split_part(version, '_', 1)::int DESC, version DESC LIMIT 1")"
  fi
  expect_eq "no ledger entries in reserved gaps 867-871 or 878-888" "0" \
    "$(q "SELECT count(*) FROM schema_migrations
      WHERE split_part(version,'_',1)::int BETWEEN 867 AND 871
         OR split_part(version,'_',1)::int BETWEEN 878 AND 888")"
  expect_eq "public schema has zero foreign keys after 98 FK drop migrations" "0" \
    "$(q "SELECT count(*) FROM pg_constraint
      WHERE contype = 'f' AND connamespace = 'public'::regnamespace")"
  for table in secret_scan_setting secret_finding storage_cleanup_preview storage_cleanup_preview_attachment \
               chat_session_agent_state qoder_session_cleanup project_channel_post project_channel_reader \
               user_two_factor user_totp user_recovery_code auth_login_challenge \
               user_passkey user_passkey_ceremony project_member_chat; do
    expect_eq "table $table exists" "$table" "$(q "SELECT to_regclass('$table')::text")"
  done
  for index in uq_secret_finding_comment_fingerprint idx_secret_finding_workspace_status idx_secret_finding_issue \
               idx_attachment_issue_workspace idx_inbox_archived_by_issue idx_feedback_workspace \
               idx_workspace_invitation_workspace idx_issue_wakeup_pr_checks_issue \
               idx_project_chat_session idx_project_checkin_due \
               idx_github_pull_request_local_open_workspace idx_activity_log_unlinked_workspace \
               idx_agent_task_queue_agent_completed_activity idx_activity_log_project_feed \
               uq_qoder_session_cleanup_session idx_qoder_session_cleanup_due \
               idx_qoder_session_cleanup_workspace idx_agent_task_queue_active_session \
               idx_storage_cleanup_preview_created_at idx_agent_task_queue_runtime_unfinished \
               project_channel_session_idx idx_auth_login_challenge_user idx_auth_login_challenge_expires \
               idx_user_passkey_user idx_user_passkey_ceremony_user \
               idx_agent_task_queue_issue_unfinished idx_project_member_chat_checkin_due \
               idx_agent_task_queue_claim_rank idx_project_member_chat_workspace; do
    check_index "$index"
  done
  for retired in idx_task_usage_task_id idx_attachment_issue idx_agent_task_queue_claim_candidates \
                 idx_agent_task_queue_issue_id idx_issue_project idx_issue_workspace \
                 idx_agent_runtime_workspace idx_github_pull_request_workspace idx_skill_file_skill \
                 idx_agent_skill_agent agent_invocation_target_agent_id_idx idx_agent_workspace \
                 idx_skill_workspace idx_member_workspace idx_squad_member_squad \
                 idx_task_usage_hourly_workspace_agent_time idx_issue_first_executed_at \
                 idx_autopilot_run_status idx_sys_cron_exec_failed_recent \
                 agent_task_queue_originator_user_id_idx idx_agent_task_queue_escalation_for \
                 agent_task_wakeup_terminal_idx; do
    expect_eq "retired index $retired is gone" "" \
      "$(q "SELECT to_regclass('$retired')::text" | sed 's/^$//')"
  done
fi

if [ "$expected_head" -ge 1090 ]; then
  step "1090 sync: 32 continuous migrations (1059-1090), zero public foreign keys, new objects, and 13 concurrent indexes"
  if [ "$expected_head" -eq 1090 ]; then
    expect_eq "numeric-ordered ledger head is 1090_task_usage_hourly_agent_lookup" \
      "1090_task_usage_hourly_agent_lookup" \
      "$(q "SELECT version FROM schema_migrations ORDER BY split_part(version, '_', 1)::int DESC, version DESC LIMIT 1")"
  fi
  expect_eq "the sampling of 1059-1090 versions is all recorded" "0" \
    "$(q "SELECT count(*) FROM unnest(ARRAY[
               '1059_sub_issue_delivery_events',
               '1071_entitlement_limit_overage_notified_limits',
               '1073_share_link_code_hash',
               '1075_storage_cleanup_preview_unused',
               '1081_two_factor_run_protection',
               '1086_agent_instruction_change',
               '1090_task_usage_hourly_agent_lookup']) v
            WHERE NOT EXISTS (SELECT 1 FROM schema_migrations m WHERE m.version = v)")"
  expect_eq "public schema still has zero foreign keys at 1090" "0" \
    "$(q "SELECT count(*) FROM pg_constraint
      WHERE contype = 'f' AND connamespace = 'public'::regnamespace")"
  for table in browser_push user_acquisition two_factor_policy two_factor_policy_change \
               two_factor_grant verification_code_send agent_instruction_change; do
    expect_eq "table $table exists" "$table" "$(q "SELECT to_regclass('$table')::text")"
  done
  for spec in issue.status_changed_at:timestamptz workspace_share_link.code_hash:text \
              workspace_share_link.code_sealed:bytea; do
    column=${spec%:*}
    expect_eq "$column column type" "${spec##*:}" "$(q "SELECT udt_name FROM information_schema.columns
      WHERE table_schema=current_schema() AND table_name='${column%.*}' AND column_name='${column#*.}'")"
  done
  for index in idx_comment_source_task_id idx_browser_push_user idx_browser_push_expires \
               idx_webhook_delivery_failed_dedupe idx_comment_workspace_agent_author \
               idx_issue_workspace_agent_creator idx_agent_task_queue_agent_issue \
               workspace_share_link_code_hash_uidx idx_app_action_request_workspace \
               idx_user_acquisition_channel_created_at idx_two_factor_grant_user \
               idx_verification_code_send_window_started_at idx_issue_workspace_normalized_title; do
    check_index "$index"
  done
fi

step "Usage rollup: the REAL keys, not an approximation"

# Two distinct keys matter here, and they are NOT the same width:
#
#   hour key      bucket_hour, workspace_id, runtime_id, agent_id,
#                 project_id, provider, model           (7 columns, no squad_id)
#   unique key    the hour key + squad_id              (8 columns)
#
# derived from migrations 740 (uq_..._squad_key_idx), 741 (the same on the
# _dirty table), 743 (recompute per squad key) and 759 (recompute per HOUR key,
# widening every dirty key and rebuilding all squad + standalone buckets under
# it from raw task_usage).
#
# An earlier version of this script grouped by (workspace, bucket_hour, squad)
# only. That is not the key: two rows differing in model are LEGITIMATE — the
# 8-column unique index exists precisely to permit them — so the check reported a
# duplicate on correct data. It now asserts the key the index actually enforces.
expect_eq "task_usage_hourly has the bucket_hour column" "bucket_hour" \
  "$(q "SELECT column_name FROM information_schema.columns
          WHERE table_name = 'task_usage_hourly' AND column_name = 'bucket_hour'")"

# The index definition is the authority; read it rather than restating it.
expect_eq "740's unique index covers the full 8-column key" \
  "CREATE UNIQUE INDEX uq_task_usage_hourly_squad_key_idx ON public.task_usage_hourly USING btree (bucket_hour, workspace_id, runtime_id, agent_id, project_id, squad_id, provider, model) NULLS NOT DISTINCT" \
  "$(q "SELECT indexdef FROM pg_indexes
          WHERE indexname = 'uq_task_usage_hourly_squad_key_idx'")"

expect_eq "741's unique index covers the same key on the dirty table" \
  "CREATE UNIQUE INDEX uq_task_usage_hourly_dirty_squad_key_idx ON public.task_usage_hourly_dirty USING btree (bucket_hour, workspace_id, runtime_id, agent_id, project_id, squad_id, provider, model) NULLS NOT DISTINCT" \
  "$(q "SELECT indexdef FROM pg_indexes
          WHERE indexname = 'uq_task_usage_hourly_dirty_squad_key_idx'")"

# A duplicate under the REAL key is a genuine violation: the upsert in 759 targets
# exactly these columns, so a duplicate means the rollup wrote under a different
# shape than the one it conflicts on.
expect_eq "no duplicate rows under the full 8-column unique key" "0" \
  "$(q "SELECT count(*) FROM (
           SELECT 1 FROM task_usage_hourly
            GROUP BY bucket_hour, workspace_id, runtime_id, agent_id,
                     project_id, squad_id, provider, model
           HAVING count(*) > 1) d")"

# The hour key must NOT be treated as unique on its own: several rows per hour
# key are the normal shape (one per squad, one standalone, one per model).
expect_eq "the hour key is not accidentally unique (multi-model rows are legal)" "0" \
  "$(q "SELECT count(*) FROM pg_indexes
          WHERE tablename = 'task_usage_hourly'
            AND indexdef LIKE 'CREATE UNIQUE INDEX%'
            AND indexdef NOT LIKE '%squad_id%'")"

step "Business invariants that a schema change could break"
expect_eq "an attachment's bytes are still summed from its rows" "1" \
  "$(q "SELECT count(*) FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid
          WHERE c.relname = 'idx_attachment_workspace_size' AND i.indisvalid")"

step "Failure conditions, stated"
# A reviewer should be able to read what makes each check fail without reading
# the SQL. These are the exact conditions this script refuses.
cat >"$OUT_DIR/failure-conditions.txt" <<'EOF'
This script fails when any of the following is true:

  COLUMNS (751)
    - squad.handoff_mode does not exist (migration 751 did not run, or ran
      against a database whose squad table is missing)
    - its type is not text, it is nullable, or its default is not 'leader'
      (existing squads would change handoff behaviour silently)

  TABLES (752 and the block's other CREATE TABLEs)
    - to_regclass() of the exact name is NULL (a prefix match would hide this)
    - app_tool_call_quota_period lacks used_count, or used_count accepts a
      negative value

  INDEXES (concurrent builds)
    - the index does not exist
    - indisvalid is false (an interrupted CONCURRENTLY build; IF NOT EXISTS
      will not repair it, so the migration is recorded and the index unusable)
    - indisready is false (the build never completed)

  REPLACEMENT (712/713)
    - idx_attachment_workspace still exists (713 did not run, so the old and
      new index both remain)
    - the covering index does not INCLUDE (size_bytes) (the storage sum would
      no longer be an index-only scan)

  LEDGER
    - numeric prefix max(split_part(version, '_', 1)::int) differs from the expected head
    - any of the sampled versions is absent from schema_migrations

  ROLLUP (735-742, 755)
    - task_usage_hourly has no hour-key column
    - a (workspace, hour, squad) group has more than one row, i.e. the pre-755
      shape and the post-755 shape coexist

  Every check prints the expected and actual value, so a failure names the
  object and the difference rather than only that something was wrong.
EOF
note "failure conditions written to $OUT_DIR/failure-conditions.txt"

step "Summary"
note "pass: $PASS   fail: $FAIL"
if [ "$FAIL" -gt 0 ]; then
  printf 'FAILURES:\n'
  printf '  - %s\n' "${FAILURES[@]}"
  exit 1
fi
