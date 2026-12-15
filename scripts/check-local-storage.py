"""Check Recorder storage in PostgreSQL."""

import argparse
import hashlib
import json
import os
import re
import stat
import sys
from datetime import datetime
from pathlib import Path


SHA256 = re.compile(r"[0-9a-f]{64}")
MAX_MANIFEST_BYTES = 2 * 1024 * 1024
PCM_FORMAT = "pcm_s16le_16k_mono"
DEFAULT_DATA = Path(__file__).resolve().parents[1] / "data"

sys.path.insert(0, str(DEFAULT_DATA.parent / "inference"))
from recorder_voice_vault import VOICEPRINT_ENCODING, VOICEPRINT_VECTOR_BYTES, VoiceprintVault, external_voiceprint_key, read_voiceprint_key

ASSETS = """
    SELECT audio_asset_id, tenant_id, owner_user_id, storage_key, original_format,
           source_bytes, source_sha256, wav_bytes, wav_format, wav_sha256, duration_ms
    FROM audio_asset WHERE NOT deleted
"""
RECORDINGS = """
    SELECT recording_id, tenant_id, owner_user_id, audio, source, duration_ms
    FROM recording WHERE NOT deleted
"""
RESTORE_RISKS = {
    "contacts_marked_for_deletion": """
        SELECT count(*) FROM restored.contact AS copy
        WHERE NOT copy.deleted AND (
            EXISTS (
                SELECT 1 FROM main.contact_deletion AS receipt
                WHERE receipt.tenant_id = copy.tenant_id AND receipt.source_contact_id = copy.contact_id
                  AND NOT receipt.deleted AND (receipt.status = 'complete'
                      OR (receipt.status = 'deleting' AND NOT COALESCE(copy.status = 'deleting', FALSE)))
            )
            OR EXISTS (
                SELECT 1 FROM restored.contact_deletion AS receipt
                WHERE receipt.tenant_id = copy.tenant_id AND receipt.source_contact_id = copy.contact_id
                  AND NOT receipt.deleted AND (receipt.status = 'complete'
                      OR (receipt.status = 'deleting' AND NOT COALESCE(copy.status = 'deleting', FALSE)))
            )
        )
    """,
    "recordings_marked_for_deletion": """
        SELECT count(*) FROM restored.recording AS copy
        WHERE NOT copy.deleted AND (
            EXISTS (
                SELECT 1 FROM main.recording_deletion AS receipt
                WHERE receipt.tenant_id = copy.tenant_id AND receipt.source_recording_id = copy.recording_id
                  AND NOT receipt.deleted AND (receipt.status = 'complete'
                      OR (receipt.status = 'deleting' AND (receipt.step > 13 OR NOT COALESCE(copy.status = 'deleting', FALSE))))
            )
            OR EXISTS (
                SELECT 1 FROM restored.recording_deletion AS receipt
                WHERE receipt.tenant_id = copy.tenant_id AND receipt.source_recording_id = copy.recording_id
                  AND NOT receipt.deleted AND (receipt.status = 'complete'
                      OR (receipt.status = 'deleting' AND (receipt.step > 13 OR NOT COALESCE(copy.status = 'deleting', FALSE))))
            )
        )
    """,
    "stale_voice_authorizations": """
        SELECT count(*) FROM restored.contact AS copy
        LEFT JOIN main.contact AS current
          ON current.tenant_id = copy.tenant_id AND current.contact_id = copy.contact_id AND NOT current.deleted
        LEFT JOIN main.contact_deletion AS receipt
          ON receipt.tenant_id = copy.tenant_id AND receipt.source_contact_id = copy.contact_id
             AND NOT receipt.deleted AND receipt.status IN ('deleting', 'complete')
        WHERE NOT copy.deleted AND copy.status = 'active' AND copy.voice_authorized_at > 0 AND (
            receipt.source_contact_id IS NOT NULL
            OR current.voice_consent_epoch > copy.voice_consent_epoch
            OR (current.voice_consent_epoch = copy.voice_consent_epoch
                AND (coalesce(current.voice_authorized_at, 0) <= 0 OR current.status <> 'active'))
        )
    """,
    "removed_person_memories": """
        SELECT count(*) FROM restored.person_memory AS copy
        JOIN main.person_memory AS current
          ON current.tenant_id = copy.tenant_id AND current.person_memory_id = copy.person_memory_id
        WHERE NOT current.deleted AND current.status = 'removed' AND NOT copy.deleted
          AND (NOT COALESCE(copy.status = 'removed', FALSE) OR coalesce(copy.content, '') <> '')
    """,
    "orphaned_voiceprints": """
        SELECT count(*) FROM restored.voiceprint_embedding AS copy
        WHERE NOT copy.deleted AND NOT EXISTS (
            SELECT 1 FROM restored.voiceprint_enrollment AS enrollment
            WHERE enrollment.tenant_id = copy.tenant_id AND enrollment.voiceprint_enrollment_id = copy.enrollment
              AND NOT enrollment.deleted
        )
    """,
    "orphaned_memory_evidence": """
        SELECT count(*) FROM restored.memory_evidence AS copy
        WHERE NOT copy.deleted AND NOT EXISTS (
            SELECT 1 FROM restored.person_memory AS memory
            WHERE memory.tenant_id = copy.tenant_id AND memory.person_memory_id = copy.memory AND NOT memory.deleted
        )
    """,
    "orphaned_voice_match_references": """
        SELECT count(*) FROM restored.speaker_voice_match AS copy
        WHERE NOT copy.deleted AND (
            (coalesce(copy.enrollment, '') <> '' AND NOT EXISTS (
                SELECT 1 FROM restored.voiceprint_enrollment AS enrollment
                WHERE enrollment.tenant_id = copy.tenant_id AND enrollment.voiceprint_enrollment_id = copy.enrollment
                  AND NOT enrollment.deleted
            ))
            OR (coalesce(copy.source_segment, '') <> '' AND NOT EXISTS (
                SELECT 1 FROM restored.transcript_segment AS segment
                WHERE segment.tenant_id = copy.tenant_id AND segment.transcript_segment_id = copy.source_segment
                  AND NOT segment.deleted
            ))
        )
    """,
    "revoked_voiceprints": """
        SELECT count(*) FROM restored.voiceprint_embedding AS embedding
        JOIN restored.voiceprint_enrollment AS enrollment
          ON enrollment.tenant_id = embedding.tenant_id AND enrollment.voiceprint_enrollment_id = embedding.enrollment
             AND NOT enrollment.deleted
        LEFT JOIN main.contact AS current
          ON current.tenant_id = enrollment.tenant_id AND current.contact_id = enrollment.contact AND NOT current.deleted
        LEFT JOIN main.contact_deletion AS receipt
          ON receipt.tenant_id = enrollment.tenant_id AND receipt.source_contact_id = enrollment.contact
             AND NOT receipt.deleted AND receipt.status IN ('deleting', 'complete')
        WHERE NOT embedding.deleted AND (
            receipt.source_contact_id IS NOT NULL
            OR current.voice_consent_epoch > enrollment.consent_epoch
            OR (current.voice_consent_epoch = enrollment.consent_epoch
                AND (coalesce(current.voice_authorized_at, 0) <= 0 OR NOT COALESCE(current.status = 'active', FALSE)))
            OR NOT EXISTS (
                SELECT 1 FROM restored.contact AS copy
                WHERE copy.tenant_id = enrollment.tenant_id AND copy.contact_id = enrollment.contact
                  AND NOT copy.deleted AND copy.status = 'active' AND copy.voice_authorized_at > 0
                  AND copy.voice_consent_epoch = enrollment.consent_epoch
            )
            OR EXISTS (
                SELECT 1 FROM restored.contact_deletion AS candidate_receipt
                WHERE candidate_receipt.tenant_id = enrollment.tenant_id AND candidate_receipt.source_contact_id = enrollment.contact
                  AND NOT candidate_receipt.deleted AND candidate_receipt.status IN ('deleting', 'complete')
            )
        )
    """,
}

# Stage indices match CleanContactDeletion and CleanDeletionStep in the
# recording Runtime bindings. The receipt's step is the next stage to run.
CONTACT_REFERENCE_STAGES = {
    "person_memory": (("contact", 1),),
    "voiceprint_enrollment": (("contact", 3),),
    "speaker_assignment": (("contact", 5),),
    "occasion_participant": (("contact", 6),),
    "recording_summary": (("source_contact", 7),),
    "action_item": (("source_contact", 8), ("assignee", 9)),
}

RECORDING_REFERENCE_STAGES = {
    "analysis_job": 0,
    "recording_summary": 1,
    "action_item": 2,
    "transcript_segment_origin": 3,
    "memory_evidence": 4,
    "voiceprint_enrollment": 6,
    "speaker_assignment": 7,
    "recording_occasion_range": 9,
    "transcript_segment": 10,
    "transcript": 11,
    "note_generation_checkpoint": 12,
}

# Losing a deletion receipt or rolling back a consent version also removes
# evidence that a subsequent restore needs, even if this copy has no old data.
RESTORE_PROTECTION_LOSS = {
    "contact_deletion_receipts": """
        SELECT count(*) FROM main.contact_deletion AS receipt
        WHERE NOT receipt.deleted AND receipt.status IN ('deleting', 'complete') AND NOT EXISTS (
            SELECT 1 FROM restored.contact_deletion AS copy
            WHERE copy.tenant_id = receipt.tenant_id AND copy.source_contact_id = receipt.source_contact_id
              AND NOT copy.deleted AND (copy.status = 'complete' OR (
                  receipt.status = 'deleting' AND copy.status = 'deleting'
                  AND copy.sequence >= receipt.sequence AND copy.step >= receipt.step
              ))
        )
    """,
    "recording_deletion_receipts": """
        SELECT count(*) FROM main.recording_deletion AS receipt
        WHERE NOT receipt.deleted AND receipt.status IN ('deleting', 'complete') AND NOT EXISTS (
            SELECT 1 FROM restored.recording_deletion AS copy
            WHERE copy.tenant_id = receipt.tenant_id AND copy.source_recording_id = receipt.source_recording_id
              AND NOT copy.deleted AND (copy.status = 'complete' OR (
                  receipt.status = 'deleting' AND copy.status = 'deleting'
                  AND copy.sequence >= receipt.sequence AND copy.step >= receipt.step
              ))
        )
    """,
    # The first grant uses epoch 1. Subsequent epochs can supersede a grant.
    "voice_consent_versions": """
        SELECT count(*) FROM main.contact AS current
        WHERE NOT current.deleted AND current.voice_consent_epoch > 1
          AND NOT EXISTS (
              SELECT 1 FROM main.contact_deletion AS receipt
              WHERE receipt.tenant_id = current.tenant_id AND receipt.source_contact_id = current.contact_id
                AND NOT receipt.deleted AND receipt.status IN ('deleting', 'complete')
          )
          AND NOT EXISTS (
              SELECT 1 FROM restored.contact AS copy
              WHERE copy.tenant_id = current.tenant_id AND copy.contact_id = current.contact_id AND NOT copy.deleted
                AND copy.voice_consent_epoch >= current.voice_consent_epoch
          )
    """,
}

# These are the fields removed from Recorder's canonical audit snapshots by
# backend/internal/composition/record_audit.go. Older Runtime receipts also
# stored canonical records under result_json.record.data or result_json.data.
PRIVATE_SNAPSHOT_FIELDS = {
    "action_item": ["text"],
    "contact": ["name", "notes"],
    "note_generation_checkpoint": ["checkpoint_payload", "contact_refs"],
    "recording_summary": ["text"],
    "occasion": ["title", "location", "notes"],
    "person_memory": ["content"],
    "recording": ["title"],
    "scene": ["name"],
    "transcript_segment": ["text", "model_text"],
    "voiceprint_embedding": ["vector_f32le"],
}
REDACTED = "[REDACTED]"
POSTGRES_PRIVATE_LOG_SETTINGS = {
    "log_min_messages": {"fatal", "panic"},
    "log_error_verbosity": {"terse"},
    "log_min_error_statement": {"panic"},
    "log_statement": {"none"},
    "log_duration": {"off"},
    "log_min_duration_statement": {"-1"},
    "log_min_duration_sample": {"-1"},
    "log_transaction_sample_rate": {"0"},
    "log_parameter_max_length": {"0"},
    "log_parameter_max_length_on_error": {"0"},
}
def restored_contact_references_sql():
    counts = []
    for table, fields in CONTACT_REFERENCE_STAGES.items():
        references = " OR ".join(
            f"(copy.{field} = receipt.source_contact_id AND (receipt.status = 'complete' OR receipt.step > {stage}))"
            for field, stage in fields
        )
        counts.append(f"""
            SELECT count(*) AS affected FROM restored.{table} AS copy
            WHERE NOT copy.deleted AND EXISTS (
                SELECT 1 FROM contact_cleanup AS receipt WHERE receipt.tenant_id = copy.tenant_id
                  AND ({references})
            )
        """)
    counts.extend([
        """SELECT count(*) AS affected FROM restored.memory_evidence AS copy
           JOIN restored.person_memory AS memory
             ON memory.tenant_id = copy.tenant_id AND memory.person_memory_id = copy.memory
           WHERE NOT copy.deleted AND EXISTS (
               SELECT 1 FROM contact_cleanup AS receipt WHERE receipt.tenant_id = memory.tenant_id
                 AND receipt.source_contact_id = memory.contact AND (receipt.status = 'complete' OR receipt.step > 0)
           )""",
        """SELECT count(*) AS affected FROM restored.note_generation_checkpoint AS copy
           WHERE NOT copy.deleted AND EXISTS (
               SELECT 1 FROM contact_cleanup AS receipt WHERE receipt.tenant_id = copy.tenant_id
                 AND strpos(copy.contact_refs, '|' || receipt.source_contact_id || '|') > 0
                 AND (receipt.status = 'complete' OR receipt.step > 10)
           )""",
        """SELECT count(*) AS affected FROM restored.speaker_voice_match AS copy
           WHERE NOT copy.deleted AND (
               EXISTS (
                   SELECT 1 FROM contact_cleanup AS receipt WHERE receipt.tenant_id = copy.tenant_id
                     AND receipt.source_contact_id = copy.contact AND (receipt.status = 'complete' OR receipt.step > 4)
               )
               OR EXISTS (
                   SELECT 1 FROM cleared_enrollments AS link WHERE link.tenant_id = copy.tenant_id
                     AND link.voiceprint_enrollment_id = copy.enrollment
               )
           )""",
    ])
    return f"""
        WITH contact_cleanup AS (
            SELECT tenant_id, source_contact_id, status, step FROM main.contact_deletion
            WHERE NOT deleted AND status IN ('deleting', 'complete')
            UNION ALL
            SELECT tenant_id, source_contact_id, status, step FROM restored.contact_deletion
            WHERE NOT deleted AND status IN ('deleting', 'complete')
        ), cleared_enrollments AS (
            SELECT tenant_id, voiceprint_enrollment_id FROM (
                SELECT tenant_id, voiceprint_enrollment_id, contact FROM main.voiceprint_enrollment
                UNION ALL
                SELECT tenant_id, voiceprint_enrollment_id, contact FROM restored.voiceprint_enrollment
            ) AS link
            WHERE EXISTS (
                SELECT 1 FROM contact_cleanup AS receipt WHERE receipt.tenant_id = link.tenant_id
                  AND receipt.source_contact_id = link.contact AND (receipt.status = 'complete' OR receipt.step > 2)
            )
        )
        SELECT CAST(sum(affected) AS bigint) FROM ({" UNION ALL ".join(counts)}) AS checks
    """


def restored_recording_references_sql():
    counts = [
        f"""SELECT count(*) AS affected FROM restored.{table} AS copy
            WHERE NOT copy.deleted AND EXISTS (
                SELECT 1 FROM recording_cleanup AS receipt
                WHERE receipt.tenant_id = copy.tenant_id AND receipt.source_recording_id = copy.recording
                  AND (receipt.status = 'complete' OR receipt.step > {stage})
            )"""
        for table, stage in RECORDING_REFERENCE_STAGES.items()
    ]
    counts.extend([
        """SELECT count(*) AS affected FROM restored.audio_asset AS copy
           WHERE NOT copy.deleted AND EXISTS (
               SELECT 1 FROM recording_cleanup AS receipt WHERE receipt.tenant_id = copy.tenant_id
                 AND receipt.audio_asset_id = copy.audio_asset_id AND (receipt.status = 'complete' OR receipt.step > 14)
           )""",
        """SELECT count(*) AS affected FROM restored.voiceprint_embedding AS copy
           WHERE NOT copy.deleted AND EXISTS (
               SELECT 1 FROM cleared_enrollments AS enrollment
               WHERE enrollment.tenant_id = copy.tenant_id AND enrollment.voiceprint_enrollment_id = copy.enrollment
           )""",
        """SELECT count(*) AS affected FROM restored.speaker_voice_match AS copy
           WHERE NOT copy.deleted AND (
               EXISTS (
                   SELECT 1 FROM recording_cleanup AS receipt
                   WHERE receipt.tenant_id = copy.tenant_id AND receipt.source_recording_id = copy.recording
                     AND (receipt.status = 'complete' OR receipt.step > 8)
               )
               OR EXISTS (
                   SELECT 1 FROM cleared_enrollments AS enrollment
                   WHERE enrollment.tenant_id = copy.tenant_id AND enrollment.voiceprint_enrollment_id = copy.enrollment
               )
               OR EXISTS (
                   SELECT 1 FROM removed_segments AS segment
                   WHERE segment.tenant_id = copy.tenant_id AND segment.transcript_segment_id = copy.source_segment
               )
           )""",
    ])
    # Include targets in either database, even if marked deleted, to find
    # cross-recording links to records whose cleanup has already run.
    return f"""
        WITH recording_cleanup AS (
            SELECT tenant_id, source_recording_id, audio_asset_id, status, step FROM main.recording_deletion
            WHERE NOT deleted AND status IN ('deleting', 'complete')
            UNION ALL
            SELECT tenant_id, source_recording_id, audio_asset_id, status, step FROM restored.recording_deletion
            WHERE NOT deleted AND status IN ('deleting', 'complete')
        ), cleared_enrollments AS (
            SELECT tenant_id, voiceprint_enrollment_id FROM (
                SELECT tenant_id, voiceprint_enrollment_id, recording FROM main.voiceprint_enrollment
                UNION ALL
                SELECT tenant_id, voiceprint_enrollment_id, recording FROM restored.voiceprint_enrollment
            ) AS link
            WHERE EXISTS (
                SELECT 1 FROM recording_cleanup AS receipt WHERE receipt.tenant_id = link.tenant_id
                  AND receipt.source_recording_id = link.recording AND (receipt.status = 'complete' OR receipt.step > 5)
            )
        ), removed_segments AS (
            SELECT tenant_id, transcript_segment_id FROM (
                SELECT tenant_id, transcript_segment_id, recording FROM main.transcript_segment
                UNION ALL
                SELECT tenant_id, transcript_segment_id, recording FROM restored.transcript_segment
            ) AS link
            WHERE EXISTS (
                SELECT 1 FROM recording_cleanup AS receipt WHERE receipt.tenant_id = link.tenant_id
                  AND receipt.source_recording_id = link.recording AND (receipt.status = 'complete' OR receipt.step > 10)
            )
        )
        SELECT CAST(sum(affected) AS bigint) FROM ({" UNION ALL ".join(counts)}) AS checks
    """


def matches_file(path, size, digest):
    try:
        meta = path.lstat()
        if not stat.S_ISREG(meta.st_mode) or meta.st_size != size:
            return False
        with path.open("rb") as stream:
            return hashlib.file_digest(stream, "sha256").hexdigest() == digest
    except OSError:
        return False


def is_directory(path):
    try:
        return stat.S_ISDIR(path.lstat().st_mode)
    except OSError:
        return False


def path_present(path):
    try:
        path.lstat()
        return True
    except FileNotFoundError:
        return False


def owner_deletion_markers(directory):
    keys = set()
    if not is_directory(directory):
        return keys, int(path_present(directory))
    invalid = 0
    for marker in directory.iterdir():
        if SHA256.fullmatch(marker.name) and is_directory(marker) and not any(marker.iterdir()):
            keys.add(marker.name)
        else:
            invalid += 1
    return keys, invalid


def audio_deletion_markers(audio):
    if not is_directory(audio):
        return None, 0
    markers = set()
    invalid = 0
    for owner in audio.iterdir():
        if not SHA256.fullmatch(owner.name):
            continue
        if not is_directory(owner):
            invalid += 1
            continue
        keys, owner_invalid = owner_deletion_markers(owner / ".deleted")
        markers.update((owner.name, key) for key in keys)
        invalid += owner_invalid
    return markers, invalid


def deleted_audio_present(audio, owner, key):
    directory = audio / owner
    if not is_directory(directory):
        return False
    if path_present(directory / key):
        return True
    drafts = (directory / ".captures", directory / ".file-uploads")
    return any(is_directory(draft) and path_present(draft / key) for draft in drafts)


def audio_owner_directory(tenant, owner):
    return hashlib.sha256("\x00".join(("recorder-owner-v1", tenant, owner)).encode("utf-8")).hexdigest()


def manifest_matches(path, asset):
    try:
        meta = path.lstat()
        if not stat.S_ISREG(meta.st_mode) or meta.st_size > MAX_MANIFEST_BYTES:
            return False
        with path.open("rb") as stream:
            document = json.load(stream)
        return isinstance(document, dict) and document.get("audio") == {
            "storage_key": asset["storage_key"], "original_format": asset["original_format"],
            "source_bytes": asset["source_bytes"], "source_sha256": asset["source_sha256"],
            "wav_bytes": asset["wav_bytes"], "wav_sha256": asset["wav_sha256"],
            "duration_ms": asset["duration_ms"],
        }
    except (OSError, ValueError):
        return False


def verify_audio(db, audio):
    findings = []
    checked = 0
    assets = {asset["audio_asset_id"]: asset for asset in db.execute(ASSETS)}
    recordings = list(db.execute(RECORDINGS))
    remaining = set(assets)
    locations = set()
    for item in recordings:
        key = item["audio"]
        scope = {"recording": item["recording_id"]}
        asset = assets.get(key)
        if asset is None:
            findings.append({"code": "missing_audio_asset", **scope})
            continue
        remaining.discard(key)
        if any(not item[field] or item[field] != asset[field] for field in ("tenant_id", "owner_user_id", "duration_ms")):
            findings.append({"code": "audio_asset_scope_or_duration_mismatch", **scope})
            continue
        if not all(isinstance(asset[field], str) and SHA256.fullmatch(asset[field])
                   for field in ("storage_key", "wav_sha256", "source_sha256")):
            findings.append({"code": "invalid_audio_asset_checksum_or_key", **scope})
            continue
        if asset["wav_format"] != PCM_FORMAT:
            findings.append({"code": "unexpected_wav_format", **scope})
        if item["source"] not in ("file", "microphone"):
            findings.append({"code": "invalid_recording_source", **scope})
            continue
        owner = audio_owner_directory(item["tenant_id"], item["owner_user_id"])
        directory = audio / owner / asset["storage_key"]
        if directory in locations:
            findings.append({"code": "audio_files_shared_by_multiple_recordings", **scope})
            continue
        locations.add(directory)
        if not is_directory(audio) or not is_directory(directory.parent) or not is_directory(directory):
            findings.append({"code": "missing_audio_directory", **scope})
            continue
        checked += 1
        if not matches_file(directory / "normalized.wav", asset["wav_bytes"], asset["wav_sha256"]):
            findings.append({"code": "wav_size_or_checksum_mismatch", **scope})
        original = directory / "original"
        if item["source"] == "file" or original.exists() or original.is_symlink():
            if not matches_file(original, asset["source_bytes"], asset["source_sha256"]):
                findings.append({"code": "original_size_or_checksum_mismatch", **scope})
        elif (asset["source_bytes"], asset["source_sha256"]) != (asset["wav_bytes"], asset["wav_sha256"]):
            findings.append({"code": "capture_source_metadata_mismatch", **scope})
        receipt = directory / ("file-upload.json" if item["source"] == "file" else "capture.json")
        if not receipt.exists() and not receipt.is_symlink():
            findings.append({"code": "audio_receipt_missing", **scope})
        elif not manifest_matches(receipt, asset):
            findings.append({"code": "audio_receipt_mismatch", **scope})

    for key in sorted(remaining):
        findings.append({"code": "unreferenced_audio_asset", "asset": key})
    disk_drafts = {"captures": 0, "file_uploads": 0, "temporary": 0}
    deletion_fences = 0
    if not is_directory(audio):
        findings.append({"code": "missing_audio_root"})
    else:
        for owner in sorted(audio.iterdir()):
            if owner.name == ".gitkeep":
                continue
            if not SHA256.fullmatch(owner.name) or not is_directory(owner):
                findings.append({"code": "unexpected_audio_owner_entry"})
                continue
            for directory in sorted(owner.iterdir()):
                if directory.name in (".captures", ".file-uploads") and is_directory(directory):
                    group = "captures" if directory.name == ".captures" else "file_uploads"
                    disk_drafts[group] += sum(1 for _ in directory.iterdir())
                elif directory.name.startswith(".audio-") and is_directory(directory):
                    disk_drafts["temporary"] += 1
                elif directory.name == ".deleted":
                    keys, invalid = owner_deletion_markers(directory)
                    deletion_fences += len(keys)
                    if invalid:
                        findings.append({"code": "unexpected_audio_deletion_marker", "owner": owner.name, "count": invalid})
                    present = sum(deleted_audio_present(audio, owner.name, key) for key in keys)
                    if present:
                        findings.append({"code": "deleted_audio_still_present", "owner": owner.name, "count": present})
                elif SHA256.fullmatch(directory.name) and is_directory(directory):
                    if directory not in locations:
                        findings.append({"code": "unreferenced_audio_directory", "owner": owner.name, "asset": directory.name})
                else:
                    findings.append({"code": "unexpected_audio_file_entry", "owner": owner.name})
    return {
        "recordings": len(recordings), "assets": len(assets), "checked_audio_directories": checked,
        "drafts": disk_drafts, "deletion_fences": deletion_fences, "findings": findings,
    }


def verify_voiceprints(db, data, external_key, report):
    counts = db.execute("""
        SELECT count(*) AS total, count(CASE WHEN vector_encoding = %s THEN 1 END) AS encrypted
        FROM voiceprint_embedding WHERE NOT deleted
    """, (VOICEPRINT_ENCODING,)).fetchone()
    total, encrypted = counts["total"], counts["encrypted"]
    report["voiceprint_vectors"] = total
    report["checked_voiceprint_vectors"] = 0
    findings = report["findings"]
    if total != encrypted:
        findings.append({"code": "unsupported_voiceprint_vector_encoding", "count": total - encrypted})
    if not encrypted:
        return
    key = read_voiceprint_key(data, external_key)
    if key is None:
        findings.append({"code": "missing_or_invalid_voiceprint_key", "count": encrypted})
        return

    vault = VoiceprintVault(key)
    vector = bytearray(VOICEPRINT_VECTOR_BYTES)
    failed = 0
    try:
        for row in db.execute("""
            SELECT tenant_id, enrollment, vector_f32le FROM voiceprint_embedding
            WHERE NOT deleted AND vector_encoding = %s
        """, (VOICEPRINT_ENCODING,)):
            tenant, enrollment, encoded = row["tenant_id"], row["enrollment"], row["vector_f32le"]
            report["checked_voiceprint_vectors"] += 1
            try:
                vault.decrypt_into(tenant, enrollment, encoded, vector)
            except ValueError:
                failed += 1
    finally:
        vector[:] = bytes(VOICEPRINT_VECTOR_BYTES)
    if failed:
        findings.append({"code": "voiceprint_vector_authentication_failed", "count": failed})


def inventory_report(since_ms, audit_rows, operation_rows, findings):
    return {
        "status": "needs_review" if findings else "ok",
        "since_ms": since_ms,
        "checked_audit_events": audit_rows,
        "checked_operation_receipts": operation_rows,
        "findings": [
            {"source": source, "object_key": key, "count": count, "first_seen_ms": first, "last_seen_ms": last}
            for source, key, count, first, last in findings
        ],
    }


def postgres_privacy_inventory(db, since_ms):
    parameters = {"private_fields": json.dumps(PRIVATE_SNAPSHOT_FIELDS), "redacted": REDACTED, "since_ms": since_ms}
    counts = db.execute("""
        SELECT (SELECT count(*) FROM _audit_events WHERE created_at >= %(since_ms)s) AS audit,
               (SELECT count(*) FROM _operations WHERE created_at >= %(since_ms)s) AS operations
    """, parameters).fetchone()
    findings = db.execute("""
        WITH protected_fields AS (
            SELECT protected.key AS object_key, field.name
            FROM jsonb_each(%(private_fields)s::jsonb) AS protected
            CROSS JOIN LATERAL jsonb_array_elements_text(protected.value) AS field(name)
        ), receipts AS (
            SELECT resource_type, created_at, owner, NULLIF(result_json, '')::jsonb AS payload
            FROM _operations WHERE created_at >= %(since_ms)s
              AND (owner, kind) IN (('action', 'action.execution'), ('record', 'record.mutation'))
        ), operation_snapshots AS (
            SELECT resource_type, created_at,
                   CASE owner WHEN 'record' THEN payload -> 'data' ELSE payload #> '{record,data}' END AS data
            FROM receipts
        ), snapshots AS (
            SELECT 'audit_snapshot' AS source, object_key, created_at, before_json, after_json
            FROM _audit_events WHERE created_at >= %(since_ms)s
            UNION ALL
            SELECT 'operation_snapshot', resource_type, created_at, NULL::jsonb, data
            FROM operation_snapshots WHERE jsonb_typeof(data) = 'object'
        ), retained AS (
            SELECT source, object_key, created_at FROM snapshots AS snapshot
            WHERE EXISTS (
                SELECT 1 FROM protected_fields AS field WHERE field.object_key = snapshot.object_key
                  AND (snapshot.before_json ->> field.name NOT IN ('', %(redacted)s)
                       OR snapshot.after_json ->> field.name NOT IN ('', %(redacted)s))
            )
            UNION ALL
            SELECT 'security_audit_path', 'runtime.security', created_at FROM _audit_events
            WHERE created_at >= %(since_ms)s AND family = 'runtime.security'
              AND metadata_json ->> 'path' NOT IN ('', %(redacted)s)
        )
        SELECT source, object_key, count(*) AS count, min(created_at) AS first, max(created_at) AS last
        FROM retained GROUP BY source, object_key ORDER BY source, object_key
    """, parameters)
    values = [(row["source"], row["object_key"], row["count"], row["first"], row["last"]) for row in findings]
    return inventory_report(since_ms, counts["audit"], counts["operations"], values)


def postgres_sources():
    from functools import partial
    from recorder_evidence import audio_root, read_snapshot, snapshot_schema

    project = DEFAULT_DATA.parent
    credentials = project / (os.environ.get("DATABASE_DSN_FILE", "").strip() or "data/postgres/.runtime-dsn")
    # A restore candidate must be inspected in the same namespace as the live data.
    return audio_root(), credentials, partial(read_snapshot, schema=snapshot_schema(credentials))


def postgres_log_privacy_findings(db):
    settings = {
        row["name"]: row["setting"]
        for row in db.execute(
            "SELECT name, setting FROM pg_settings WHERE name = ANY(%s)",
            (list(POSTGRES_PRIVATE_LOG_SETTINGS),),
        )
    }
    return [
        {"source": "postgres_log_policy", "setting": name}
        for name, allowed in POSTGRES_PRIVATE_LOG_SETTINGS.items()
        if settings.get(name) not in allowed
    ]


def postgres_cleanup_findings(database, prefix):
    from postgres_restore import deleting_without_receipts, pending_cleanup_without_jobs

    return [
        {"code": f"{prefix}_deleting_{row['object_key']}_without_receipt", "count": row["affected"]}
        for row in deleting_without_receipts(database)
    ] + [
        {"code": f"{prefix}_{row['object_key']}_without_job", "count": row["affected"]}
        for row in pending_cleanup_without_jobs(database)
    ]


def check_postgres(*, since_ms=None, external_key=None):
    audio, credentials, read_postgres_snapshot = postgres_sources()
    with read_postgres_snapshot(credentials) as db:
        if since_ms is not None:
            report = postgres_privacy_inventory(db, since_ms)
            report["findings"].extend(postgres_log_privacy_findings(db))
            report["status"] = "needs_review" if report["findings"] else "ok"
        else:
            report = verify_audio(db, audio)
            verify_voiceprints(db, audio.parent, external_key, report)
            report["findings"].extend(postgres_cleanup_findings(db, "storage"))
            report["status"] = "needs_review" if report["findings"] else "ok"
    report["database_engine"] = "postgres"
    return report


def privacy_start(value):
    try:
        instant = datetime.fromisoformat(value)
        if instant.tzinfo is None or instant.year < 1970:
            raise ValueError
        timestamp = int(instant.timestamp() * 1_000)
        if timestamp < 0:
            raise ValueError
        return timestamp
    except (ValueError, OverflowError) as error:
        raise argparse.ArgumentTypeError("请填写含时区的 ISO 8601 时间，如 2026-12-12T08:00:00Z。") from error


def restore_report(current_audio, candidate_audio, reintroduced, lost, *, required_markers=(), findings=()):
    findings = list(findings)
    current_markers, invalid_current = audio_deletion_markers(current_audio)
    candidate_markers, invalid_candidate = audio_deletion_markers(candidate_audio)
    for scope, markers, invalid in (
        ("current", current_markers, invalid_current), ("candidate", candidate_markers, invalid_candidate),
    ):
        if markers is None:
            findings.append({"code": f"restore_{scope}_audio_root_missing_or_invalid"})
        elif invalid:
            findings.append({"code": f"restore_{scope}_invalid_audio_deletion_markers", "count": invalid})
    if current_markers is not None and candidate_markers is not None:
        expected_markers = current_markers.union(required_markers)
        lost["audio_deletion_markers"] = len(expected_markers - candidate_markers)
        reintroduced["deleted_audio"] = sum(
            deleted_audio_present(candidate_audio, owner, key) for owner, key in expected_markers | candidate_markers
        )

    findings.extend({"code": f"restore_would_reintroduce_{key}", "count": count} for key, count in reintroduced.items() if count)
    findings.extend({"code": f"restore_would_lose_{key}", "count": count} for key, count in lost.items() if count)
    return {"status": "needs_review" if findings else "ok", "restore_risks": {**reintroduced, **lost}, "findings": findings}


def check_postgres_restore(candidate_dsn, candidate_audio):
    from postgres_restore import (
        database_identity, private_reintroductions, recording_cleanup_receipts, restore_counts, tenant_ids,
    )

    current_audio, current_dsn, read_postgres_snapshot = postgres_sources()

    def rejected(code):
        return {"status": "needs_review", "database_engine": "postgres", "findings": [{"code": code}]}

    if current_audio.resolve() == candidate_audio.resolve():
        return rejected("restore_candidate_is_current_audio_root")
    with read_postgres_snapshot(current_dsn) as current, read_postgres_snapshot(candidate_dsn) as candidate:
        if database_identity(current) == database_identity(candidate):
            return rejected("restore_candidate_is_current_database")
        tenants = tenant_ids(candidate)
        if not tenants or tenants != tenant_ids(current):
            return rejected("restore_candidate_tenant_mismatch")
        database_risks = {
            **RESTORE_RISKS,
            "deleted_contact_references": restored_contact_references_sql(),
            "deleted_recording_references": restored_recording_references_sql(),
        }
        counts = restore_counts(current, candidate, {**database_risks, **RESTORE_PROTECTION_LOSS})
        reintroduced = {risk: counts[risk] for risk in database_risks}
        reintroduced.update(private_reintroductions(current, candidate, PRIVATE_SNAPSHOT_FIELDS, REDACTED))
        lost = {risk: counts[risk] for risk in RESTORE_PROTECTION_LOSS}
        current_targets, _, invalid_current = cleanup_audio_targets(recording_cleanup_receipts(current))
        candidate_targets, completed, invalid_candidate = cleanup_audio_targets(recording_cleanup_receipts(candidate))
        lost["recording_audio_cleanup_targets"] = sum(
            target != current_targets[recording] for recording, target in candidate_targets.items()
            if recording in current_targets
        )
        required_markers = {
            (audio_owner_directory(tenant, owner), key)
            for (tenant, recording), (_, owner, key) in current_targets.items() if (tenant, recording) in completed
        }
        invalid_targets = [
            {"code": f"restore_{scope}_invalid_audio_cleanup_targets", "count": count}
            for scope, count in (("current", invalid_current), ("candidate", invalid_candidate)) if count
        ]
        stranded = postgres_cleanup_findings(candidate, "restore_candidate")
    report = restore_report(current_audio, candidate_audio, reintroduced, lost, required_markers=required_markers,
                            findings=invalid_targets + stranded)
    report["database_engine"] = "postgres"
    return report


def cleanup_audio_targets(receipts):
    pending, completed = {}, set()
    invalid = 0
    for row in receipts:
        identity = (row["tenant_id"], row["source_recording_id"])
        if row["status"] == "complete":
            completed.add(identity)
            continue
        asset, owner, key = row["audio_asset_id"], row["audio_owner"], row["storage_key"]
        if not all((*identity, asset, owner)) or owner != row["owner_user_id"] or not SHA256.fullmatch(key or ""):
            invalid += 1
            continue
        pending[identity] = (asset, owner, key)
    return pending, completed, invalid


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--postgres-restore-from", type=Path, help="候选 PostgreSQL 数据库的 DSN 文件")
    mode.add_argument("--privacy-inventory", action="store_true", help="按记录类型统计留存的私密审计快照和操作回执")
    parser.add_argument("--candidate-audio-dir", type=Path, help="与 PostgreSQL 候选快照对应的音频目录")
    parser.add_argument("--since", type=privacy_start, help="只统计该时间起写入的快照和回执，须含时区")
    args = parser.parse_args()
    if args.since is not None and not args.privacy_inventory:
        parser.error("--since 只用于 --privacy-inventory。")
    if bool(args.candidate_audio_dir) != bool(args.postgres_restore_from):
        parser.error("--postgres-restore-from 和 --candidate-audio-dir 需要同时提供。")
    try:
        if args.privacy_inventory:
            report = check_postgres(since_ms=args.since or 0)
        elif args.postgres_restore_from is not None:
            report = check_postgres_restore(args.postgres_restore_from, args.candidate_audio_dir)
        else:
            report = check_postgres(external_key=external_voiceprint_key())
    except ImportError:
        parser.exit(2, "核对加密声纹需要 scripts/requirements-local-storage.txt 中的依赖。\n")
    except (OSError, ValueError) as error:
        parser.exit(2, f"无法执行本地存储检查（{type(error).__name__}）。\n")
    print(json.dumps(report, ensure_ascii=False, indent=2))
    return 1 if report["findings"] else 0


if __name__ == "__main__":
    raise SystemExit(main())
