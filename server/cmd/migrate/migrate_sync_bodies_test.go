package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/multica-ai/multica/server/internal/migrations"
)

// TestRenumberedMigrationBodiesAreTheUpstreamBytes is the half of a renumber a
// name check cannot see. A sync copies upstream's migration bytes and updates
// numeric prefixes and cross-references, because the SQL body is what makes the migration mean
// what upstream meant. A body that drifts here — an accidental edit, a rename
// applied to the neighbouring file, a conflict resolution that pasted the other
// side — gives a fresh install a schema an upgraded database never had.
//
// The digests were recorded from the reviewed sync tree, not computed at test
// time: a digest derived from the file it checks proves nothing. A future sync
// replaces the whole map, so each reviewed value is a deliberate act.
var renumberedUpstreamBodySHA256 = map[string]string{
	"701_autopilot_run_idempotency_key":             "2421d02f11aa02531baebad3dcd95e39d24e8bcc1875d2531127dbfa3a1626f2",
	"702_autopilot_run_idempotency_key_idx":         "adfc330e870a5ae280b2b8ece3d7f55856241d00962aabd60feef8531e81a484",
	"703_member_guest_role":                         "fa8d25997dd56a647aff92fb5aff8eaaecf1bb7131ab9afa138189e26f1534ad",
	"704_member_search_access":                      "81c6af206cc1631ae3f53eb13f29ad8e6468300449b6a5f19ca47ca65af6632a",
	"705_member_search_access_pkey_index":           "ec2a582b65dc1585dc5d354c80fc80f2c5375b6cfb3eb18d59529447d0dca296",
	"706_member_search_access_pkey":                 "1741c475ad657e05c0a185bee0bbf8bae355b3906dca181f65b4f345d991b9ec",
	"707_doc_comment":                               "13a64f92de132380a8899d09c1ba2cff161d0bb46f48aaf483df8c0dc39a72e9",
	"708_doc_comment_pkey_index":                    "cb0f7a95a5dea730dc3142ed904e2e30d5654e2e1f0e8489f1e64dcf4cbfbba7",
	"709_doc_comment_pkey":                          "0a785b09f67e35eeb620a116a0db8166725c1357f68229afd234367ca91946f8",
	"710_doc_comment_doc_idx":                       "5e9eebb0d52f1880e6b5d6d62f80585a533932a8a7ce5e90726164dfb440f49f",
	"711_doc_comment_workspace_idx":                 "62e69e02c2bf0ee63618182ad8e34b24217a4c43a24255500cb81a1dd41e17c0",
	"712_attachment_workspace_size_idx":             "ae99516224933567ff629a59a4593c03a2b5a089ceeb0d5cda87963816f78763",
	"713_drop_attachment_workspace_index":           "9a8f0c36afc77b736a40c712bc8f1555d43df8488adacea3eef073770965548e",
	"714_autopilot_quota_limit_notice":              "1f8d1b2d42c7fe4a03d260820817438d0cbf89861fec8d3c2dcc6da1d3fd5347",
	"715_dashboard_range_view":                      "5b398cff587417085f7716db2855b7010ff5b7fab3db3d3c54c976705fd40b4b",
	"716_dashboard_range_view_scope_idx":            "aea0602135525231b633915f0821433a17d3e7a303ba6fa2f831d9d75d3d2a8b",
	"717_doc_collab":                                "4f549627e7cd30cca591b424f701c1cfca831faee0a4c2e78c8d0aca5ee2c3fe",
	"718_doc_collab_state_pkey_index":               "26f4bda5d72f38553cb9f266c22bb08e5772b7a2aa6ffbc3b5a2d4ccfa671c42",
	"719_doc_collab_state_pkey":                     "3591dc7fca88c049f4890c5bad3d0b64dcbe4803ab8f5320d22f07bce83b8d34",
	"720_doc_revision_pkey_index":                   "0730ebeff1a5ea638edfa69e2a5d4a00365053e64ea7f9bc403986ccba83f83b",
	"721_doc_revision_pkey":                         "a86514f7ba5367a7705165a0bc07f972a314091f381728a72215c6a587202365",
	"722_auto_archive_prompt":                       "49587f1efe9c7bb89a5c3ae0c45873db5999d3fb722b670619029efe4dd33486",
	"723_remote_app_connection":                     "0666c7eae1abfb7dbfc5ce737cd2492685c563f50a0ec4a6f7ec7442efd93710",
	"724_remote_app_oauth_client_idx":               "1d00a39e285b5d491421ec1656080617570e2284f4ec200c1f1682be3347cacf",
	"725_remote_app_connection_owner_idx":           "f95a28d7b83c99a7d386123b5ff7d0300fe3d4ba915c7cc62495a7efb5a92e16",
	"726_auto_archive_agent_trigger_prompt":         "abb16d7931e2dd82de2d8c7cefce06d0cdfd8bc3167bd0cf4167ec3e99bca8cc",
	"727_issue_description_collab":                  "7c81b1e13fe6da481b39cbb130347fdc0d919db03221bc7432b588df06175cc7",
	"728_issue_description_collab_state_pkey_index": "31043e6ac38cdb6228bc175e19e9f77e56e89088741e2e7eb3d9a2ccf7b4bd99",
	"729_issue_description_collab_state_pkey":       "f16061aaf89e4ea7b197183d04a86a1ce8ae3895cbad7c12d1c1b3e08e27a8bb",
	"730_issue_description_revision_pkey_index":     "c5bf20083a3d6a27a36fbdf58fb9a5bb4145409880c3a51deb701fa9bb89d0c3",
	"731_issue_description_revision_pkey":           "be601dc3ac4d30fd131c25da4ae64cdf547e38b8c6f07394de95ebdcc7fe4df8",
	"732_app_account_requests":                      "7902c5a13b818f2b906ac76afad11c0d7e8dd2d05549ca8d30323add9c00ff6a",
	"733_remote_app_connection_workspace_idx":       "847af3637a2c74f281d92d423504d454417cbe34b6fd26c33afd415246371db0",
	"734_drop_remote_app_connection_owner_idx":      "a61a5fd5dffc3c84e856d765018f13e0a971cb832da78a94a9f5a921e3254834",
	"735_skill_revision":                            "d458e51d248e4ab8f7d6f6cbcd9d136896f8b481313e736ed792b23ae5294523",
	"736_comment_idempotency_receipt":               "9968f1a87dd45f6b7aea4fe6f7859bfb924244968acd9c1534fd31ffa3bf955d",
	"737_comment_idempotency_receipt_key":           "1b7af20f8a6093a8d596815697bda3f1f5f679e603920142cff4223f7bb9f3c6",
	"738_comment_idempotency_receipt_created":       "459dcf7272aaf152474824ac6fc4e848b5aad64ebfade9dbf2019fcae8ac6c06",
	"739_task_usage_hourly_squad_col":               "370535ad615ba85c21ffc449297f1eda08cef540d2b26ebedce8871d346e29aa",
	"740_task_usage_hourly_squad_uq_idx":            "1be46c162265a31d17d351a029ac02c8628854f27fac813f632ea9ba70bd9679",
	"741_task_usage_hourly_dirty_squad_uq_idx":      "12e94f08d223c35c42272d18f9f247a96fa1e8110aa166e749ede8fb69af2822",
	"742_task_usage_hourly_workspace_squad_idx":     "f55125249d4abb4e7627e32b2da1e040f8bc4a562e98a595d768f91d6215a252",
	"743_task_usage_hourly_squad_pipeline":          "82cd0319f69220a4bcc0a7fe1a4ca65b6cb93830060640c1b6a4826bcda05c58",
	"744_task_usage_hourly_drop_legacy_key":         "3b76bc03eb0cd19d7fe8cbb80e3859088a60780298240c3d1d6f8e1c35691ea6",
	"745_task_usage_hourly_dirty_drop_legacy_key":   "1c851cf8eb55c9bc8cb2b0c44d036e0e22d612d5ed067417293df021972dc90d",
	"746_task_usage_hourly_squad_rollback_merge":    "edf1a873ced448d2f2809cbe88ecc5bce908ff81fc2627a50f263b8058672a6a",
	"747_issue_blocker":                             "51a3bedcc901e510dc755949d35df119de6cda92b369e95687ffbff6fe0f8069",
	"748_issue_blocker_unique":                      "f68b89ff3df27db1b4fd542945db75d607599e35e67dea7b0af7346383945c78",
	"749_issue_blocker_reverse":                     "494b607bcd7c7ace086c930bc32ac61efa9b57ed431c776e5f198b5625d70c3b",
	"750_issue_blocker_rules":                       "a6040388f4f3793d8692b2f3335b4898ee3272141d143ebf0780ab4ef972ec77",
	"751_squad_handoff_mode":                        "c6fb3c8a3272ccbe7291e33fcf4ad79317a87ed2c1ce70b7b53e5cd3b5ce0147",
	"752_app_tool_call_quota_period":                "ac3fc0738682d366d3bd88f5eca1d0066e54348f02a1fd2e4b3ee591e9d14994",
	"753_app_tool_call_quota_period_scope_idx":      "228f78bdd2f756a01b5be6c72379240f40490cca2428665f784ef9343e220d4c",
	"754_app_tool_call_quota_columns":               "952e9975f461039b6a6c4aed11308cc411da3f0186636766a179d2a2d1d18bd2",
	"755_app_tool_call_workspace_metered_idx":       "aaf407b2cf98ed28dc2731e825b37e291628fead31e754e2acbc440838d677e5",
	"756_doc_comment_agent_runs":                    "f6d330b25b2ea8e21a65951081436b1829496645a80e0ed46851de800a97e409",
	"757_agent_task_queue_doc_idx":                  "9891f0c2fbf370015de3cbbe8245190c059ec2e6a6877b633221325a6fb1a36e",
	"758_issue_stage_blockers_skip_top_level":       "5cf01aa882eba4e021fd38fbf2e69b4805bf1d2ccda7dfe1a7f3b261994f6057",
	"759_task_usage_hourly_rollup_hour_key":         "62fd9d4e0dc6cf8bf133b631d65d2874349335d7027e35551aed08709ca2522f",
	"760_task_transcript_purge":                     "d603888e3663d4be3c671a99563ce40d57f0a286ba1638afb0c2889b3050a374",
	"761_verification_code_hash_and_lockout":        "3822e8892840def0f95c9e89524f317f7bf5db7bb328e427a322109013071b01",
	"762_verification_code_lockout_email_idx":       "c8b0641f4f09d30c602c441af53b61bb102bf9971aa591eeb61a2bbca6334a68",
	"763_agent_secret_sealed_columns":               "40508f57dfd206b1a3d8fa6ccc6c7f4d7ebef049148877618a82a742cb89ff49",
	"764_data_encryption_key":                       "fbfb5b5ec6e87f4f0cf5a33cd3fde1068200d4f127f1a1f6133b0af358df65db",
	"765_agent_tool_details_visibility":             "f04bd382111212e24a04a14006ac3a3ea245b48bfeefc20a61a2692b0a24d8d4",
	"766_issue_blocker_stage_covers_manual":         "7656f3bc27ad1076b880d5e50d39fc1020f4203c36986b77010fc124c6a74aed",
	"767_workspace_object_purge":                    "124d115d7e5c6a5d460c095d9924b873c092315e6c89711fe6322ef535aa47fc",
	"768_account_deletion":                          "06917244e1e8f97408aad5ed94128d4f452581111ec85a16f4b81b39a315a1a6",
	"769_account_deletion_user_idx":                 "7df33d44cb25c8c18ef82d33e81ddad6985ca67958515691ef3dd2c778cd8651",
	"770_account_deletion_due_idx":                  "e00d3c5ffe72449cee9eedad72c79ba7f0b5873f870c88f4a4ae5788a6ac5eae",
	"771_agent_task_queue_cancelled_by_idx":         "9676e901d6179972ea1d178f5771ac985d174a3c2a1decdc005eac9d4a4b2cf6",
	"772_workspace_deletion_pending":                "68d4806128f3767760c253b0166f19bfbcac6c8e31870e70ac6eed010f5bb9fc",
	"773_agent_task_first_dispatched_at":            "6c7c1bb7e157d26381fcda52ef40fca5d36efce3c898d4ab370afc0af0eb75b6",
	"774_task_token_user_idx":                       "6f26f967bdd62132d32ade89b6a0dbf3c6892a285be214114ffee8b8d7d5e406",
	"775_daemon_token_owner_idx":                    "60a4c5de9e1ba55b9f5b17a936d1c1f3eef8f013e46ed937cc6ceba53f9b4b7a",
	"776_cloud_agent_connection_owner_idx":          "d82ae4f9296083d71b7bfa893bd5c55b1dcbd03bc7c158295b654a2c0c4cbdff",
	"777_issue_unread_user_idx":                     "77c6a578f3791a54065c8cf96f75dc4a0b529402108288aa1c7590b9f9680808",
	"778_pinned_item_user_idx":                      "36c3cf8d21e6dd7c6b21379689c7623a3fe81848dafa614db03586e5e877962b",
	"779_notification_preference_user_idx":          "0b45913dea0edeb979a018bf9137f1a422bb438577f2d737f5f24f01cebe7b3e",
	"780_member_search_access_user_idx":             "a4e612068816ab6471e0fbac8a83c2981efa81249fb307f60d9968626e291b3f",
	"781_plugin_storage_user_scope_idx":             "459734346f857c4e17767bb99b49adeafe6dc055ff4a026ff1ed46f3c745a508",
	"782_chat_pinned_agent_user_idx":                "e21d602f7d65c769409eb65277ab867ce441c1c56b0869cb5657df4cc61bafa0",
	"783_comment_pinned_at":                         "67eded053922d734ff94c08939d2bacd6485ec698d5c28d03ef1a11d66271993",
	"784_comment_issue_pinned_idx":                  "fa71ffca10353525e04d81432dd81529598e3fa4a4bedb5ca8e6cc79d4a91988",
	"785_comment_pinned_at_validate":                "96d4445f3bda938aa115721a5f73034a2c32e5127f2313a482086726e7b74e89",
	"786_doc_position":                              "deef2d22a31e0ce3808f8797257b9a421ec0aea046498549be675af9a5bc421c",
	"787_project_folder_parent":                     "4609927e977f269b537c3fd403c0cff4e1621569af461c1ea9031eb695afc5e8",
	"788_project_folder_parent_name_idx":            "317f791e2e4730d2ba4183b51acef6eabc473165dc62e9cf7dad647eb0120a72",
	"789_project_folder_drop_workspace_name_idx":    "7f376850c89dd85e41d03ae737c6fc5fe860617644040b12f709e812278cad37",
	"790_issue_notify_cursor":                       "8b2853cfe9b14dbe219f4b5202647fd4ebb2b0bb571910c23006332bf53aa389",
	"791_issue_notify_cursor_pending_idx":           "036c9b27ba7cfc2d895a4ab0cc375279b653948f18e95ac2aa91615cb8dfaafc",
	"792_issue_notify_cursor_workspace_idx":         "49af2422b5594ea823fcd832f30177b61cd43516a6e4c9924bf3b16f49ee1ad4",
	"793_agent_task_queue_agent_active_index":       "d1f9f2ee7b4007460e0a3ff92cd29a68ea628cabd3ab3a73a4d0bbae3543b3c4",
	"794_agent_task_queue_status_statistics":        "73d9e91b9f3e85e09ee14abb76002f7ff14925fff0390b24aa9a3671bad8f685",
	"795_doc_visibility":                            "d4787cafe022a681f80f54657986fb8e6823917cf4079c177d050024aeda6347",
	"796_doc_owner_idx":                             "faa56b302c28d0d1d54a1b3dbb5cebca877caf58f78934c4bd9cdb142a39c0a9",
	"797_doc_folder_owner_idx":                      "9c9bf926f723dfefb5cb8a0c30af92325d818d8eaefaebf10cc52574943c0980",
	"798_user_git_identity":                         "218594905f624d63d033983480b6da494963bb27078e8953f54e8cef51577675",
	"799_personal_access_token_scopes":              "67302462d7ef48ff4bf0b9e5605e7ad4e5252b3054a38decd1532ff386bd851b",
	"800_mcp_oauth_tables":                          "e51a75a1d662111d5786d8d14d325df70cd481043b05868fe754957ada598abc",
	"801_mcp_oauth_token_hash_idx":                  "8d710edc50db2865567d6fed5d3483a42f20b99aafb2757f1119a92ef4339a46",
	"802_mcp_oauth_token_grant_idx":                 "d58933329c26dc180843181fb2bb428bce88f5d6407b54c52e2deafcd1903816",
	"803_mcp_oauth_grant_user_idx":                  "64c30edb7b47df551229cd3e153b792eeb55850bf5e2729996ee69b3f60f87f1",
	"804_mcp_oauth_grant_workspace_idx":             "facc8e30e8ba0970baf3e0b28533896dd3d2d0eb2d5d4bb1585247f461e66401",
	"805_mcp_oauth_token_workspace_idx":             "71f4b30d7f45a533a2aacb9f4acf2150429ecfdacd18ce5e5f950f5633dcdaf0",
	"806_mcp_oauth_auth_code_expires_idx":           "bd5d377357163cd9eebf50a98499234c0e54a75eedbe36d942507a11ed1e7eeb",
	"807_comment_actor_source":                      "906a655eedf355c3f8eace4fd774a503418ca2cd892f8be1c2b1f2f20469d629",
	"808_mcp_call_log":                              "7c5d99418e253b0480bd9ba2720d34b52a6948222c77ce0c8760045e57bed115",
	"809_mcp_call_log_ws_user_created_idx":          "2bfd319c339fd1923aa310c7d267aa8d96585614b52f6d0f08ec23f277a8c0a8",
	"810_mcp_call_log_created_at_idx":               "8a744ea2efb5373e545c6f761c0c79994a8fa766929627dd3f9d44a32a1e250d",
	"811_mcp_call_log_ws_created_idx":               "51445273cf272bdabdddb0d6457f6847fb71aab445891bd9d009ae48d9acca50",
	"812_personal_access_token_workspace_idx":       "b55654107cd51c3278e39b5e492bed6a61f5f863f464468627e2e4f854e06aff",
	"813_mcp_oauth_auth_code_workspace_idx":         "31a54def6bdd8650c4040ec0e6ba9ddbbad8a74a4f2fb9451d91e46a69ad923f",
	"814_mcp_oauth_auth_code_user_idx":              "39d0edc0432e64e1ddcb977f36ba7ea60943d2224fc9ed5612a6dcda36f4c67d",
	"815_mcp_oauth_token_user_idx":                  "5d3b2d415922b8b1885e2f7b06183f5e574dcaf4f4930a9d64f045e921d2820b",
	"816_mcp_oauth_grant_user_id_idx":               "931a04117fcbe675fedfbba67d5ff4415726aba0bd5cdf98fe8ef2589995bd89",
	"817_mcp_call_log_user_idx":                     "072745a87e16407ed0fb09d210d348b97c73bed1bb3546ae6525eb0db498569b",
	"818_lark_app_connection":                       "89d5e725c67facc635530ec24697621f1ffeda35e7f4f3ba503b29d4dccd3e3c",
	"819_lark_app_connection_owner_ws_idx":          "5b625a802a3de2613a67964c327242072880bab183a7ba7aec79064b8a2b1882",
	"820_channel_chat_session_binding_chat_idx":     "4e08540bd4a56f97e1c73d13cbd1569210c1f527e2c7a8888398376ef1086f85",
	"821_lark_app_connection_workspace_idx":         "977475436f1f286e1496832069662495eaf245ef4b53c09c72dd4fe8f50ba832",
	"822_lark_app_connection_auth_version":          "32b9ca9ca93efa4d0260aa3b15149e17ff0e46f77a5313648993b63bb4846cb0",
	"823_cli_login_code":                            "bf0c7fe1a18103240909df39a85c87fed5239a20b20cfc095026814eec155f49",
	"824_issue_wakeup_pr_conflicts_index":           "73c0f4d244b47d698c69b412320051a7ebb6f90d9c7f89068efe550d0f716daa",
	"825_task_usage_hourly_rollup_hour_range":       "caa48f030f075262631f408590bc6e3ded10a303e2ecb5e95bc6e220b3689543",
	"826_github_pr_open_draft_idx":                  "7e4e9a5e47fdd2949a146c520437aee08f4f40354932b9b40caa32423f51a197",
	"827_github_pr_check_run_incomplete_idx":        "6fc56b9e1780844de7d496261d733a2a1646d867676e13e7e7714c0b0e7e8672",
	"828_agent_active_name_unique_idx":              "0ef32772e35c0bf4bf8dc97b3182a120e0085ca3d869e02e3bf9e54be8299548",
	"829_agent_drop_name_unique_constraint":         "895a6589031fcc0428d3fc8961ddb17abb2fecf3ff80fbf680a9684bb0d1173d",
	"830_agent_name_unique_rollback_idx":            "85bdeef51ca1571b4943cc68ae39214d335034be879b0da101e7efe3b9833ff3",
	"831_cli_login_code_consumed_at":                "2def335810b1e32913cd65c3807875ae6e2d6cae109cd67c619e94b73fe14768",
	"832_cli_login_code_challenge_idx":              "71e1bca887dc78a3db3f38093ef65c9e3a8d6a31f9b6b6ac1853a19e9c1b5c8f",
	"833_cli_login_code_user_idx":                   "2416c45c72bb74379e5945130b38a4520df9e1aae2bf82745175ccc0e63e1661",
	"834_cli_login_code_unredeemed_expires_idx":     "967b88ea4923e0d2e14202545f2d03c2e8747d3e329835b5936b46a22aa3e341",
	"835_cli_login_code_consumed_idx":               "8990fe32ae89148953d73a64c87be5721872a614a1490e0eeb00bea4b1fbe679",
	"836_activity_log_status_changed_idx":           "6630495768927fad53d1ace70c9ee4facc0739362e1c3c08233640c2555ce072",

	"837_task_supplement_capability_issue_idx":            "e6c79e45824b3dc99aa540260fb934d50509a245e78e89ec93360b7809fc3449",
	"838_task_supplement_issue_idx":                       "6ff1f150d8911398c848040f9f57c9ec9ddb564959ee66adc7704fd20cdc405b",
	"839_issue_unread_issue_idx":                          "0bdb508910435664aad6becd69e495db246b5e1a37a407b9ba3275f1af3e4d2d",
	"840_issue_child_event_child_idx":                     "c5394f4c7cae7a2639f460be26d8cc2316f277d3e3286c5ffc6275b4f6dc10e7",
	"841_issue_child_event_parent_idx":                    "e5a24b1aef921b38d82f10c168c6f5a653ae4bfdb9bd1894029211f250c585b8",
	"842_task_usage_task_covering_idx":                    "4439a6e26a053f8d3b13ed4007be5c252a738d2188d738d4bfe9b28c337d161d",
	"843_comment_agent_question":                          "9322a2a8dec730689bdc382cf6852d9907f12b5305bd5fbb839e7869f31ce563",
	"844_comment_delegated_failure_unsettled_task_idx":    "3f85ee5089b68b2e8ed7f9cdca6ede5172bc81c05dd5ce917013c5552b5bd722",
	"845_skill_visibility":                                "4bad660f36a24972c4f0d4793254a38d51d96f2b5a4745e8d815e6922b7b473d",
	"846_issue_status_parks_agent":                        "5037b4c40a3edd21a460ad6c1da6fa2ffbbe565c62012bbc6eae84b4fa93c3e8",
	"851_autopilot_run_triggered_at_idx":                  "9146d204a3b07e11c5c14a2e51b4d2366d9a2efc2701570f0c193a4edcc7535d",
	"852_comment_delivery_obligation":                     "6bc51f83ca693e081cc37d7f1f2394125580e85c298b1a8029b1e2f34e3244d5",
	"853_comment_delivery_obligation_unique_idx":          "524903014bb3960e5023f6e4bee13e4b86c845e5e87d9c384c0980f2cf86874e",
	"854_comment_delivery_obligation_due_idx":             "88acc04621fbd3a3b3b14a29a661e4ba96c0b479aac7bfd11f402e6324ee6953",
	"855_runtime_rate_limit_workspace_idx":                "f14dec909fd807fb92869b711de368174cd1b0ea96973293428faad3cb729f77",
	"856_autopilot_schedule_changed_at":                   "4a644d91a5c03b5bfab353b29a95c6b6959ae4f4746b94dd19f3d12b844cab6e",
	"857_issue_status_parks_agent_nullable":               "2296c407177d23455a134df8e8512ee443c1537c1fdc1184f202266239df07f5",
	"860_comment_delivery_obligation_workspace_issue_idx": "497f6ed396928d7d049da4176f2753620f7dadd6b7c23d8f7f169b4f18615a98",
	"861_comment_delivery_obligation_agent_idx":           "4967e3101d837c60105648ac3cc914825ccceb17f58d634139cbf8da3aa2b8f6",
}

func TestRenumberedMigrationBodiesAreTheUpstreamBytes(t *testing.T) {
	t.Parallel()

	dir, err := migrations.ResolveDir()
	if err != nil {
		t.Fatal(err)
	}
	stems := migrationStems(t)
	for stem, want := range renumberedUpstreamBodySHA256 {
		raw, err := os.ReadFile(filepath.Join(dir, stem+".up.sql"))
		if err != nil {
			t.Errorf("%s: %v", stem, err)
			continue
		}
		sum := sha256.Sum256(raw)
		if got := hex.EncodeToString(sum[:]); got != want {
			t.Errorf("%s.up.sql changed: sha256 %s, want %s. Renumbering moves the numeric prefix only; re-record the digest deliberately after reviewing the new body", stem, got, want)
		}
		// The listed stem must be the one that ships at that number, so a stale
		// entry cannot keep describing a file some later rename replaced.
		number := 0
		for _, digit := range stem[:3] {
			number = number*10 + int(digit-'0')
		}
		if got := stems[number]; got != stem {
			t.Errorf("the digest table lists %s, but %d ships %q", stem, number, got)
		}
	}
	// And every shipped file in the block must be listed: an unlisted file is
	// one whose bytes no review recorded.
	for number := 701; number <= latestForkHead; number++ {
		stem, ok := stems[number]
		if !ok {
			continue
		}
		if _, listed := renumberedUpstreamBodySHA256[stem]; !listed {
			t.Errorf("%s has no recorded body digest", stem)
		}
	}
}
