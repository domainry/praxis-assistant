"""Compare a restored PostgreSQL candidate with Recorder's current protections."""

import json
from collections import Counter


# Only the current identifiers, authorization versions, and cleanup evidence
# need to cross the database boundary. Query text is owned by the inspector.
LIVE_COLUMNS = {
    "contact": "tenant_id text, contact_id text, deleted boolean, status text, voice_authorized_at bigint, voice_consent_epoch bigint",
    "contact_deletion": "tenant_id text, source_contact_id text, deleted boolean, status text, step bigint, sequence bigint",
    "recording_deletion": (
        "tenant_id text, source_recording_id text, audio_asset_id text, deleted boolean, status text, step bigint, sequence bigint"
    ),
    "person_memory": "tenant_id text, person_memory_id text, deleted boolean, status text",
    "voiceprint_enrollment": "tenant_id text, voiceprint_enrollment_id text, contact text, recording text",
    "transcript_segment": "tenant_id text, transcript_segment_id text, recording text",
}

PRIVATE_FINGERPRINTS = """
    WITH protected_fields AS (
        SELECT protected.key AS object_key, field.name
        FROM jsonb_each(%(private_fields)s::jsonb) AS protected
        CROSS JOIN LATERAL jsonb_array_elements_text(protected.value) AS field(name)
    ), audit_values AS (
        SELECT 'private_audit_snapshots' AS risk,
               jsonb_build_array(a.audit_event_id, a.tenant_id, a.object_key, a.record_id, a.family, a.event) AS identity,
               data.side, field.name, data.snapshot ->> field.name AS value
        FROM _audit_events AS a
        JOIN protected_fields AS field ON field.object_key = a.object_key
        CROSS JOIN LATERAL (VALUES ('before', a.before_json), ('after', a.after_json)) AS data(side, snapshot)
    ), operation_snapshots AS (
        SELECT operation_id, tenant_id, action_key, resource_type, resource_id, owner, kind,
               CASE owner WHEN 'record' THEN payload -> 'data' ELSE payload #> '{record,data}' END AS snapshot
        FROM (
            SELECT operation_id, tenant_id, action_key, resource_type, resource_id, owner, kind,
                   NULLIF(result_json, '')::jsonb AS payload
            FROM _operations
            WHERE (owner, kind) IN (('action', 'action.execution'), ('record', 'record.mutation'))
        ) AS receipts
    ), values_to_hash AS (
        SELECT risk, identity, side, name, value FROM audit_values
        UNION ALL
        SELECT 'private_operation_snapshots',
               jsonb_build_array(o.operation_id, o.tenant_id, o.action_key, o.resource_type, o.resource_id, o.owner, o.kind),
               'after', field.name, o.snapshot ->> field.name
        FROM operation_snapshots AS o
        JOIN protected_fields AS field ON field.object_key = o.resource_type
        WHERE jsonb_typeof(o.snapshot) = 'object'
        UNION ALL
        SELECT 'private_security_audit_paths',
               jsonb_build_array(audit_event_id, tenant_id, object_key, record_id, family, event),
               'metadata', 'path', metadata_json ->> 'path'
        FROM _audit_events WHERE family = 'runtime.security'
    )
    SELECT risk, identity, side, name, sha256(convert_to(value, 'UTF8')) AS fingerprint
    FROM values_to_hash WHERE value NOT IN ('', %(redacted)s)
"""


def database_identity(database):
    return database.execute("""
        SELECT current_database() AS name, oid, pg_postmaster_start_time() AS started
        FROM pg_catalog.pg_database WHERE datname = current_database()
    """).fetchone()


def tenant_ids(database):
    return {row["tenant_id"] for row in database.execute("SELECT tenant_id FROM _tenants")}


def recording_cleanup_receipts(database):
    return database.execute("""
        SELECT tenant_id, source_recording_id, audio_asset_id, owner_user_id, audio_owner, storage_key, status
        FROM recording_deletion WHERE NOT deleted AND status IN ('deleting', 'complete')
    """)


def deleting_without_receipts(candidate):
    return candidate.execute("""
        WITH stranded AS (
            SELECT 'contact' AS object_key FROM contact AS target
            WHERE NOT target.deleted AND target.status = 'deleting' AND NOT EXISTS (
                SELECT 1 FROM contact_deletion AS receipt
                WHERE receipt.tenant_id = target.tenant_id AND receipt.source_contact_id = target.contact_id
                  AND NOT receipt.deleted AND receipt.status = 'deleting'
            )
            UNION ALL
            SELECT 'recording' FROM recording AS target
            WHERE NOT target.deleted AND target.status = 'deleting' AND NOT EXISTS (
                SELECT 1 FROM recording_deletion AS receipt
                WHERE receipt.tenant_id = target.tenant_id AND receipt.source_recording_id = target.recording_id
                  AND NOT receipt.deleted AND receipt.status = 'deleting'
            )
        )
        SELECT object_key, count(*) AS affected FROM stranded GROUP BY object_key ORDER BY object_key
    """)


def pending_cleanup_without_jobs(database):
    """Find cleanup states without runnable jobs for the current sequence or cutoff."""
    # Recorder writes compact Go JSON and Runtime emits base64url cursors.
    # Match that stored representation without casting malformed payloads.
    # The pinned Runtime prohibits record timers from reclaiming failed or
    # expired action executions. It replays terminal failures. The timer may
    # still be scheduled with the original error before its next delivery.
    return database.execute(r"""
        WITH runnable AS (
            SELECT timer.tenant_id, timer.object_key, timer.record_id, timer.target_key, timer.timer_key, timer.payload_json
            FROM record_timer AS timer
            WHERE NOT timer.deleted AND timer.target_type = 'action' AND timer.due_at > 0
              AND timer.target_key IN ('recording_deletion.advance', 'contact_deletion.advance', 'contact.process_voiceprint_purge')
              AND (timer.status = 'scheduled' OR (timer.status = 'leased' AND timer.lease_expires_at > 0))
              AND NOT EXISTS (
                  SELECT 1 FROM _operations AS execution
                  WHERE (timer.status = 'scheduled' OR timer.lease_expires_at <= extract(epoch FROM now()) * 1000)
                    AND execution.tenant_id = timer.tenant_id
                    AND execution.owner = 'action' AND execution.kind = 'action.execution'
                    AND execution.reference = timer.record_timer_id AND execution.action_key = timer.target_key
                    AND execution.resource_type = timer.object_key AND execution.resource_id = timer.record_id
                    AND (execution.status IN ('failed_retryable', 'failed_terminal') OR (execution.status = 'processing'
                         AND coalesce(execution.lease_expires_at, 0) <= extract(epoch FROM now()) * 1000))
              )
        ), pending AS (
            SELECT tenant_id, recording_deletion_id AS receipt_id, sequence, 'recording_deletion' AS object_key
            FROM recording_deletion WHERE NOT deleted AND status = 'deleting'
            UNION ALL
            SELECT tenant_id, contact_deletion_id, sequence, 'contact_deletion'
            FROM contact_deletion WHERE NOT deleted AND status = 'deleting'
        ), stalled AS (
            SELECT pending.object_key FROM pending
            WHERE NOT EXISTS (
                SELECT 1 FROM runnable AS timer
                WHERE timer.tenant_id = pending.tenant_id AND timer.object_key = pending.object_key
                  AND timer.record_id = pending.receipt_id AND timer.target_key = pending.object_key || '.advance'
                  AND timer.timer_key = pending.receipt_id || '.' || pending.sequence::text
                  AND timer.payload_json = '{"sequence":' || pending.sequence::text || '}'
            )
            UNION ALL
            SELECT 'voiceprint_purge' FROM contact AS contact
            WHERE NOT contact.deleted AND contact.status <> 'deleting' AND contact.voice_purge_status = 'queued'
            AND NOT EXISTS (
                SELECT 1 FROM runnable AS timer
                WHERE timer.tenant_id = contact.tenant_id AND timer.object_key = 'contact'
                  AND timer.record_id = contact.contact_id AND timer.target_key = 'contact.process_voiceprint_purge'
                  AND contact.voice_purge_epoch > 1 AND contact.voice_purge_epoch <= contact.voice_consent_epoch
                  AND starts_with(timer.timer_key, contact.contact_id || '.voice-purge.' || contact.voice_purge_epoch::text || '.')
                  AND timer.payload_json ~ ('^\{"cutoff_epoch":' || contact.voice_purge_epoch::text || '(,"cursor":"[A-Za-z0-9_-]+")?\}$')
            )
        )
        SELECT object_key, count(*) AS affected FROM stalled GROUP BY object_key ORDER BY object_key
    """)


def restore_counts(current, candidate, checks):
    facts = {}
    ctes = ["snapshot AS (SELECT %s::jsonb AS facts)"]
    for table, declaration in LIVE_COLUMNS.items():
        names = ", ".join(column.strip().split()[0] for column in declaration.split(","))
        facts[table] = list(current.execute(f"SELECT {names} FROM {table}"))
        ctes.append(f"""
            live_{table} AS (
                SELECT fact.* FROM snapshot
                CROSS JOIN LATERAL jsonb_to_recordset(snapshot.facts -> '{table}') AS fact({declaration})
            )
        """)
    counters = []
    for query in checks.values():
        # The shared rules refer only to these two schema namespaces.
        body = query.replace("main.", "live_").replace("restored.", "")
        counters.append(f"SELECT %s::text AS risk, ({body}) AS affected")
    query = f"WITH {', '.join(ctes)} {' UNION ALL '.join(counters)}"
    return {row["risk"]: row["affected"] for row in candidate.execute(query, (json.dumps(facts), *checks))}


def private_reintroductions(current, candidate, private_fields, redacted):
    parameters = {"private_fields": json.dumps(private_fields), "redacted": redacted}

    def row_key(row):
        return row["risk"], tuple(row["identity"]), row["side"], row["name"]

    live = {row_key(row): row["fingerprint"] for row in current.execute(PRIVATE_FINGERPRINTS, parameters)}
    affected = {
        (row["risk"], tuple(row["identity"]))
        for row in candidate.execute(PRIVATE_FINGERPRINTS, parameters)
        if live.get(row_key(row)) != row["fingerprint"]
    }
    counts = Counter(risk for risk, _ in affected)
    return {risk: counts[risk] for risk in ("private_audit_snapshots", "private_operation_snapshots", "private_security_audit_paths")}
