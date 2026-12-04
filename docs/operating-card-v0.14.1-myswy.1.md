# v0.14.1-myswy.1 upgrade card

The starting release is `v0.13.0-myswy.1` at `603140a8b8ece6e1573f649d4b096e52d82185c8`. The upstream input is `v0.14.1` at `49e38a0be816eccb2da9fe466aeda74e791cc410`. MYS-3253 records the integration revision and protocol results. MYS-3252 records the independent restore rehearsal. Use the signed release's versioned archives, checksums and backend/web digests for installation after acceptance.

## NAS server

1. Record the actual Compose project, services, volumes, running digests, database extensions, ledger, business counts and free space. The distribution's default services are postgres, backend and frontend. The optional collab profile uses the upstream collab image at v0.14.1 and calls the backend on internal port 8096. Review the rendered candidate against the host configuration, including storage, authentication, CORS, network and backup settings.
2. Drain running tasks, stop writes and take a final database backup. Save configuration, old application digests, the signing secret for verification codes and any KMS dependencies. Restore the backup to an independent database and volume. Verify the old ledger and timestamps, representative data, indexes and upload-session associations.
3. Verify the candidate migrate binary and SQL checksums. On the restored database run `migrate up` twice. Starting at 759, the increases are 23 then 0, ending at `782_chat_pinned_agent_user_idx`. Upstream 756–778 occupy fork 760–782. Run `ADMIN_DSN="$RESTORED_DSN" bash scripts/mys3116-schema-acceptance.sh` and the previous release's read-only usage comparison. Check all prior ledger timestamps, data counts and index readiness. A lineage refusal or an incomplete schema requires investigation with the original ledger intact.
4. After the rehearsal passes, pin the NAS services to the release digests and perform the accepted migration under an independent supervisor. Verify process revisions, health, a signed-in read/write, CLI uploads of 0/50/100 MiB with download hashes, and a Chromium upload above the reverse-proxy limit. Verify deletion of published objects and eventual removal of late staging writes in an isolated workspace.

## Daemon compatibility and order

| Daemon | Server | Behavior to verify |
| --- | --- | --- |
| v0.13.0-myswy.1 | Candidate | Registration, heartbeat, reconnect and task terminal reports. Older daemons rely on stale dispatch recovery after a lost claim. |
| Candidate | Candidate | Registration, heartbeat and terminal reports. A held-task report permits earlier redelivery. A dispatch generation has a ten-minute delivery window. |
| Candidate | v0.13.0-myswy.1 | Verify registration, claim and terminal reports. The older server lacks the new generation deadline. |

Upgrade the NAS server first. Then update the 1324, NAS and nasU24 daemons separately. For each host record the active process, service unit, profile, updater and current version. Drain work before switching. Install its matching archive after checking the release checksum. Have an independent supervisor restart the service, and confirm the new executable path, full revision, registration, heartbeat, and one task completion before moving to the next host. Check that a single updater points to the fork. If a host fails, pause rollout and restore its previous binary and configuration.

## Authentication, encryption and rollback

A new server accepts an unexpired legacy plaintext login-code row. New codes use a purpose-specific HMAC bound to the normalized email. Preserve the configured verification-code secret or its JWT-secret fallback. After reverting to an older server, request a fresh code for any outstanding digest-only challenge.

With an empty key table, no sealed values and no KMS configuration, the server stores agent configuration in plaintext. Once sealed data exists, restore the append-only wrapped keys as well as access to the pinned KMS key, region and encryption context. The previous server reads placeholders (`{}`, `[]` or NULL) for sealed fields. A successful health check alone cannot verify an agent received its secrets. Check the required agent configuration on the isolated restore without displaying values. See [agent secret encryption](agent-secret-encryption.md).

Keep the original volume and the pre-upgrade backup. If the migration state is unknown, key material is unavailable or old-application compatibility has not been demonstrated, stop writes. Restore 759 to a new volume, start the previous application against it, verify representative reads, writes and a task, then switch the connection. Account for writes since the backup before switching. Application-only rollback requires isolated proof for that exact schema and configuration, including the old migration preflight and any sealed rows. Do not downgrade the production database in place.
