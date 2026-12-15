import base64
import hashlib
import importlib.util
import json
import os
import tempfile
import unittest
from contextlib import contextmanager
from pathlib import Path
from unittest.mock import patch

TOOL = Path(__file__).with_name("check-local-storage.py")


class TempSnapshot:
    def __init__(self, db):
        self.db = db

    def execute(self, query, parameters=None):
        return self.db.execute(query, parameters)


@contextmanager
def temp_snapshot(db):
    with db.transaction():
        db.execute("SET TRANSACTION ISOLATION LEVEL REPEATABLE READ READ ONLY")
        db.execute("SET LOCAL search_path TO pg_temp")
        yield TempSnapshot(db)


class PostgresFixture(unittest.TestCase):
    def setUp(self):
        project = TOOL.resolve().parents[1]
        self.credentials = project / os.environ.get("DATABASE_DSN_FILE", "data/postgres/.runtime-dsn")
        if not self.credentials.is_file():
            self.skipTest("local PostgreSQL DSN is unavailable")
        try:
            import psycopg
            from psycopg.rows import dict_row
        except ImportError:
            self.skipTest("PostgreSQL driver is unavailable")
        spec = importlib.util.spec_from_file_location("local_storage", TOOL)
        self.inspector = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(self.inspector)
        self.connect = lambda: psycopg.connect(
            self.credentials.read_text().strip(), row_factory=dict_row, connect_timeout=5,
        )

    def open_database(self):
        database = self.connect()
        self.addCleanup(database.close)
        database.execute("SET search_path TO pg_temp")
        database.commit()
        return database


class PostgresStorageTest(PostgresFixture):
    def setUp(self):
        super().setUp()
        self.database = self.open_database()

    def test_counts_private_fields_and_paths_without_exposing_values(self):
        from psycopg.types.json import Jsonb

        inspector = self.inspector
        marker = "synthetic-private-audit-value"
        redacted = inspector.REDACTED
        with self.database.transaction():
            db = self.database
            db.execute("SET search_path TO pg_temp")
            db.execute("""
                CREATE TEMP TABLE _audit_events (
                    object_key text, family text, created_at bigint, before_json jsonb, after_json jsonb, metadata_json jsonb
                );
                CREATE TEMP TABLE _operations (
                    resource_type text, owner text, kind text, created_at bigint, result_json text
                )
            """)
            with db.cursor() as cursor:
                cursor.executemany("INSERT INTO _audit_events VALUES (%s,%s,%s,%s,%s,%s)", [
                    ("transcript_segment", "record", 20, Jsonb({"text": marker}), Jsonb({"model_text": marker}), None),
                    ("voiceprint_embedding", "record", 25, None, Jsonb({"vector_f32le": redacted}), None),
                    ("voiceprint_embedding", "record", 5, None, Jsonb({"vector_f32le": marker}), None),
                    ("other", "runtime.security", 40, None, None, Jsonb({"path": "/" + marker})),
                    ("other", "runtime.security", 45, None, None, Jsonb({"path": redacted})),
                ])
                cursor.executemany("INSERT INTO _operations VALUES (%s,%s,%s,%s,%s)", [
                    ("contact", "action", "action.execution", 25, json.dumps({"record": {"data": {"name": marker}}})),
                    ("contact", "record", "record.mutation", 35, json.dumps({"data": {"notes": marker}})),
                    ("contact", "action", "action.execution", 50, ""),
                    ("contact", "action", "action.execution", 60, json.dumps({"record": {"data": {"name": redacted}}})),
                ])

            report = inspector.postgres_privacy_inventory(db, 20)
            self.assertEqual(report["status"], "needs_review")
            self.assertEqual(report["checked_audit_events"], 4)
            self.assertEqual(report["checked_operation_receipts"], 4)
            self.assertEqual(report["findings"], [
                {"source": "audit_snapshot", "object_key": "transcript_segment", "count": 1,
                 "first_seen_ms": 20, "last_seen_ms": 20},
                {"source": "operation_snapshot", "object_key": "contact", "count": 2,
                 "first_seen_ms": 25, "last_seen_ms": 35},
                {"source": "security_audit_path", "object_key": "runtime.security", "count": 1,
                 "first_seen_ms": 40, "last_seen_ms": 40},
            ])
            self.assertNotIn(marker, json.dumps(report))
            self.assertEqual(inspector.postgres_privacy_inventory(db, 50)["status"], "ok")

    def test_reports_when_postgres_can_log_parameters_on_errors(self):
        db = self.database
        parameter = "log_parameter_max_length_on_error"
        finding = {"source": "postgres_log_policy", "setting": parameter}
        with db.transaction():
            db.execute("SET LOCAL log_parameter_max_length_on_error = 0")
            self.assertNotIn(finding, self.inspector.postgres_log_privacy_findings(db))
            db.execute("SET LOCAL log_parameter_max_length_on_error = 256")
            self.assertIn(finding, self.inspector.postgres_log_privacy_findings(db))

    def test_restore_preserves_the_audio_target_of_pending_and_newly_completed_cleanup(self):
        from psycopg import sql
        from postgres_restore import LIVE_COLUMNS

        inspector = self.inspector
        current = self.database
        candidate = self.database.__class__.connect(self.credentials.read_text().strip(), row_factory=current.row_factory)
        self.addCleanup(candidate.close)
        tables = set(LIVE_COLUMNS) | set(inspector.CONTACT_REFERENCE_STAGES) | set(inspector.RECORDING_REFERENCE_STAGES) | {
            "_tenants", "_audit_events", "_operations", "audio_asset", "recording", "speaker_voice_match", "voiceprint_embedding", "record_timer",
        }
        key = "a" * 64
        record = ("tenant-fixture", "recording-fixture", "asset-fixture", "owner-fixture", key)
        for db in (current, candidate):
            for table in sorted(tables):
                db.execute(sql.SQL("CREATE TEMP TABLE {} AS SELECT * FROM recorder_enterprise.{} WHERE FALSE").format(
                    sql.Identifier(table), sql.Identifier(table)))
            db.execute("INSERT INTO pg_temp._tenants (tenant_id) VALUES ('tenant-fixture')")
            self.insert_pending_recording_cleanup(db, record)
            db.execute("""INSERT INTO pg_temp.contact_deletion
                (tenant_id, source_contact_id, contact_deletion_id, sequence, step, status, deleted)
                VALUES ('tenant-fixture', 'contact-fixture', 'contact-receipt-fixture', 9, 8, 'deleting', FALSE)""")
            with db.cursor() as cursor:
                cursor.executemany("""INSERT INTO pg_temp.record_timer
                    (tenant_id, timer_key, object_key, record_id, target_type, target_key,
                     payload_json, status, due_at, lease_expires_at, deleted)
                    VALUES ('tenant-fixture', %s, %s, %s, 'action', %s, %s, %s, 1, 2, FALSE)""", [
                    ('recording-receipt-fixture.16', 'recording_deletion', 'recording-receipt-fixture',
                     'recording_deletion.advance', '{"sequence":16}', 'scheduled'),
                    ('contact-receipt-fixture.9', 'contact_deletion', 'contact-receipt-fixture',
                     'contact_deletion.advance', '{"sequence":9}', 'leased'),
                ])
            db.commit()

        owner = hashlib.sha256(b"recorder-owner-v1\0tenant-fixture\0owner-fixture").hexdigest()
        with (
            tempfile.TemporaryDirectory() as directory,
            patch.object(inspector, "postgres_sources", return_value=(Path(directory) / "current", current, temp_snapshot)),
            patch("postgres_restore.database_identity", side_effect=lambda db: db.db.info.backend_pid),
        ):
            current_audio = Path(directory) / "current"
            candidate_audio = Path(directory) / "candidate"
            current_audio.mkdir()
            leftover = candidate_audio / owner / ".captures" / key
            leftover.mkdir(parents=True)
            (leftover / "synthetic.raw").write_bytes(b"only a synthetic chunk")

            def findings():
                report = inspector.check_postgres_restore(candidate, candidate_audio)
                return {item["code"]: item["count"] for item in report["findings"]}

            self.assertEqual(findings(), {})
            candidate.execute("""
                INSERT INTO pg_temp.contact
                    (tenant_id, contact_id, status, deleted, voice_consent_epoch, voice_purge_epoch, voice_purge_status)
                VALUES ('tenant-fixture', 'purge-fixture', 'archived', FALSE, 4, 3, 'queued');
                INSERT INTO pg_temp.record_timer
                    (tenant_id, timer_key, object_key, record_id, target_type, target_key,
                     payload_json, status, due_at, lease_expires_at, deleted)
                VALUES ('tenant-fixture', 'purge-fixture.voice-purge.3.execution', 'contact', 'purge-fixture', 'action',
                        'contact.process_voiceprint_purge', '{"cutoff_epoch":3}', 'failed', 1, 2, FALSE)
            """)
            candidate.commit()
            missing_purge = {"restore_candidate_voiceprint_purge_without_job": 1}
            self.assertEqual(findings(), missing_purge)
            with (
                patch.object(inspector, "postgres_sources", return_value=(candidate_audio, candidate, temp_snapshot)),
                patch.object(inspector, "verify_audio", return_value={"findings": []}),
                patch.object(inspector, "verify_voiceprints"),
            ):
                report = inspector.check_postgres()
                self.assertEqual(report["status"], "needs_review")
                self.assertEqual(report["findings"], [{"code": "storage_voiceprint_purge_without_job", "count": 1}])

            for payload in ('{"cutoff_epoch":2}', '{"cutoff_epoch":3,"cursor":"invalid cursor"}', '{not-json'):
                candidate.execute("UPDATE pg_temp.record_timer SET status = 'scheduled', payload_json = %s WHERE object_key = 'contact'", (payload,))
                candidate.commit()
                self.assertEqual(findings(), missing_purge)

            for payload in ('{"cutoff_epoch":3}', '{"cutoff_epoch":3,"cursor":"YWJj-_012"}'):
                candidate.execute("UPDATE pg_temp.record_timer SET payload_json = %s WHERE object_key = 'contact'", (payload,))
                candidate.commit()
                self.assertEqual(findings(), {})
            candidate.execute("UPDATE pg_temp.record_timer SET tenant_id = 'another-tenant' WHERE object_key = 'contact'")
            candidate.commit()
            self.assertEqual(findings(), missing_purge)
            candidate.execute("""UPDATE pg_temp.record_timer SET tenant_id = 'tenant-fixture', status = 'leased'
                                 WHERE object_key = 'contact'""")
            candidate.commit()
            self.assertEqual(findings(), {})
            candidate.execute("DELETE FROM pg_temp.record_timer WHERE object_key = 'contact'")
            candidate.execute("DELETE FROM pg_temp.contact WHERE contact_id = 'purge-fixture'")
            candidate.commit()

            candidate.execute("""
                UPDATE pg_temp.record_timer
                SET record_timer_id = 'blocked-timer', last_error = 'recorder.audio_storage_unavailable'
                WHERE object_key = 'recording_deletion';
                INSERT INTO pg_temp._operations
                    (tenant_id, owner, kind, resource_type, resource_id, action_key, reference,
                     status, lease_expires_at)
                VALUES ('tenant-fixture', 'action', 'action.execution', 'recording_deletion',
                        'recording-receipt-fixture', 'recording_deletion.advance', 'blocked-timer',
                        'failed_retryable', NULL)
            """)
            candidate.commit()
            blocked_recording = {"restore_candidate_recording_deletion_without_job": 1}
            self.assertEqual(findings(), blocked_recording)
            candidate.execute("UPDATE pg_temp._operations SET status = 'failed_terminal'")
            candidate.commit()
            self.assertEqual(findings(), blocked_recording)
            candidate.execute("UPDATE pg_temp.record_timer SET last_error = 'backend.idempotency.in_progress' WHERE record_timer_id = 'blocked-timer'")
            candidate.commit()
            self.assertEqual(findings(), blocked_recording)
            candidate.execute("UPDATE pg_temp._operations SET status = 'processing', lease_expires_at = 1")
            candidate.commit()
            self.assertEqual(findings(), blocked_recording)
            candidate.execute("UPDATE pg_temp._operations SET lease_expires_at = extract(epoch FROM now()) * 1000 + 60000")
            candidate.commit()
            self.assertEqual(findings(), {})
            candidate.execute("UPDATE pg_temp._operations SET status = 'failed_retryable', lease_expires_at = NULL")
            candidate.commit()
            candidate.execute("""
                UPDATE pg_temp.record_timer SET status = 'leased', lease_expires_at = extract(epoch FROM now()) * 1000 + 60000
                WHERE record_timer_id = 'blocked-timer'
            """)
            candidate.commit()
            self.assertEqual(findings(), {})
            candidate.execute("UPDATE pg_temp.record_timer SET lease_expires_at = 1 WHERE record_timer_id = 'blocked-timer'")
            candidate.commit()
            self.assertEqual(findings(), blocked_recording)
            candidate.execute("UPDATE pg_temp.record_timer SET status = 'scheduled' WHERE record_timer_id = 'blocked-timer'")
            candidate.commit()
            for column, replacement, original in (
                ("reference", "another-timer", "blocked-timer"),
                ("tenant_id", "another-tenant", "tenant-fixture"),
                ("resource_id", "another-receipt", "recording-receipt-fixture"),
                ("action_key", "contact_deletion.advance", "recording_deletion.advance"),
                ("status", "succeeded", "failed_retryable"),
            ):
                with self.subTest(unrelated_action_receipt=column):
                    update = sql.SQL("UPDATE pg_temp._operations SET {} = %s").format(sql.Identifier(column))
                    candidate.execute(update, (replacement,))
                    candidate.commit()
                    self.assertEqual(findings(), {})
                    candidate.execute(update, (original,))
                    candidate.commit()
            candidate.execute("DELETE FROM pg_temp._operations")
            candidate.execute("UPDATE pg_temp.record_timer SET last_error = NULL WHERE object_key = 'recording_deletion'")
            candidate.commit()
            self.assertEqual(findings(), {})

            candidate.execute("""
                INSERT INTO pg_temp.contact (tenant_id, contact_id, status, deleted) VALUES
                    ('tenant-fixture', 'orphan-contact', 'deleting', FALSE),
                    ('tenant-fixture', 'archived-contact', 'archived', FALSE),
                    ('tenant-fixture', 'deleted-contact', 'deleting', TRUE);
                INSERT INTO pg_temp.recording (tenant_id, recording_id, status, deleted) VALUES
                    ('tenant-fixture', 'orphan-recording', 'deleting', FALSE),
                    ('tenant-fixture', 'ready-recording', 'succeeded', FALSE),
                    ('tenant-fixture', 'deleted-recording', 'deleting', TRUE);
                INSERT INTO pg_temp.contact_deletion
                    (tenant_id, source_contact_id, contact_deletion_id, sequence, step, status, deleted) VALUES
                    ('another-tenant', 'orphan-contact', 'wrong-tenant-receipt', 1, 0, 'complete', FALSE),
                    ('tenant-fixture', 'orphan-contact', 'discarded-receipt', 1, 0, 'deleting', TRUE)
            """)
            candidate.commit()
            self.assertEqual(findings(), {
                "restore_candidate_deleting_contact_without_receipt": 1,
                "restore_candidate_deleting_recording_without_receipt": 1,
            })
            current.execute("UPDATE pg_temp.recording_deletion SET step = 13")
            current.commit()
            candidate.execute("""
                DELETE FROM pg_temp.contact WHERE contact_id <> 'orphan-contact';
                DELETE FROM pg_temp.recording WHERE recording_id <> 'orphan-recording';
                UPDATE pg_temp.contact SET contact_id = 'contact-fixture';
                UPDATE pg_temp.recording SET recording_id = 'recording-fixture';
                UPDATE pg_temp.recording_deletion SET step = 13;
                DELETE FROM pg_temp.contact_deletion WHERE source_contact_id = 'orphan-contact'
            """)
            candidate.commit()
            self.assertEqual(findings(), {})
            current.execute("UPDATE pg_temp.recording_deletion SET step = 15")
            current.commit()
            candidate.execute("""
                DELETE FROM pg_temp.contact;
                DELETE FROM pg_temp.recording;
                UPDATE pg_temp.recording_deletion SET step = 15
            """)
            candidate.commit()

            for object_key, field, value in (
                ('recording_deletion', 'deleted', True),
                ('recording_deletion', 'timer_key', 'recording-receipt-fixture.15'),
                ('recording_deletion', 'payload_json', '{"sequence":15}'),
                ('recording_deletion', 'payload_json', '{invalid json'),
                ('recording_deletion', 'target_key', 'contact_deletion.advance'),
                ('recording_deletion', 'record_id', 'another-receipt'),
                ('contact_deletion', 'tenant_id', 'another-tenant'),
                ('contact_deletion', 'status', 'failed'),
                ('contact_deletion', 'status', 'fired'),
                ('contact_deletion', 'lease_expires_at', None),
            ):
                with self.subTest(object_key=object_key, field=field, value=value):
                    column = sql.Identifier(field)
                    original = candidate.execute(sql.SQL("SELECT {} FROM pg_temp.record_timer WHERE object_key = %s").format(
                        column), (object_key,)).fetchone()[field]
                    update = sql.SQL("UPDATE pg_temp.record_timer SET {} = %s WHERE object_key = %s").format(column)
                    candidate.execute(update, (value, object_key))
                    candidate.commit()
                    self.assertEqual(findings(), {f"restore_candidate_{object_key}_without_job": 1})
                    candidate.execute(update, (original, object_key))
                    candidate.commit()

            for field, value, expected in (
                ("storage_key", "b" * 64, "restore_would_lose_recording_audio_cleanup_targets"),
                ("audio_asset_id", "another-asset", "restore_would_lose_recording_audio_cleanup_targets"),
                ("audio_owner", "another-owner", "restore_candidate_invalid_audio_cleanup_targets"),
                ("storage_key", None, "restore_candidate_invalid_audio_cleanup_targets"),
            ):
                with self.subTest(field=field, value=value):
                    candidate.execute(sql.SQL("UPDATE pg_temp.recording_deletion SET {} = %s").format(sql.Identifier(field)), (value,))
                    candidate.commit()
                    self.assertEqual(findings(), {expected: 1})
                    candidate.execute("DELETE FROM pg_temp.recording_deletion")
                    self.insert_pending_recording_cleanup(candidate, record)
                    candidate.commit()

            candidate.execute("DELETE FROM pg_temp.record_timer")
            candidate.commit()
            self.assertEqual(findings(), {
                "restore_candidate_contact_deletion_without_job": 1,
                "restore_candidate_recording_deletion_without_job": 1,
            })
            candidate.execute("""UPDATE pg_temp.recording_deletion SET status = 'complete',
                               audio_owner = NULL, audio_asset_id = NULL, storage_key = NULL""")
            candidate.execute("UPDATE pg_temp.contact_deletion SET status = 'complete'")
            candidate.commit()
            (candidate_audio / ("c" * 64) / ".deleted" / key).mkdir(parents=True)
            self.assertEqual(findings(), {
                "restore_would_lose_audio_deletion_markers": 1,
                "restore_would_reintroduce_deleted_audio": 1,
            })
            marker = candidate_audio / owner / ".deleted" / key
            marker.mkdir(parents=True)
            self.assertEqual(findings(), {"restore_would_reintroduce_deleted_audio": 1})
            (leftover / "synthetic.raw").unlink()
            leftover.rmdir()
            self.assertEqual(findings(), {})
            marker.rmdir()
            self.assertEqual(findings(), {"restore_would_lose_audio_deletion_markers": 1})

    def insert_pending_recording_cleanup(self, db, record):
        tenant_id, recording_id, asset_id, owner, key = record
        db.execute("""INSERT INTO pg_temp.recording_deletion (
            tenant_id, source_recording_id, audio_asset_id, owner_user_id, audio_owner, storage_key,
            recording_deletion_id, sequence, step, status, deleted
        ) VALUES (%s, %s, %s, %s, %s, %s, 'recording-receipt-fixture', 16, 15, 'deleting', FALSE)""",
            (tenant_id, recording_id, asset_id, owner, owner, key))


class VoiceprintStorageTest(PostgresFixture):
    def setUp(self):
        super().setUp()
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.data = Path(directory.name)
        (self.data / "audio").mkdir()
        self.key = bytes(range(32))
        self.key_path = self.data / ".voiceprint-key"
        self.key_path.write_bytes(self.key)
        self.key_path.chmod(0o600)
        self.database = self.open_database()
        self.database.execute("""
            CREATE TEMP TABLE voiceprint_embedding (
                tenant_id text, enrollment text, vector_encoding text, vector_f32le text, deleted boolean
            )
        """)
        self.database.commit()

    def seal(self, tenant, enrollment):
        from cryptography.hazmat.primitives.ciphers.aead import AESGCM

        nonce = os.urandom(12)
        scope = f"recorder-voiceprint-v1\0{tenant}\0{enrollment}".encode()
        return base64.b64encode(nonce + AESGCM(self.key).encrypt(nonce, bytes(192 * 4), scope)).decode()

    def insert(self, records):
        with self.database.transaction(), self.database.cursor() as cursor:
            cursor.executemany("INSERT INTO pg_temp.voiceprint_embedding VALUES (%s, %s, %s, %s, %s)", records)

    def check_storage(self, **key_env):
        key = key_env.get("RECORDER_VOICEPRINT_KEY")
        path = key_env.get("RECORDER_VOICEPRINT_KEY_FILE")
        if path:
            key = Path(path).read_text(encoding="utf-8")
        with temp_snapshot(self.database) as db:
            report = {"findings": []}
            self.inspector.verify_voiceprints(db, self.data, key, report)
        return int(bool(report["findings"])), report

    def test_verifies_all_vectors_with_the_key_runtime_will_use(self):
        self.insert([("tenant", "first", "aesgcm_l2_f32le_v1", self.seal("tenant", "first"), False),
                     ("tenant", "second", "aesgcm_l2_f32le_v1", self.seal("tenant", "second"), False)])
        code, report = self.check_storage()
        self.assertEqual(code, 0)
        self.assertEqual(report["checked_voiceprint_vectors"], 2)

        other_key = base64.b64encode(bytes(32)).decode()
        code, report = self.check_storage(RECORDER_VOICEPRINT_KEY=other_key)
        self.assertEqual(code, 1)
        self.assertEqual(report["findings"], [{"code": "voiceprint_vector_authentication_failed", "count": 2}])

        external = self.data / "voice-key.txt"
        external.write_text(base64.b64encode(self.key).decode() + "\n")
        self.key_path.chmod(0o400)
        code, report = self.check_storage()
        self.assertEqual(code, 1)
        self.assertEqual(report["findings"], [{"code": "missing_or_invalid_voiceprint_key", "count": 2}])
        code, report = self.check_storage(RECORDER_VOICEPRINT_KEY_FILE=str(external))
        self.assertEqual(code, 0)
        self.assertEqual(report["checked_voiceprint_vectors"], 2)

    def test_rejects_modified_or_moved_vectors_without_printing_private_values(self):
        correct = self.seal("tenant", "first")
        altered = bytearray(base64.b64decode(correct))
        altered[-1] ^= 1
        self.insert([
            ("tenant", "first", "aesgcm_l2_f32le_v1", correct, False),
            ("other-tenant", "first", "aesgcm_l2_f32le_v1", correct, False),
            ("tenant", "other-enrollment", "aesgcm_l2_f32le_v1", correct, False),
            ("tenant", "first", "aesgcm_l2_f32le_v1", base64.b64encode(altered).decode(), False),
            ("tenant", "first", "aesgcm_l2_f32le_v1", "invalid-ciphertext", False),
            ("tenant", "first", "unsupported-encoding", "invalid-ciphertext", False),
            ("tenant", "removed", "aesgcm_l2_f32le_v1", "invalid-ciphertext", True),
        ])
        code, report = self.check_storage()
        self.assertEqual(code, 1)
        self.assertEqual(report["voiceprint_vectors"], 6)
        self.assertEqual(report["checked_voiceprint_vectors"], 5)
        self.assertEqual(report["findings"], [
            {"code": "unsupported_voiceprint_vector_encoding", "count": 1},
            {"code": "voiceprint_vector_authentication_failed", "count": 4},
        ])
        self.assertNotIn(correct, json.dumps(report))


class RestoreConsentTest(PostgresFixture):
    def setUp(self):
        super().setUp()
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        self.snapshots = {}

    def make_database(self, name, tenants=("tenant",), contacts=(), deletions=(), recording_deletions=(),
                      audits=(), operations=()):
        data = self.root / name
        (data / "audio").mkdir(parents=True)
        db = self.open_database()
        self.snapshots[data] = db
        with db.transaction(), db.cursor() as cursor:
            cursor.execute("""
                CREATE TEMP TABLE _tenants (tenant_id TEXT);
                CREATE TEMP TABLE contact (
                    tenant_id TEXT, contact_id TEXT, deleted BOOLEAN, status TEXT,
                    voice_consent_epoch INTEGER, voice_authorized_at BIGINT, voice_purge_epoch BIGINT, voice_purge_status TEXT
                );
                CREATE TEMP TABLE contact_deletion (
                    tenant_id TEXT, source_contact_id TEXT, deleted BOOLEAN, status TEXT, sequence INTEGER, step INTEGER, contact_deletion_id TEXT
                );
                CREATE TEMP TABLE recording (tenant_id TEXT, recording_id TEXT, deleted BOOLEAN, status TEXT);
                CREATE TEMP TABLE recording_deletion (
                    tenant_id TEXT, source_recording_id TEXT, deleted BOOLEAN, status TEXT, sequence INTEGER, step INTEGER,
                    audio_asset_id TEXT, recording_deletion_id TEXT, owner_user_id TEXT, audio_owner TEXT, storage_key TEXT
                );
                CREATE TEMP TABLE audio_asset (tenant_id TEXT, audio_asset_id TEXT, deleted BOOLEAN);
                CREATE TEMP TABLE voiceprint_embedding (tenant_id TEXT, enrollment TEXT, deleted BOOLEAN);
                CREATE TEMP TABLE voiceprint_enrollment (
                    tenant_id TEXT, voiceprint_enrollment_id TEXT, contact TEXT, consent_epoch INTEGER, deleted BOOLEAN, recording TEXT
                );
                CREATE TEMP TABLE person_memory (tenant_id TEXT, person_memory_id TEXT, contact TEXT, deleted BOOLEAN, status TEXT, content TEXT);
                CREATE TEMP TABLE memory_evidence (tenant_id TEXT, memory TEXT, deleted BOOLEAN, recording TEXT);
                CREATE TEMP TABLE speaker_voice_match (
                    tenant_id TEXT, contact TEXT, deleted BOOLEAN, recording TEXT, enrollment TEXT, source_segment TEXT
                );
                CREATE TEMP TABLE speaker_assignment (tenant_id TEXT, contact TEXT, deleted BOOLEAN, recording TEXT);
                CREATE TEMP TABLE occasion_participant (tenant_id TEXT, contact TEXT, deleted BOOLEAN);
                CREATE TEMP TABLE recording_summary (tenant_id TEXT, source_contact TEXT, deleted BOOLEAN, recording TEXT);
                CREATE TEMP TABLE action_item (tenant_id TEXT, source_contact TEXT, assignee TEXT, deleted BOOLEAN, recording TEXT);
                CREATE TEMP TABLE note_generation_checkpoint (tenant_id TEXT, contact_refs TEXT, deleted BOOLEAN, recording TEXT);
                CREATE TEMP TABLE analysis_job (tenant_id TEXT, recording TEXT, deleted BOOLEAN);
                CREATE TEMP TABLE transcript_segment (tenant_id TEXT, transcript_segment_id TEXT, recording TEXT, deleted BOOLEAN);
                CREATE TEMP TABLE transcript_segment_origin (tenant_id TEXT, recording TEXT, deleted BOOLEAN);
                CREATE TEMP TABLE transcript (tenant_id TEXT, recording TEXT, deleted BOOLEAN);
                CREATE TEMP TABLE recording_occasion_range (tenant_id TEXT, recording TEXT, deleted BOOLEAN);
                CREATE TEMP TABLE _audit_events (
                    audit_event_id TEXT UNIQUE, tenant_id TEXT, object_key TEXT, record_id TEXT,
                    family TEXT, event TEXT, before_json JSONB, after_json JSONB, metadata_json JSONB DEFAULT '{}',
                    created_at BIGINT DEFAULT 0
                );
                CREATE TEMP TABLE _operations (
                    operation_id TEXT UNIQUE, tenant_id TEXT, action_key TEXT, resource_type TEXT, resource_id TEXT,
                    owner TEXT, kind TEXT, result_json TEXT, created_at BIGINT DEFAULT 0,
                    reference TEXT, status TEXT, lease_expires_at BIGINT
                );
                CREATE TEMP TABLE record_timer (
                    tenant_id TEXT, object_key TEXT, record_id TEXT, target_key TEXT, timer_key TEXT,
                    payload_json TEXT, deleted BOOLEAN, target_type TEXT, due_at BIGINT, status TEXT,
                    lease_expires_at BIGINT, last_error TEXT, record_timer_id TEXT
                );
            """)
            cursor.executemany("INSERT INTO _tenants VALUES (%s)", [(tenant,) for tenant in tenants])
            cursor.executemany("INSERT INTO contact VALUES (%s,%s,%s,%s,%s,%s)",
                               [(tenant, contact, bool(deleted), status, epoch, authorized)
                                for tenant, contact, deleted, status, epoch, authorized in contacts])
            cursor.executemany("INSERT INTO contact_deletion VALUES (%s,%s,%s,%s,%s,%s,%s)",
                               [(tenant, contact, bool(deleted), status, sequence, step, contact)
                                for tenant, contact, deleted, status, sequence, step in deletions])
            cursor.executemany("""
                INSERT INTO recording_deletion
                    (tenant_id, source_recording_id, deleted, status, sequence, step,
                     recording_deletion_id, audio_asset_id, owner_user_id, audio_owner, storage_key)
                VALUES (%s,%s,%s,%s,%s,%s,%s,'asset-fixture','owner-fixture','owner-fixture',%s)
            """, [(tenant, recording, bool(deleted), status, sequence, step, recording, "a" * 64)
                  for tenant, recording, deleted, status, sequence, step in recording_deletions])
            db.execute("""
                INSERT INTO record_timer
                    (tenant_id, object_key, record_id, target_key, timer_key, payload_json,
                     deleted, target_type, due_at, status)
                SELECT tenant_id, object_key, receipt, object_key || '.advance', receipt || '.' || sequence,
                       '{"sequence":' || sequence || '}', FALSE, 'action', 1, 'scheduled'
                FROM (
                    SELECT tenant_id, 'recording_deletion' AS object_key, recording_deletion_id AS receipt, sequence
                    FROM recording_deletion WHERE NOT deleted AND status = 'deleting'
                    UNION ALL
                    SELECT tenant_id, 'contact_deletion', contact_deletion_id, sequence
                    FROM contact_deletion WHERE NOT deleted AND status = 'deleting'
                ) AS jobs
            """)
            cursor.executemany("""
                INSERT INTO _audit_events
                    (audit_event_id, tenant_id, object_key, record_id, family, event, before_json, after_json)
                VALUES (%s,%s,%s,%s,%s,%s,%s,%s)
            """, audits)
            cursor.executemany("""
                INSERT INTO _operations (operation_id, tenant_id, action_key, resource_type, resource_id, owner, kind, result_json)
                VALUES (%s,%s,%s,%s,%s,%s,%s,%s)
            """, operations)
        return data

    def check_restore(self, current, candidate):
        current_db = self.snapshots[current]
        candidate_db = self.snapshots[candidate]
        with (
            patch.object(self.inspector, "postgres_sources", return_value=(current / "audio", current_db, temp_snapshot)),
            patch("postgres_restore.database_identity", side_effect=lambda db: db.db.info.backend_pid),
        ):
            report = self.inspector.check_postgres_restore(candidate_db, candidate / "audio")
        return int(bool(report["findings"])), report

    def test_rejects_stale_authorization_without_any_saved_vectors(self):
        current = self.make_database("current", contacts=[
            ("tenant", "revoked", 0, "active", 2, None),
            ("tenant", "renewed", 0, "active", 3, 200),
            ("tenant", "valid", 0, "active", 1, 100),
        ], deletions=[("tenant", "deleted", 0, "complete", 13, 13)])
        candidate = self.make_database("candidate", contacts=[
            ("tenant", contact, 0, "active", 1, 100) for contact in ("revoked", "renewed", "valid", "deleted")
        ])
        code, report = self.check_restore(current, candidate)
        self.assertEqual(code, 1)
        self.assertEqual(report["restore_risks"]["stale_voice_authorizations"], 3)
        self.assertEqual(report["restore_risks"]["revoked_voiceprints"], 0)

    def test_accepts_current_grants_and_withdrawals(self):
        contacts = [
            ("tenant", "revoked", 0, "active", 2, None),
            ("tenant", "renewed", 0, "active", 3, 200),
        ]
        current = self.make_database("current", contacts=contacts)
        candidate = self.make_database("candidate", contacts=contacts)
        code, report = self.check_restore(current, candidate)
        self.assertEqual(code, 0)
        self.assertEqual(report["restore_risks"]["stale_voice_authorizations"], 0)

    def test_zero_authorization_time_is_withdrawn_in_current_and_restored_data(self):
        current = self.make_database("current", contacts=[
            ("tenant", "revoked", 0, "active", 3, 0),
            ("tenant", "renewed", 0, "active", 5, 200),
        ])
        candidate = self.make_database("candidate", contacts=[
            ("tenant", "revoked", 0, "active", 3, 100),
            ("tenant", "renewed", 0, "active", 4, 0),
        ])
        db = self.snapshots[candidate]
        with db.transaction():
            db.execute("INSERT INTO voiceprint_enrollment (tenant_id, voiceprint_enrollment_id, contact, consent_epoch, deleted) VALUES ('tenant', 'sample', 'revoked', 3, FALSE)")
            db.execute("INSERT INTO voiceprint_embedding VALUES ('tenant', 'sample', FALSE)")

        code, report = self.check_restore(current, candidate)
        self.assertEqual(code, 1)
        self.assertEqual({entry["code"]: entry["count"] for entry in report["findings"]}, {
            "restore_would_reintroduce_stale_voice_authorizations": 1,
            "restore_would_reintroduce_revoked_voiceprints": 1,
            "restore_would_lose_voice_consent_versions": 1,
        })

    def test_refuses_to_replace_current_database_with_a_partial_tenant_set(self):
        current = self.make_database("current", tenants=("tenant", "new_tenant"))
        candidate = self.make_database("candidate")
        code, report = self.check_restore(current, candidate)
        self.assertEqual(code, 1)
        self.assertEqual(report["findings"], [{"code": "restore_candidate_tenant_mismatch"}])

    def test_restored_vectors_require_a_live_grant_in_the_candidate_database(self):
        tenants = ("tenant", "other")
        current = self.make_database("current", tenants, contacts=[
            ("tenant", "withdrawn", 0, "active", 1, 100),
            ("tenant", "renewed", 0, "active", 1, 100),
            ("tenant", "both-withdrawn", 0, "active", 2, 0),
        ])
        candidate = self.make_database("candidate", tenants, contacts=[
            ("tenant", "withdrawn", 0, "active", 2, 0),
            ("tenant", "renewed", 0, "active", 3, 300),
            ("tenant", "both-withdrawn", 0, "active", 2, 0),
            ("tenant", "paused", 0, "archived", 1, 100),
            ("tenant", "removed", 1, "active", 1, 100),
            ("tenant", "deleted-in-candidate", 0, "active", 1, 100),
            ("other", "other-tenant", 0, "active", 1, 100),
        ], deletions=[("tenant", "deleted-in-candidate", 0, "complete", 12, 12)])
        samples = [
            ("withdrawn", "withdrawn", 1), ("old-grant", "renewed", 1), ("new-grant", "renewed", 3),
            ("future-grant", "renewed", 4), ("both-withdrawn", "both-withdrawn", 1), ("paused", "paused", 1),
            ("removed", "removed", 1), ("deleted-in-candidate", "deleted-in-candidate", 1),
            ("other-tenant", "other-tenant", 1),
        ]
        db = self.snapshots[candidate]
        with db.transaction(), db.cursor() as cursor:
            cursor.executemany("""INSERT INTO voiceprint_enrollment
                (tenant_id, voiceprint_enrollment_id, contact, consent_epoch, deleted) VALUES ('tenant', %s, %s, %s, FALSE)""", samples)
            cursor.executemany("INSERT INTO voiceprint_embedding VALUES ('tenant', %s, FALSE)", [(sample,) for sample, _, _ in samples])

        code, report = self.check_restore(current, candidate)
        self.assertEqual(code, 1)
        self.assertEqual(report["restore_risks"]["revoked_voiceprints"], 8)
        self.assertEqual(report["restore_risks"]["orphaned_voiceprints"], 0)

        db = self.snapshots[candidate]
        with db.transaction():
            db.execute("DELETE FROM voiceprint_embedding WHERE enrollment <> 'new-grant'")
        _, report = self.check_restore(current, candidate)
        self.assertEqual(report["restore_risks"]["revoked_voiceprints"], 0)

    def test_refuses_to_discard_deletion_and_revocation_protection_when_no_old_data_returns_yet(self):
        contacts = [
            ("tenant", "revoked", 0, "active", 2, None),
            ("tenant", "renewed", 0, "active", 3, 200),
            ("tenant", "first-grant", 0, "active", 1, 100),
        ]
        removed_contact = ("tenant", "deleted-contact", 0, "complete", 13, 13)
        removed_recording = ("tenant", "deleted-recording", 0, "complete", 17, 17)
        current = self.make_database("current", contacts=contacts, deletions=[removed_contact],
                                     recording_deletions=[removed_recording])
        candidate = self.make_database("candidate", contacts=[("tenant", "renewed", 0, "active", 2, None)])
        code, report = self.check_restore(current, candidate)
        self.assertEqual(code, 1)
        self.assertEqual(report["findings"], [
            {"code": "restore_would_lose_contact_deletion_receipts", "count": 1},
            {"code": "restore_would_lose_recording_deletion_receipts", "count": 1},
            {"code": "restore_would_lose_voice_consent_versions", "count": 2},
        ])
        preserved = self.make_database("preserved", contacts=contacts[:2], deletions=[removed_contact],
                                       recording_deletions=[removed_recording])
        code, report = self.check_restore(current, preserved)
        self.assertEqual(code, 0)
        self.assertFalse(report["findings"])

    def test_receipts_must_belong_to_the_same_tenant_and_keep_cleanup_progress(self):
        tenants = ("tenant", "other")
        contacts = [("tenant", "deleting-contact", 0, "deleting", 3, None)]
        deletions = [("tenant", "deleting-contact", 0, "deleting", 8, 4),
                     ("tenant", "deleted-contact", 0, "complete", 13, 13)]
        recordings = [("tenant", "deleting-recording", 0, "deleting", 10, 6),
                      ("tenant", "deleted-recording", 0, "complete", 17, 17)]
        older_recordings = [(*recordings[0][:4], 9, 6), (*recordings[1][:3], "deleting", 17, 17)]
        current = self.make_database("current", tenants, contacts, deletions, recordings)
        for name, candidate_contacts, candidate_recordings, expected in [
            ("other-tenant", [("other", *deletions[0][1:]), deletions[1]], recordings, (1, 0)),
            ("deleted-row", [(*deletions[0][:2], 1, *deletions[0][3:]), deletions[1]], recordings, (1, 0)),
            ("lost-progress", [(*deletions[0][:4], 8, 3), deletions[1]], older_recordings, (1, 2)),
            ("advanced", [(*deletions[0][:3], "complete", 13, 13), deletions[1]], recordings, (0, 0)),
        ]:
            with self.subTest(name=name):
                backup = self.make_database(name, tenants=tenants, deletions=candidate_contacts,
                                            recording_deletions=candidate_recordings)
                code, report = self.check_restore(current, backup)
                self.assertEqual(report["restore_risks"]["contact_deletion_receipts"], expected[0])
                self.assertEqual(report["restore_risks"]["recording_deletion_receipts"], expected[1])
                self.assertEqual(report["restore_risks"]["voice_consent_versions"], 0)
                self.assertEqual(code, 1 if any(expected) else 0)

    def test_restore_rejects_parents_that_conflict_with_candidate_deletion_receipts(self):
        tenants = ("tenant", "other")
        shared_receipt = ("tenant", "already-in-current", 0, "complete", 13, 13)
        current = self.make_database("current", tenants, deletions=[shared_receipt], recording_deletions=[shared_receipt])
        receipts = [shared_receipt,
            ("tenant", "completed-in-candidate", 0, "complete", 13, 13),
            ("tenant", "active-despite-pending", 0, "deleting", 3, 2),
            ("tenant", "still-deleting", 0, "deleting", 3, 2),
            ("tenant", "removed-parent", 0, "complete", 13, 13),
            ("tenant", "removed-receipt", 1, "complete", 13, 13),
        ]
        parents = [
            ("tenant", "already-in-current", 0, "active"),
            ("tenant", "completed-in-candidate", 0, "deleting"),
            ("tenant", "active-despite-pending", 0, "active"),
            ("tenant", "still-deleting", 0, "deleting"),
            ("tenant", "removed-parent", 1, "active"),
            ("tenant", "removed-receipt", 0, "active"),
            ("other", "completed-in-candidate", 0, "active"),
        ]
        candidate = self.make_database("candidate", tenants, contacts=[(*row, 0, None) for row in parents],
                                       deletions=receipts, recording_deletions=receipts)
        db = self.snapshots[candidate]
        with db.transaction(), db.cursor() as cursor:
            cursor.executemany("INSERT INTO recording VALUES (%s,%s,%s,%s)", [
                (row[0], row[1], bool(row[2]), "succeeded" if row[3] == "active" else row[3]) for row in parents
            ])
        code, report = self.check_restore(current, candidate)
        self.assertEqual(code, 1)
        self.assertEqual(report["findings"], [
            {"code": "restore_candidate_deleting_contact_without_receipt", "count": 1},
            {"code": "restore_candidate_deleting_recording_without_receipt", "count": 1},
            {"code": "restore_would_reintroduce_contacts_marked_for_deletion", "count": 3},
            {"code": "restore_would_reintroduce_recordings_marked_for_deletion", "count": 3},
        ])

    def test_completed_contact_cleanup_detects_restored_links_without_the_contact(self):
        receipts = [
            ("tenant", "gone", 0, "complete", 13, 13),
            ("tenant", "in-progress", 0, "deleting", 3, 2),
            ("tenant", "completed-in-candidate", 0, "deleting", 3, 2),
        ]
        tenants = ("tenant", "other")
        current = self.make_database("current", tenants, deletions=receipts)
        candidate = self.make_database("candidate", tenants, deletions=[
            *receipts[:2], ("tenant", "completed-in-candidate", 0, "complete", 13, 13),
        ])
        db = self.snapshots[candidate]
        with db.transaction():
            db.execute("""
                INSERT INTO speaker_assignment (tenant_id, contact, deleted) VALUES
                    ('tenant', 'gone', FALSE), ('other', 'gone', FALSE), ('tenant', 'in-progress', FALSE), ('tenant', 'gone', TRUE);
                INSERT INTO speaker_voice_match (tenant_id, contact, deleted) VALUES ('tenant', 'gone', FALSE);
                INSERT INTO person_memory (tenant_id, person_memory_id, contact, deleted) VALUES ('tenant', 'old-memory', 'gone', TRUE), ('tenant', 'returned-memory', 'gone', FALSE);
                INSERT INTO memory_evidence (tenant_id, memory, deleted) VALUES ('tenant', 'old-memory', FALSE);
                INSERT INTO occasion_participant VALUES ('tenant', 'gone', FALSE);
                INSERT INTO voiceprint_enrollment (tenant_id, voiceprint_enrollment_id, contact, consent_epoch, deleted) VALUES ('tenant', 'old-enrollment', 'gone', 1, FALSE);
                INSERT INTO recording_summary (tenant_id, source_contact, deleted) VALUES ('tenant', 'completed-in-candidate', FALSE);
                INSERT INTO action_item (tenant_id, source_contact, assignee, deleted) VALUES ('tenant', 'gone', 'completed-in-candidate', FALSE);
                INSERT INTO note_generation_checkpoint (tenant_id, contact_refs, deleted) VALUES
                    ('tenant', '|other|gone|completed-in-candidate|', FALSE), ('tenant', '|not-gone|', FALSE), ('other', '|gone|', FALSE);
            """)
        code, report = self.check_restore(current, candidate)
        self.assertEqual(code, 1)
        self.assertEqual(report["restore_risks"]["contacts_marked_for_deletion"], 0)
        self.assertEqual(report["restore_risks"]["contact_deletion_receipts"], 0)
        self.assertEqual(report["findings"], [
            {"code": "restore_would_reintroduce_orphaned_memory_evidence", "count": 1},
            {"code": "restore_would_reintroduce_deleted_contact_references", "count": 9},
        ])

    def test_pending_contact_cleanup_rejects_links_from_steps_it_has_passed(self):
        tenants = ("tenant", "other")
        contact = ("tenant", "pending", 0, "deleting", 2, None)
        receipt = ("tenant", "pending", 0, "deleting", 10, 9)
        current = self.make_database("current", tenants, contacts=[contact], deletions=[receipt])
        candidate = self.make_database(
            "candidate", tenants, contacts=[contact, ("tenant", "candidate-only", 0, "deleting", 2, None)],
            deletions=[receipt, ("tenant", "candidate-only", 0, "deleting", 4, 3)],
        )
        db = self.snapshots[candidate]
        with db.transaction():
            db.execute("""
                INSERT INTO action_item (tenant_id, assignee, deleted) VALUES
                    ('tenant', 'pending', FALSE), ('other', 'pending', FALSE);
                INSERT INTO voiceprint_enrollment (tenant_id, voiceprint_enrollment_id, contact, deleted) VALUES
                    ('tenant', 'next-stage', 'candidate-only', FALSE);
            """)

        code, report = self.check_restore(current, candidate)
        self.assertEqual(code, 0)
        self.assertEqual(report["findings"], [])

        db = self.snapshots[candidate]
        with db.transaction():
            db.execute("""
                UPDATE action_item SET source_contact = assignee;
                INSERT INTO speaker_assignment (tenant_id, contact, deleted) VALUES ('tenant', 'pending', FALSE);
                INSERT INTO speaker_voice_match (tenant_id, enrollment, deleted) VALUES ('tenant', 'next-stage', FALSE);
            """)

        code, report = self.check_restore(current, candidate)
        self.assertEqual(code, 1)
        self.assertEqual(report["findings"], [
            {"code": "restore_would_reintroduce_deleted_contact_references", "count": 3},
        ])

    def test_pending_recording_cleanup_rejects_restored_parents_and_completed_dependencies(self):
        receipts = [("tenant", "early", 0, "deleting", 3, 2), ("tenant", "late", 0, "deleting", 16, 15)]
        tenants = ("tenant", "other")
        contact = ("tenant", "consenting", 0, "active", 1, 100)
        current = self.make_database("current", tenants, contacts=[contact], recording_deletions=receipts)
        candidate = self.make_database("candidate", tenants, contacts=[contact], recording_deletions=[
            *receipts, ("tenant", "candidate-only", 0, "deleting", 7, 6),
        ])
        for data in (current, candidate):
            db = self.snapshots[data]
            with db.transaction():
                db.execute("INSERT INTO recording VALUES ('tenant', 'early', FALSE, 'deleting')")
                db.execute("UPDATE recording_deletion SET audio_asset_id = 'removed-asset' WHERE source_recording_id = 'late'")
        db = self.snapshots[candidate]
        with db.transaction():
            db.execute("""
                INSERT INTO recording VALUES ('tenant', 'candidate-only', FALSE, 'deleting');
                INSERT INTO action_item (tenant_id, recording, deleted) VALUES ('tenant', 'early', FALSE);
                INSERT INTO audio_asset VALUES ('other', 'removed-asset', FALSE);
                INSERT INTO voiceprint_enrollment
                    (tenant_id, voiceprint_enrollment_id, recording, contact, consent_epoch, deleted)
                    VALUES ('tenant', 'next-stage', 'candidate-only', 'consenting', 1, FALSE);
            """)
        code, report = self.check_restore(current, candidate)
        self.assertEqual(code, 0)
        self.assertEqual(report["findings"], [])

        db = self.snapshots[candidate]
        with db.transaction():
            db.execute("""
                INSERT INTO recording VALUES ('tenant', 'late', FALSE, 'deleting');
                INSERT INTO analysis_job VALUES ('tenant', 'early', FALSE);
                INSERT INTO audio_asset VALUES ('tenant', 'removed-asset', FALSE);
                INSERT INTO voiceprint_embedding VALUES ('tenant', 'next-stage', FALSE);
                INSERT INTO speaker_voice_match (tenant_id, recording, enrollment, deleted)
                    VALUES ('tenant', 'another-recording', 'next-stage', FALSE);
            """)
        code, report = self.check_restore(current, candidate)
        self.assertEqual(code, 1)
        self.assertEqual(report["findings"], [
            {"code": "restore_would_reintroduce_recordings_marked_for_deletion", "count": 1},
            {"code": "restore_would_reintroduce_deleted_recording_references", "count": 4},
        ])

    def test_completed_recording_cleanup_checks_direct_and_cross_recording_references(self):
        tenants = ("tenant", "other")
        receipts = [
            ("tenant", "gone", 0, "complete", 17, 16),
            ("tenant", "in-progress", 0, "deleting", 8, 7),
            ("tenant", "complete-in-candidate", 0, "deleting", 8, 7),
        ]
        current = self.make_database("current", tenants, recording_deletions=receipts)
        candidate = self.make_database("candidate", tenants, contacts=[
            ("tenant", "consenting", 0, "active", 1, 100), ("other", "other-consenting", 0, "active", 1, 100),
        ], recording_deletions=[
            *receipts[:2], ("tenant", "complete-in-candidate", 0, "complete", 17, 16),
        ])
        db = self.snapshots[current]
        with db.transaction():
            db.execute("""INSERT INTO voiceprint_enrollment (tenant_id, voiceprint_enrollment_id, recording, deleted)
                          VALUES ('tenant', 'processed-enrollment', 'gone', TRUE)""")
        db = self.snapshots[candidate]
        with db.transaction():
            db.execute("""
                INSERT INTO transcript_segment VALUES
                    ('tenant', 'gone-segment', 'gone', FALSE), ('tenant', 'in-progress-segment', 'in-progress', FALSE),
                    ('other', 'other-segment', 'gone', FALSE), ('tenant', 'inactive-segment', 'gone', TRUE);
                INSERT INTO analysis_job VALUES ('tenant', 'complete-in-candidate', FALSE);
                INSERT INTO transcript_segment_origin VALUES ('tenant', 'gone', FALSE);
                INSERT INTO note_generation_checkpoint (tenant_id, recording, deleted) VALUES ('tenant', 'gone', FALSE);
                INSERT INTO voiceprint_enrollment (tenant_id, voiceprint_enrollment_id, recording, contact, consent_epoch, deleted) VALUES
                    ('tenant', 'returning-enrollment', 'gone', 'consenting', 1, FALSE),
                    ('other', 'valid-other-tenant', 'gone', 'other-consenting', 1, FALSE);
                INSERT INTO voiceprint_embedding VALUES
                    ('tenant', 'returning-enrollment', FALSE), ('other', 'valid-other-tenant', FALSE);
                INSERT INTO speaker_voice_match (tenant_id, recording, enrollment, source_segment, deleted) VALUES
                    ('tenant', 'retained', 'returning-enrollment', 'gone-segment', FALSE),
                    ('tenant', 'retained', 'processed-enrollment', NULL, FALSE),
                    ('other', 'retained', 'valid-other-tenant', 'other-segment', FALSE),
                    ('tenant', 'retained', 'returning-enrollment', NULL, TRUE);
            """)
        code, report = self.check_restore(current, candidate)
        self.assertEqual(code, 1)
        self.assertEqual(report["restore_risks"]["recordings_marked_for_deletion"], 0)
        self.assertEqual(report["restore_risks"]["recording_deletion_receipts"], 0)
        self.assertEqual(report["findings"], [
            {"code": "restore_would_reintroduce_orphaned_voice_match_references", "count": 1},
            {"code": "restore_would_reintroduce_deleted_recording_references", "count": 8},
            {"code": "restore_would_lose_audio_deletion_markers", "count": 1},
        ])

    def test_refuses_restored_evidence_without_its_same_tenant_parent(self):
        tenants = ("tenant", "other")
        current = self.make_database("current", tenants)
        candidate = self.make_database("candidate", tenants)
        db = self.snapshots[candidate]
        with db.transaction():
            db.execute("""
                INSERT INTO person_memory (tenant_id, person_memory_id, status, deleted) VALUES
                    ('other', 'old-memory', 'confirmed', FALSE), ('tenant', 'kept-memory', 'removed', FALSE),
                    ('tenant', 'deleted-memory', 'confirmed', TRUE);
                INSERT INTO memory_evidence (tenant_id, memory, deleted) VALUES
                    ('tenant', 'old-memory', FALSE), ('tenant', 'deleted-memory', FALSE),
                    ('tenant', 'kept-memory', FALSE), ('tenant', 'old-memory', TRUE);
                INSERT INTO voiceprint_enrollment (tenant_id, voiceprint_enrollment_id, deleted) VALUES
                    ('other', 'old-enrollment', FALSE), ('tenant', 'kept-enrollment', FALSE), ('tenant', 'deleted-enrollment', TRUE);
                INSERT INTO transcript_segment VALUES
                    ('tenant', 'kept-segment', 'kept-recording', FALSE), ('other', 'old-segment', 'old-recording', FALSE),
                    ('tenant', 'deleted-segment', 'kept-recording', TRUE);
                INSERT INTO speaker_voice_match (tenant_id, enrollment, source_segment, deleted) VALUES
                    ('tenant', 'old-enrollment', 'old-segment', FALSE), ('tenant', 'deleted-enrollment', 'kept-segment', FALSE),
                    ('tenant', 'kept-enrollment', 'deleted-segment', FALSE), ('tenant', 'kept-enrollment', 'kept-segment', FALSE),
                    ('tenant', NULL, NULL, FALSE), ('tenant', 'old-enrollment', 'old-segment', TRUE);
            """)
        code, report = self.check_restore(current, candidate)
        self.assertEqual(code, 1)
        self.assertEqual(report["findings"], [
            {"code": "restore_would_reintroduce_orphaned_memory_evidence", "count": 2},
            {"code": "restore_would_reintroduce_orphaned_voice_match_references", "count": 3},
        ])

    def test_rejects_removed_memory_and_vectors_without_a_live_enrollment(self):
        tenants = ("tenant", "other")
        current = self.make_database("current", tenants)
        candidate = self.make_database("candidate", tenants, contacts=[("tenant", "consenting", 0, "active", 1, 100)])
        db = self.snapshots[current]
        with db.transaction():
            db.execute("""
                INSERT INTO person_memory VALUES
                    ('tenant', 'restored-content', 'contact', FALSE, 'removed', NULL),
                    ('tenant', 'restored-state', 'contact', FALSE, 'removed', NULL),
                    ('tenant', 'still-removed', 'contact', FALSE, 'removed', NULL);
            """)
        db = self.snapshots[candidate]
        with db.transaction():
            db.execute("""
                INSERT INTO person_memory VALUES
                    ('tenant', 'restored-content', 'contact', FALSE, 'removed', 'synthetic text'),
                    ('tenant', 'restored-state', 'contact', FALSE, 'confirmed', NULL),
                    ('tenant', 'still-removed', 'contact', FALSE, 'removed', NULL),
                    ('other', 'restored-state', 'contact', FALSE, 'confirmed', 'unrelated synthetic text');
                INSERT INTO voiceprint_enrollment (tenant_id, voiceprint_enrollment_id, contact, consent_epoch, deleted) VALUES
                    ('tenant', 'deleted-enrollment', NULL, NULL, TRUE), ('tenant', 'live-enrollment', 'consenting', 1, FALSE),
                    ('other', 'wrong-tenant', NULL, NULL, FALSE);
                INSERT INTO voiceprint_embedding VALUES
                    ('tenant', 'missing-enrollment', FALSE), ('tenant', 'wrong-tenant', FALSE),
                    ('tenant', 'deleted-enrollment', FALSE), ('tenant', 'live-enrollment', FALSE),
                    ('tenant', 'already-deleted-vector', TRUE);
            """)
        code, report = self.check_restore(current, candidate)
        self.assertEqual(code, 1)
        self.assertEqual(report["findings"], [
            {"code": "restore_would_reintroduce_removed_person_memories", "count": 2},
            {"code": "restore_would_reintroduce_orphaned_voiceprints", "count": 3},
        ])

    def test_restore_keeps_audio_deletion_markers_scoped_to_the_same_owner(self):
        receipts = [("tenant", "recording-deleted", 0, "complete", 17, 16)]
        current = self.make_database("current", recording_deletions=receipts)
        candidate = self.make_database("candidate", recording_deletions=receipts)
        owner, unrelated_owner, key = "a" * 64, "b" * 64, "c" * 64
        (current / "audio" / owner / ".deleted" / key).mkdir(parents=True)
        (candidate / "audio" / unrelated_owner / ".deleted" / key).mkdir(parents=True)
        code, report = self.check_restore(current, candidate)
        self.assertEqual(code, 1)
        self.assertEqual(report["findings"], [{"code": "restore_would_lose_audio_deletion_markers", "count": 1}])

        (candidate / "audio" / owner / ".deleted" / key).mkdir(parents=True)
        code, report = self.check_restore(current, candidate)
        self.assertEqual(code, 0)
        self.assertEqual(report["findings"], [])

    def test_restore_detects_all_persisted_audio_paths_even_when_the_marker_is_present(self):
        current = self.make_database("current")
        candidate = self.make_database("candidate")
        owner, unrelated_owner, key = "a" * 64, "b" * 64, "c" * 64
        (candidate / "audio" / owner / ".deleted" / key).mkdir(parents=True)
        (candidate / "audio" / unrelated_owner / key).mkdir(parents=True)
        code, report = self.check_restore(current, candidate)
        self.assertEqual(code, 0)
        self.assertEqual(report["findings"], [])

        for stale_path in (key, ".captures/" + key, ".file-uploads/" + key):
            directory = candidate / "audio" / owner / stale_path
            directory.mkdir(parents=True)
            (directory / "synthetic-audio").write_bytes(b"fixture")

        code, report = self.check_restore(current, candidate)
        self.assertEqual(code, 1)
        self.assertEqual(report["findings"], [{"code": "restore_would_reintroduce_deleted_audio", "count": 1}])

    def test_restore_requires_both_audio_roots_and_rejects_symlink_markers(self):
        current = self.make_database("current")
        candidate = self.make_database("candidate")
        (current / "audio").rmdir()
        (candidate / "audio").rmdir()
        code, report = self.check_restore(current, candidate)
        self.assertEqual(code, 1)
        self.assertEqual(report["findings"], [
            {"code": "restore_current_audio_root_missing_or_invalid"},
            {"code": "restore_candidate_audio_root_missing_or_invalid"},
        ])

        owner, key = "a" * 64, "b" * 64
        original = current / "audio" / owner / ".deleted" / key
        original.mkdir(parents=True)
        copied = candidate / "audio" / owner / ".deleted" / key
        copied.parent.mkdir(parents=True)
        copied.symlink_to(original, target_is_directory=True)
        code, report = self.check_restore(current, candidate)
        self.assertEqual(code, 1)
        self.assertEqual(report["findings"], [
            {"code": "restore_candidate_invalid_audio_deletion_markers", "count": 1},
            {"code": "restore_would_lose_audio_deletion_markers", "count": 1},
        ])

    def test_restore_detects_private_audit_fields_that_are_missing_or_redacted_in_current_evidence(self):
        def audit(key, object_key, before, after, tenant="tenant"):
            return (key, tenant, object_key, "record", "runtime.business_record", "record.updated",
                    json.dumps(before), json.dumps(after))

        marker = "only-a-synthetic-private-value"
        redacted = audit("same-event", "transcript_segment", {"text": "[REDACTED]"}, {"model_text": "[REDACTED]"})
        unchanged_private = audit("unchanged", "voiceprint_embedding", {}, {"vector_f32le": marker, "duration_ms": 10})
        same_id_other_tenant = audit("other-tenant", "contact", {}, {"name": marker}, tenant="other")
        tenants = ("tenant", "other")
        current = self.make_database("current", tenants, audits=[redacted, unchanged_private, same_id_other_tenant])
        unchanged_with_new_metadata = audit("unchanged", "voiceprint_embedding", {}, {"duration_ms": 20, "vector_f32le": marker})
        candidate = self.make_database("candidate", tenants, audits=[
            audit("same-event", "transcript_segment", {"text": marker}, {"model_text": marker}),
            audit("before-only", "voiceprint_embedding", {"vector_f32le": marker}, {}),
            audit("other-tenant", "contact", {}, {"name": marker}),
            unchanged_with_new_metadata,
            audit("safe", "transcript_segment", {"text": "", "model_text": None}, {"text": "[REDACTED]"}),
        ])
        code, report = self.check_restore(current, candidate)
        self.assertEqual(code, 1)
        self.assertEqual(report["findings"], [{"code": "restore_would_reintroduce_private_audit_snapshots", "count": 3}])
        self.assertNotIn(marker, json.dumps(report))

        preserved = self.make_database("unchanged", tenants, audits=[redacted, unchanged_with_new_metadata])
        self.assertEqual(self.check_restore(current, preserved)[0], 0)

    def test_privacy_inventory_counts_retained_rows_without_emitting_their_contents(self):
        marker = "private-inventory-synthetic-marker"
        cutoff = 1797062400000
        data = self.make_database("inventory", audits=[
            ("private-audit", "tenant", "transcript_segment", "record", "runtime.business_record", "record_updated",
             json.dumps({"text": marker}), json.dumps({"text": marker, "model_text": marker})),
            ("sealed-audit", "tenant", "transcript_segment", "record", "runtime.business_record", "record_created",
             "{}", json.dumps({"text": "[REDACTED]", "model_text": None})),
            ("raw-path", "tenant", "auth", "record", "runtime.security", "auth_tenant_denied", "{}", "{}"),
        ], operations=[
            ("action", "tenant", "person_memory.edit", "person_memory", "record", "action", "action.execution",
             json.dumps({"record": {"data": {"content": marker}}})),
            ("generic", "tenant", "create", "scene", "record", "record", "record.mutation",
             json.dumps({"data": {"name": marker}})),
            ("no-snapshot", "tenant", "recording.edit", "recording", "record", "action", "action.execution",
             json.dumps({"output": {"title": marker}})),
        ])
        database = self.snapshots[data]
        with database.transaction():
            database.execute("UPDATE _audit_events SET created_at=%s", (cutoff-10,))
            database.execute("UPDATE _audit_events SET metadata_json=%s WHERE audit_event_id='raw-path'",
                             (json.dumps({"path": marker}),))
            database.execute("UPDATE _audit_events SET created_at=%s WHERE audit_event_id='sealed-audit'", (cutoff,))
            database.execute("UPDATE _operations SET created_at=%s", (cutoff-2,))
            database.execute("UPDATE _operations SET created_at=%s WHERE operation_id='no-snapshot'", (cutoff,))

        with temp_snapshot(database) as snapshot:
            report = self.inspector.postgres_privacy_inventory(snapshot, 0)
            self.assertEqual(report["checked_audit_events"], 3)
            self.assertEqual(report["checked_operation_receipts"], 3)
            self.assertEqual([(row["source"], row["object_key"], row["count"], row["last_seen_ms"]) for row in report["findings"]], [
                ("audit_snapshot", "transcript_segment", 1, cutoff-10),
                ("operation_snapshot", "person_memory", 1, cutoff-2),
                ("operation_snapshot", "scene", 1, cutoff-2),
                ("security_audit_path", "runtime.security", 1, cutoff-10),
            ])
            self.assertNotIn(marker, json.dumps(report))
            since = self.inspector.privacy_start("2026-12-12T16:00:00+08:00")
            self.assertEqual(self.inspector.postgres_privacy_inventory(snapshot, since), {
                "status": "ok", "since_ms": cutoff, "checked_audit_events": 1,
                "checked_operation_receipts": 1, "findings": [],
            })
        from argparse import ArgumentTypeError

        with self.assertRaises(ArgumentTypeError):
            self.inspector.privacy_start("2026-12-12T08:00:00")

    def test_restore_compares_only_private_record_fields_of_the_same_operation(self):
        def receipt(key, object_key, data, resource="record", owner="action"):
            return (key, "tenant", object_key + ".update", object_key, resource, owner, "action.execution", json.dumps(data))

        marker = "synthetic-private-receipt"
        current = self.make_database("current", operations=[
            receipt("typed", "contact", {"output": {"id": "record"}}),
            receipt("unchanged", "occasion", {"record": {"data": {"notes": marker}}}),
            receipt("wrong-resource", "recording", {"record": {"data": {"title": marker}}}, resource="another"),
        ])
        candidate = self.make_database("candidate", operations=[
            receipt("typed", "contact", {"record": {"data": {"name": marker, "notes": marker}}}),
            receipt("unchanged", "occasion", {"record": {"data": {"notes": marker, "scene": "scene"}}}),
            receipt("wrong-resource", "recording", {"record": {"data": {"title": marker}}}),
            receipt("safe", "person_memory", {"record": {"data": {"content": "[REDACTED]"}}}),
            receipt("other-owner", "recording", {"record": {"data": {"title": marker}}}, owner="other"),
        ])
        code, report = self.check_restore(current, candidate)
        self.assertEqual(code, 1)
        self.assertEqual(report["findings"], [{"code": "restore_would_reintroduce_private_operation_snapshots", "count": 2}])
        self.assertNotIn(marker, json.dumps(report))

    def test_restore_detects_raw_paths_added_or_changed_in_security_audit(self):
        def snapshot(name, paths):
            data = self.make_database(name, tenants=("tenant", "other"))
            db = self.snapshots[data]
            with db.transaction(), db.cursor() as cursor:
                cursor.executemany("""
                    INSERT INTO _audit_events (audit_event_id, tenant_id, object_key, family, event, metadata_json)
                    VALUES (%s, %s, 'auth', 'runtime.security', 'auth_tenant_denied', %s)
                """, [(key, tenant, json.dumps({"method": "GET", "path": path})) for key, tenant, path in paths])
            return data

        marker = "/api/recordings/synthetic-private-path"
        current = snapshot("current", [
            ("redacted", "tenant", "[REDACTED]"), ("preserved", "tenant", marker),
            ("changed", "tenant", marker + "-current"), ("other-scope", "other", marker),
        ])
        candidate = snapshot("candidate", [
            ("redacted", "tenant", marker), ("preserved", "tenant", marker),
            ("changed", "tenant", marker), ("other-scope", "tenant", marker),
            ("new", "tenant", marker), ("redacted-new", "tenant", "[REDACTED]"),
            ("absent", "tenant", None),
        ])
        code, report = self.check_restore(current, candidate)
        self.assertEqual(code, 1)
        self.assertEqual(report["findings"], [{"code": "restore_would_reintroduce_private_security_audit_paths", "count": 4}])
        self.assertNotIn(marker, json.dumps(report))

        safe = snapshot("safe", [("redacted", "tenant", "[REDACTED]"), ("preserved", "tenant", marker)])
        self.assertEqual(self.check_restore(current, safe)[0], 0)

    def test_restore_detects_scene_names_and_generic_record_receipts(self):
        marker = "synthetic-private-scene-name"

        def receipt(key, object_key, values):
            return (key, "tenant", "create", object_key, key, "record", "record.mutation",
                    json.dumps({"data": values}))

        unchanged = receipt("same", "scene", {"name": marker})
        current = self.make_database("current", operations=[unchanged])
        candidate = self.make_database("candidate", audits=[
            ("audit", "tenant", "scene", "old-scene", "runtime.business_record", "record_created", "{}",
             json.dumps({"name": marker})),
        ], operations=[
            unchanged,
            receipt("old-scene", "scene", {"name": marker}),
            receipt("old-contact", "contact", {"notes": marker}),
            receipt("safe", "scene", {"name": "[REDACTED]"}),
        ])

        code, report = self.check_restore(current, candidate)
        self.assertEqual(code, 1)
        self.assertEqual({item["code"]: item["count"] for item in report["findings"]}, {
            "restore_would_reintroduce_private_audit_snapshots": 1,
            "restore_would_reintroduce_private_operation_snapshots": 2,
        })
        self.assertNotIn(marker, json.dumps(report))


if __name__ == "__main__":
    unittest.main()
