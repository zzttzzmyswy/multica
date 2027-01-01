package main

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/multica-ai/multica/server/internal/migrations"
)

// This distribution renumbers every upstream migration block before it ships:
// the upload feature owns 657-660 permanently, so upstream's 657-696 entered as
// 661-700 and the next block — upstream's 697-755 — entered as 701-759. Two
// things go wrong silently when a sync gets that shift wrong, and neither shows
// up in an ordinary test run:
//
//  1. A file kept at its OLD number. `migrate up` sorts by filename, so the
//     migration applies at the wrong position, and a database that already ran
//     the previous release takes a different path from a fresh install.
//  2. A second file at a number this build already owns. Sorting ties break
//     arbitrarily and schema_migrations records one version per file, so the
//     ledger can no longer be replayed.
//
// Neither needs a database to detect. These tests pin the shipped tree against
// both, plus the upstream-lineage map the refusal message depends on.

const (
	// firstShiftedUpstreamNumber is the lowest upstream number this fork
	// renumbers: upstream's own 657 onward collides with the upload feature.
	firstShiftedUpstreamNumber = 657
	// latestUpstreamNumber is the highest upstream number in the block this
	// build ships; every block since 657 has the same shift.
	latestUpstreamNumber = 1086
	// latestUpstreamShift is the offset applied to that block.
	latestUpstreamShift = 4
	// latestForkHead is the highest version this build ships.
	latestForkHead = 1090
)

// migrationStems returns every shipped migration stem keyed by numeric prefix,
// failing on a duplicate above 128 — the state that makes the ledger
// unreplayable. Prefixes through 128 carry historical duplicates that shipped
// that way; migrations_lint_test.go draws the same line.
func migrationStems(t *testing.T) map[int]string {
	t.Helper()
	files, err := shippedMigrationFiles(t)
	if err != nil {
		t.Fatal(err)
	}
	stems := make(map[int]string, len(files))
	for _, file := range files {
		stem := migrations.ExtractVersion(file)
		number, err := leadingMigrationNumber(stem)
		if err != nil {
			t.Fatalf("%s: %v", stem, err)
		}
		existing, ok := stems[number]
		if !ok {
			stems[number] = stem
			continue
		}
		if number < 129 {
			continue
		}
		t.Errorf("two migrations share the numeric prefix %d: %s and %s — the runner sorts by filename, so one applies at the wrong position and schema_migrations cannot record both", number, existing, stem)
	}
	return stems
}

func upstreamGap(n int) bool {
	return n >= 843 && n <= 846 || n >= 854 && n <= 855 || n >= 863 && n <= 867 || n >= 874 && n <= 884
}

func TestEveryRenumberedUpstreamMigrationHasALineageEntry(t *testing.T) {
	t.Parallel()
	stems := migrationStems(t)
	for n := firstShiftedUpstreamNumber; n <= latestUpstreamNumber; n++ {
		if upstreamGap(n) {
			continue
		}
		shifted := stems[n+latestUpstreamShift]
		_, suffix, ok := strings.Cut(shifted, "_")
		if !ok {
			t.Errorf("missing shifted migration for upstream %d", n)
			continue
		}
		upstream := fmt.Sprintf("%d_%s", n, suffix)
		// A foreign version still needs a named refusal if its slot is empty here.
		if fork, found := upstreamLineageVersions[upstream]; !found || fork != stems[n] {
			t.Errorf("lineage for %s = %q (present=%t), want %q", upstream, fork, found, stems[n])
		}
	}
}

// TestLatestUpstreamBlockSuffixesMatchTheFrozenList is the naming half of the
// renumber check: shifting a block moves the PREFIX only, so the suffix at each
// number must be the upstream change that belongs there. A wrong suffix means
// the wrong upstream file was renamed, or a file was renamed to something that
// is not the change it claims to be — either way the migration a fresh install
// applies is not the one the release review saw.
//
// It compares NAMES, not contents: the bodies come from upstream byte-for-byte
// and TestRenumberedMigrationsKeepUpstreamBodies covers them.
//
// A future sync replaces this list wholesale. Leaving it in place is what makes
// a missed or swapped file fail here instead of in production.
func TestLatestUpstreamBlockSuffixesMatchTheFrozenList(t *testing.T) {
	t.Parallel()

	stems := migrationStems(t)
	want := map[int]string{
		701:  "autopilot_run_idempotency_key",
		702:  "autopilot_run_idempotency_key_idx",
		703:  "member_guest_role",
		704:  "member_search_access",
		705:  "member_search_access_pkey_index",
		706:  "member_search_access_pkey",
		707:  "doc_comment",
		708:  "doc_comment_pkey_index",
		709:  "doc_comment_pkey",
		710:  "doc_comment_doc_idx",
		711:  "doc_comment_workspace_idx",
		712:  "attachment_workspace_size_idx",
		713:  "drop_attachment_workspace_index",
		714:  "autopilot_quota_limit_notice",
		715:  "dashboard_range_view",
		716:  "dashboard_range_view_scope_idx",
		717:  "doc_collab",
		718:  "doc_collab_state_pkey_index",
		719:  "doc_collab_state_pkey",
		720:  "doc_revision_pkey_index",
		721:  "doc_revision_pkey",
		722:  "auto_archive_prompt",
		723:  "remote_app_connection",
		724:  "remote_app_oauth_client_idx",
		725:  "remote_app_connection_owner_idx",
		726:  "auto_archive_agent_trigger_prompt",
		727:  "issue_description_collab",
		728:  "issue_description_collab_state_pkey_index",
		729:  "issue_description_collab_state_pkey",
		730:  "issue_description_revision_pkey_index",
		731:  "issue_description_revision_pkey",
		732:  "app_account_requests",
		733:  "remote_app_connection_workspace_idx",
		734:  "drop_remote_app_connection_owner_idx",
		735:  "skill_revision",
		736:  "comment_idempotency_receipt",
		737:  "comment_idempotency_receipt_key",
		738:  "comment_idempotency_receipt_created",
		739:  "task_usage_hourly_squad_col",
		740:  "task_usage_hourly_squad_uq_idx",
		741:  "task_usage_hourly_dirty_squad_uq_idx",
		742:  "task_usage_hourly_workspace_squad_idx",
		743:  "task_usage_hourly_squad_pipeline",
		744:  "task_usage_hourly_drop_legacy_key",
		745:  "task_usage_hourly_dirty_drop_legacy_key",
		746:  "task_usage_hourly_squad_rollback_merge",
		747:  "issue_blocker",
		748:  "issue_blocker_unique",
		749:  "issue_blocker_reverse",
		750:  "issue_blocker_rules",
		751:  "squad_handoff_mode",
		752:  "app_tool_call_quota_period",
		753:  "app_tool_call_quota_period_scope_idx",
		754:  "app_tool_call_quota_columns",
		755:  "app_tool_call_workspace_metered_idx",
		756:  "doc_comment_agent_runs",
		757:  "agent_task_queue_doc_idx",
		758:  "issue_stage_blockers_skip_top_level",
		759:  "task_usage_hourly_rollup_hour_key",
		760:  "task_transcript_purge",
		761:  "verification_code_hash_and_lockout",
		762:  "verification_code_lockout_email_idx",
		763:  "agent_secret_sealed_columns",
		764:  "data_encryption_key",
		765:  "agent_tool_details_visibility",
		766:  "issue_blocker_stage_covers_manual",
		767:  "workspace_object_purge",
		768:  "account_deletion",
		769:  "account_deletion_user_idx",
		770:  "account_deletion_due_idx",
		771:  "agent_task_queue_cancelled_by_idx",
		772:  "workspace_deletion_pending",
		773:  "agent_task_first_dispatched_at",
		774:  "task_token_user_idx",
		775:  "daemon_token_owner_idx",
		776:  "cloud_agent_connection_owner_idx",
		777:  "issue_unread_user_idx",
		778:  "pinned_item_user_idx",
		779:  "notification_preference_user_idx",
		780:  "member_search_access_user_idx",
		781:  "plugin_storage_user_scope_idx",
		782:  "chat_pinned_agent_user_idx",
		783:  "comment_pinned_at",
		784:  "comment_issue_pinned_idx",
		785:  "comment_pinned_at_validate",
		786:  "doc_position",
		787:  "project_folder_parent",
		788:  "project_folder_parent_name_idx",
		789:  "project_folder_drop_workspace_name_idx",
		790:  "issue_notify_cursor",
		791:  "issue_notify_cursor_pending_idx",
		792:  "issue_notify_cursor_workspace_idx",
		793:  "agent_task_queue_agent_active_index",
		794:  "agent_task_queue_status_statistics",
		795:  "doc_visibility",
		796:  "doc_owner_idx",
		797:  "doc_folder_owner_idx",
		798:  "user_git_identity",
		799:  "personal_access_token_scopes",
		800:  "mcp_oauth_tables",
		801:  "mcp_oauth_token_hash_idx",
		802:  "mcp_oauth_token_grant_idx",
		803:  "mcp_oauth_grant_user_idx",
		804:  "mcp_oauth_grant_workspace_idx",
		805:  "mcp_oauth_token_workspace_idx",
		806:  "mcp_oauth_auth_code_expires_idx",
		807:  "comment_actor_source",
		808:  "mcp_call_log",
		809:  "mcp_call_log_ws_user_created_idx",
		810:  "mcp_call_log_created_at_idx",
		811:  "mcp_call_log_ws_created_idx",
		812:  "personal_access_token_workspace_idx",
		813:  "mcp_oauth_auth_code_workspace_idx",
		814:  "mcp_oauth_auth_code_user_idx",
		815:  "mcp_oauth_token_user_idx",
		816:  "mcp_oauth_grant_user_id_idx",
		817:  "mcp_call_log_user_idx",
		818:  "lark_app_connection",
		819:  "lark_app_connection_owner_ws_idx",
		820:  "channel_chat_session_binding_chat_idx",
		821:  "lark_app_connection_workspace_idx",
		822:  "lark_app_connection_auth_version",
		823:  "cli_login_code",
		824:  "issue_wakeup_pr_conflicts_index",
		825:  "task_usage_hourly_rollup_hour_range",
		826:  "github_pr_open_draft_idx",
		827:  "github_pr_check_run_incomplete_idx",
		828:  "agent_active_name_unique_idx",
		829:  "agent_drop_name_unique_constraint",
		830:  "agent_name_unique_rollback_idx",
		831:  "cli_login_code_consumed_at",
		832:  "cli_login_code_challenge_idx",
		833:  "cli_login_code_user_idx",
		834:  "cli_login_code_unredeemed_expires_idx",
		835:  "cli_login_code_consumed_idx",
		836:  "activity_log_status_changed_idx",
		837:  "task_supplement_capability_issue_idx",
		838:  "task_supplement_issue_idx",
		839:  "issue_unread_issue_idx",
		840:  "issue_child_event_child_idx",
		841:  "issue_child_event_parent_idx",
		842:  "task_usage_task_covering_idx",
		843:  "comment_agent_question",
		844:  "comment_delegated_failure_unsettled_task_idx",
		845:  "skill_visibility",
		846:  "issue_status_parks_agent",
		851:  "autopilot_run_triggered_at_idx",
		852:  "comment_delivery_obligation",
		853:  "comment_delivery_obligation_unique_idx",
		854:  "comment_delivery_obligation_due_idx",
		855:  "runtime_rate_limit_workspace_idx",
		856:  "autopilot_schedule_changed_at",
		857:  "issue_status_parks_agent_nullable",
		860:  "comment_delivery_obligation_workspace_issue_idx",
		861:  "comment_delivery_obligation_agent_idx",
		862:  "secret_scan",
		863:  "secret_finding_comment_fingerprint_idx",
		864:  "secret_finding_workspace_status_idx",
		865:  "secret_finding_issue_idx",
		866:  "drop_redundant_task_usage_task_id_index",
		872:  "attachment_issue_workspace_idx",
		873:  "drop_attachment_issue_index",
		874:  "drop_issue_title_trgm_index",
		875:  "drop_project_title_trgm_index",
		876:  "drop_project_description_trgm_index",
		877:  "inbox_archived_by_issue_idx",
		889:  "drop_redundant_agent_task_queue_issue_id_index",
		890:  "drop_redundant_issue_project_index",
		891:  "drop_redundant_issue_workspace_index",
		892:  "drop_redundant_agent_runtime_workspace_index",
		893:  "drop_redundant_github_pr_workspace_index",
		894:  "drop_redundant_skill_file_skill_index",
		895:  "drop_redundant_agent_skill_agent_index",
		896:  "drop_redundant_invocation_target_agent_index",
		897:  "drop_redundant_agent_workspace_index",
		898:  "drop_redundant_skill_workspace_index",
		899:  "drop_redundant_member_workspace_index",
		900:  "drop_redundant_squad_member_squad_index",
		901:  "drop_task_usage_hourly_workspace_agent_time_index",
		902:  "drop_issue_first_executed_at_index",
		903:  "drop_autopilot_run_status_index",
		904:  "drop_sys_cron_exec_failed_recent_index",
		905:  "drop_agent_task_queue_originator_user_id_index",
		906:  "drop_agent_task_queue_escalation_for_index",
		907:  "drop_agent_task_wakeup_terminal_index",
		908:  "feedback_workspace_idx",
		909:  "workspace_invitation_workspace_idx",
		910:  "drop_autopilot_trigger_foreign_keys",
		911:  "task_usage_hourly_rollup_batched",
		912:  "drop_activity_log_workspace_foreign_key",
		913:  "drop_agent_workspace_foreign_key",
		914:  "drop_agent_runtime_workspace_foreign_key",
		915:  "drop_attachment_workspace_foreign_key",
		916:  "drop_autopilot_workspace_foreign_key",
		917:  "drop_chat_session_workspace_foreign_key",
		918:  "drop_comment_workspace_foreign_key",
		919:  "drop_comment_reaction_workspace_foreign_key",
		920:  "drop_daemon_token_workspace_foreign_key",
		921:  "drop_feedback_workspace_foreign_key",
		922:  "drop_github_installation_workspace_foreign_key",
		923:  "drop_github_pull_request_workspace_foreign_key",
		924:  "drop_inbox_item_workspace_foreign_key",
		925:  "drop_issue_workspace_foreign_key",
		926:  "drop_issue_label_workspace_foreign_key",
		927:  "drop_issue_reaction_workspace_foreign_key",
		928:  "drop_lark_binding_token_workspace_foreign_key",
		929:  "drop_lark_installation_workspace_foreign_key",
		930:  "drop_member_workspace_foreign_key",
		931:  "drop_notification_preference_workspace_foreign_key",
		932:  "drop_pinned_item_workspace_foreign_key",
		933:  "drop_project_workspace_foreign_key",
		934:  "drop_project_resource_workspace_foreign_key",
		935:  "drop_skill_workspace_foreign_key",
		936:  "drop_squad_workspace_foreign_key",
		937:  "drop_task_token_workspace_foreign_key",
		938:  "drop_webhook_delivery_workspace_foreign_key",
		939:  "drop_workspace_invitation_workspace_foreign_key",
		940:  "drop_chat_session_user_foreign_key",
		941:  "drop_feedback_user_foreign_key",
		942:  "drop_github_installation_user_foreign_key",
		943:  "drop_lark_installation_user_foreign_key",
		944:  "drop_member_user_foreign_key",
		945:  "drop_notification_preference_user_foreign_key",
		946:  "drop_personal_access_token_user_foreign_key",
		947:  "drop_pinned_item_user_foreign_key",
		948:  "drop_skill_user_foreign_key",
		949:  "drop_task_token_user_foreign_key",
		950:  "drop_workspace_invitation_user_foreign_keys",
		951:  "drop_agent_user_foreign_keys",
		952:  "drop_agent_runtime_user_foreign_key",
		953:  "drop_agent_task_queue_autopilot_run_foreign_key",
		954:  "drop_squad_autopilot_run_and_pull_request_foreign_keys",
		955:  "issue_wakeup_pr_checks_index",
		956:  "issue_notify_sweep_state",
		957:  "project_workbench",
		958:  "project_chat_session_index",
		959:  "project_checkin_due_index",
		960:  "task_usage_hourly_rollup_keep_unprocessed_queue",
		961:  "task_usage_hourly_dirty_wait_order",
		962:  "chat_session_project_main",
		963:  "chat_session_agent_state",
		964:  "autopilot_chat_turn",
		965:  "autopilot_chat_turn_validate",
		966:  "github_pr_local_open_workspace_index",
		967:  "activity_log_unlinked_workspace_index",
		968:  "storage_cleanup_preview",
		969:  "project_checkin_quiet_hours",
		970:  "drop_agent_task_queue_chat_session_foreign_key",
		971:  "drop_attachment_chat_session_foreign_key",
		972:  "drop_chat_message_chat_session_foreign_key",
		973:  "drop_lark_chat_session_binding_chat_session_foreign_key",
		974:  "drop_lark_outbound_card_message_chat_session_foreign_key",
		975:  "drop_attachment_chat_message_foreign_key",
		976:  "drop_agent_task_queue_trigger_comment_foreign_key",
		977:  "drop_attachment_comment_foreign_key",
		978:  "drop_comment_parent_foreign_key",
		979:  "drop_comment_reaction_comment_foreign_key",
		980:  "drop_autopilot_project_foreign_key",
		981:  "drop_issue_project_foreign_key",
		982:  "drop_project_resource_project_foreign_key",
		983:  "drop_agent_skill_skill_foreign_key",
		984:  "drop_skill_file_skill_foreign_key",
		985:  "drop_lark_user_binding_member_foreign_key",
		986:  "agent_task_queue_agent_completed_activity_idx",
		987:  "activity_log_project_feed_idx",
		988:  "qoder_session_cleanup",
		989:  "qoder_session_cleanup_dedupe_idx",
		990:  "qoder_session_cleanup_due_idx",
		991:  "issue_view_preference_v1_sidebar",
		992:  "comment_reply_actions",
		993:  "qoder_session_cleanup_workspace_idx",
		994:  "agent_task_queue_active_session_idx",
		995:  "chat_session_rolling_summary",
		996:  "storage_cleanup_preview_created_at_idx",
		997:  "drop_lark_installation_foreign_keys",
		998:  "drop_autopilot_run_autopilot_foreign_key",
		999:  "drop_autopilot_trigger_autopilot_foreign_key",
		1000: "drop_webhook_delivery_autopilot_foreign_key",
		1001: "drop_squad_member_squad_foreign_key",
		1002: "drop_issue_to_label_label_foreign_key",
		1003: "drop_agent_task_queue_parent_task_foreign_key",
		1004: "drop_agent_task_queue_agent_foreign_key",
		1005: "drop_agent_task_queue_issue_foreign_key",
		1006: "drop_agent_task_queue_runtime_foreign_key",
		1007: "drop_autopilot_run_task_foreign_key",
		1008: "drop_lark_outbound_card_message_task_foreign_key",
		1009: "drop_task_message_task_foreign_key",
		1010: "drop_task_token_task_foreign_key",
		1011: "drop_task_usage_task_foreign_key",
		1012: "drop_activity_log_issue_foreign_key",
		1013: "drop_attachment_issue_foreign_key",
		1014: "drop_autopilot_run_issue_foreign_key",
		1015: "drop_comment_issue_foreign_key",
		1016: "drop_inbox_item_issue_foreign_key",
		1017: "drop_issue_parent_issue_foreign_key",
		1018: "drop_issue_dependency_issue_foreign_keys",
		1019: "drop_issue_pull_request_issue_foreign_key",
		1020: "drop_issue_reaction_issue_foreign_key",
		1021: "drop_issue_subscriber_issue_foreign_key",
		1022: "drop_issue_to_label_issue_foreign_key",
		1023: "drop_agent_skill_agent_foreign_key",
		1024: "drop_chat_session_agent_foreign_key",
		1025: "drop_daemon_connection_agent_foreign_key",
		1026: "drop_lark_installation_agent_foreign_key",
		1027: "drop_squad_leader_foreign_key",
		1028: "drop_task_token_agent_foreign_key",
		1029: "drop_agent_runtime_foreign_key",
		1030: "drop_chat_session_runtime_foreign_key",
		1031: "agent_task_queue_runtime_unfinished_idx",
		1032: "issue_pending_report",
		1033: "autopilot_quiet_hours",
		1034: "project_checkin_instructions",
		1035: "project_channel",
		1036: "project_channel_session",
		1037: "chat_session_project_channel",
		1038: "chat_message_quoted_message",
		1039: "chat_draft_restore_quoted_message",
		1040: "two_factor_auth",
		1041: "auth_login_challenge_user_idx",
		1042: "auth_login_challenge_expires_idx",
		1043: "verification_code_two_factor_purpose",
		1044: "verification_code_two_factor_purpose_validate",
		1045: "passkeys",
		1046: "user_passkey_user_idx",
		1047: "user_passkey_ceremony_user_idx",
		1048: "user_two_factor_period",
		1049: "wakeup_change_actor",
		1050: "agent_task_queue_issue_unfinished_idx",
		1051: "project_member_chat",
		1052: "project_member_chat_checkin_due_idx",
		1053: "sidebar_projects",
		1054: "user_layout_tour",
		1055: "agent_task_queue_claim_rank_idx",
		1056: "drop_agent_task_queue_claim_candidates_index",
		1057: "inbox_item_settlement_times",
		1058: "project_member_chat_workspace_idx",
		1059: "sub_issue_delivery_events",
		1060: "sub_issue_delivery_events_validate",
		1061: "issue_status_changed_at",
		1062: "issue_blocker_skip_unstaged",
		1063: "comment_source_task_id_idx",
		1064: "browser_push",
		1065: "browser_push_user_idx",
		1066: "browser_push_expires_idx",
		1067: "webhook_delivery_failed_dedupe_idx",
		1068: "comment_agent_author_idx",
		1069: "issue_agent_creator_idx",
		1070: "agent_task_queue_agent_issue_idx",
		1071: "entitlement_limit_overage_notified_limits",
		1072: "account_suspension",
		1073: "share_link_code_hash",
		1074: "share_link_code_hash_uidx",
		1075: "storage_cleanup_preview_unused",
		1076: "app_action_request_workspace_idx",
		1077: "member_join_source",
		1078: "workspace_invitation_revoked_status",
		1079: "user_acquisition",
		1080: "user_acquisition_channel_created_at_idx",
		1081: "two_factor_run_protection",
		1082: "two_factor_grant_user_idx",
		1083: "verification_code_send",
		1084: "channel_binding_token_user_name",
		1085: "verification_code_send_window_started_at_idx",
		1086: "agent_instruction_change",
		1087: "task_usage_hourly_recompute_dirty_agents",
		1088: "issue_normalized_title_idx",
		1089: "github_pull_request_local_reporter",
		1090: "task_usage_hourly_agent_lookup",
	}
	numbers := make([]int, 0, len(want))
	for number := range want {
		numbers = append(numbers, number)
	}
	sort.Ints(numbers)
	for _, number := range numbers {
		expected := fmt.Sprintf("%d_%s", number, want[number])
		if got := stems[number]; got != expected {
			t.Errorf("migration %d is %q, want %q", number, got, expected)
		}
	}
}

// TestFirstSyncBlockAndFrozenUploadNumbersAreUnchanged covers the block the
// previous release shipped. Renumbering is cumulative, and these names are
// already recorded in deployed ledgers: shifting one now would either re-run or
// skip an applied migration on a live database.
func TestFirstSyncBlockAndFrozenUploadNumbersAreUnchanged(t *testing.T) {
	t.Parallel()

	stems := migrationStems(t)
	// The upload feature's block, exactly as the release that shipped it named
	// it. 657-660 are frozen on every deployed database.
	for number, suffix := range map[int]string{
		657: "attachment_upload_session",
		658: "attachment_upload_session_staging_key",
		659: "attachment_upload_session_due",
		660: "attachment_upload_session_workspace",
	} {
		expected := fmt.Sprintf("%d_%s", number, suffix)
		if got := stems[number]; got != expected {
			t.Errorf("frozen upload migration %d is %q, want %q; deployed ledgers recorded the original name", number, got, expected)
		}
	}
	// Upstream 657-696 shipped here as 661-700. Counting them catches a block
	// that lost or gained a file during the sync without failing a name check.
	const firstSyncCount = 696 - 657 + 1
	present := 0
	for number := 661; number <= 700; number++ {
		if _, ok := stems[number]; ok {
			present++
		}
	}
	if present != firstSyncCount {
		t.Errorf("the first synced block has %d migrations at 661-700, want %d", present, firstSyncCount)
	}
}

// TestRenumberedMigrationsHaveMatchingDirections pins the structural invariant
// the runner relies on for the block this sync added: each version ships exactly
// one .up.sql and one .down.sql. A rename that touched only one direction leaves
// `migrate down` unable to undo the version it just applied.
func TestRenumberedMigrationsHaveMatchingDirections(t *testing.T) {
	t.Parallel()

	dir, err := migrations.ResolveDir()
	if err != nil {
		t.Fatal(err)
	}
	for number := firstShiftedUpstreamNumber + latestUpstreamShift; number <= latestForkHead; number++ {
		paths, err := filepath.Glob(filepath.Join(dir, fmt.Sprintf("%03d_*.sql", number)))
		if err != nil {
			t.Fatal(err)
		}
		if upstreamGap(number - latestUpstreamShift) {
			if len(paths) != 0 {
				t.Errorf("reserved gap %d contains %v", number, paths)
			}
			continue
		}
		var up, down int
		for _, path := range paths {
			switch {
			case strings.HasSuffix(path, ".up.sql"):
				up++
			case strings.HasSuffix(path, ".down.sql"):
				down++
			}
		}
		if up != 1 || down != 1 {
			t.Errorf("migration %d has %d up and %d down file(s), want exactly one of each: %v", number, up, down, paths)
		}
	}
}
