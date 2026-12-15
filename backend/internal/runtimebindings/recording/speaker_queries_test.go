package recording

import (
	"context"
	"database/sql"
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestTranscriptShowsOnlyCurrentVoiceEnrollment(t *testing.T) {
	db := openQueryTestDatabase(t)
	_, err := db.ExecContext(t.Context(), `
		CREATE TEMP TABLE recording (record_id TEXT, occasion TEXT);
		CREATE TEMP TABLE transcript_segment (record_id TEXT, recording TEXT, speaker_label TEXT, superseded BOOLEAN,
			start_ms BIGINT, end_ms BIGINT, text TEXT, model_text TEXT, model_speaker_label TEXT, derived BOOLEAN);
		CREATE TEMP TABLE speaker_assignment (record_id TEXT, recording TEXT, speaker_label TEXT, contact TEXT, revision BIGINT);
		CREATE TEMP TABLE contact (record_id TEXT, name TEXT, status TEXT, voice_authorized_at BIGINT, voice_consent_epoch BIGINT);
		CREATE TEMP TABLE voiceprint_enrollment (record_id TEXT, recording TEXT, assignment TEXT, contact TEXT, assignment_revision BIGINT,
			consent_epoch BIGINT, status TEXT, failure_code TEXT, source_segment TEXT, start_ms BIGINT, end_ms BIGINT,
			occasion_range TEXT, confirmation_default_occasion TEXT);
		CREATE TEMP TABLE recording_occasion_range (record_id TEXT, recording TEXT, occasion TEXT, active BOOLEAN);
		CREATE TEMP TABLE occasion (record_id TEXT, scene TEXT, title TEXT, starts_at BIGINT, location TEXT);
		CREATE TEMP TABLE scene (record_id TEXT, name TEXT);

		INSERT INTO recording VALUES ('rec', 'default-occasion');
		INSERT INTO recording_occasion_range VALUES ('previous-range', 'rec', 'previous-occasion', FALSE);
		INSERT INTO occasion VALUES ('default-occasion', 'scene-a', '项目会议', 1000, '北楼'), ('previous-occasion', 'scene-b', '外出讨论', 2000, '南楼');
		INSERT INTO scene VALUES ('scene-a', '办公室'), ('scene-b', '现场');
		INSERT INTO transcript_segment VALUES
			('a-first', 'rec', 'A', FALSE, 1000, 2000, 'test', 'test', 'A', FALSE),
			('a-later', 'rec', 'A', FALSE, 2000, 3000, 'test', 'test', 'A', FALSE),
			('b', 'rec', 'B', FALSE, 3000, 4000, 'test', 'test', 'B', FALSE),
			('c', 'rec', 'C', FALSE, 4000, 5000, 'test', 'test', 'C', FALSE),
			('d', 'rec', 'D', FALSE, 5000, 6000, 'test', 'test', 'D', FALSE),
			('e', 'rec', 'E', FALSE, 6000, 7000, 'test', 'test', 'E', FALSE);
		INSERT INTO contact VALUES
			('A', 'A', 'active', 1500, 2), ('B', 'B', 'active', 0, 2),
			('C', 'C', 'active', 1500, 1), ('D', 'D', 'archived', 1500, 1), ('E', 'E', 'active', 1500, 1);
		INSERT INTO speaker_assignment VALUES
			('assign-a', 'rec', 'A', 'A', 1), ('assign-b', 'rec', 'B', 'B', 1),
			('assign-c', 'rec', 'C', 'C', 2), ('assign-d', 'rec', 'D', 'D', 1), ('assign-e', 'rec', 'E', 'E', 1);
		INSERT INTO voiceprint_enrollment VALUES
			('old-grant', 'rec', 'assign-a', 'A', 1, 1, 'registered', NULL, 'a-first', 1000, 2000, NULL, NULL),
			('rejected-sample', 'rec', 'assign-a', 'A', 1, 2, 'rejected', 'recorder.voice_sample_unavailable', 'a-later', 2000, 3000, 'previous-range', NULL),
			('no-grant', 'rec', 'assign-b', 'B', 1, 2, 'registered', NULL, 'b', 3000, 4000, NULL, NULL),
			('old-assignment', 'rec', 'assign-c', 'C', 1, 1, 'registered', NULL, 'c', 4000, 5000, NULL, NULL),
			('archived-contact', 'rec', 'assign-d', 'D', 1, 1, 'registered', NULL, 'd', 5000, 6000, NULL, NULL),
			('current-sample', 'rec', 'assign-e', 'E', 1, 1, 'registered', NULL, 'e', 6110, 6900, NULL, NULL);
	`)
	if err != nil {
		t.Fatal(err)
	}
	// This fixture executes the projection directly in PostgreSQL. The Runtime
	// integration covers Object SQL's literal CONTAINS and bound pagination.
	query := strings.Replace(transcriptSegmentsSQL, "CONTAINS(s.text, :keyword)", "STRPOS(s.text, :keyword) > 0", 1)
	for _, show := range []bool{false, true} {
		rows, err := db.QueryContext(t.Context(), `SELECT id, voice_enrollment_status, voice_enrollment_failure, voice_source_segment,
			voice_source_start_ms, voice_source_end_ms, scene_name, occasion_title, occasion_starts_at, occasion_location, enrollment
			FROM (`+query+`) ORDER BY id`,
			sql.Named("recording", "rec"), sql.Named("superseded", false), sql.Named("deleting_contact", "deleting"), sql.Named("keyword", nil),
			sql.Named("show_voice_enrollment", show), sql.Named("contact_status", "active"),
			sql.Named("authorization_start", 0), sql.Named("needs_consent", "needs_consent"), sql.Named("active", true), sql.Named("registered", "registered"))
		if err != nil {
			t.Fatal(err)
		}
		got := make(map[string]string)
		for rows.Next() {
			var id string
			var status, failure, source, scene, occasion, location, enrollment sql.NullString
			var startMS, endMS, occasionStarts sql.NullInt64
			if err := rows.Scan(&id, &status, &failure, &source, &startMS, &endMS, &scene, &occasion, &occasionStarts, &location, &enrollment); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			if _, exists := got[id]; exists {
				rows.Close()
				t.Fatalf("enrollment join duplicated segment %s", id)
			}
			got[id] = status.String + ":" + failure.String
			switch {
			case show && (id == "a-first" || id == "a-later"):
				if source.String != "a-later" || startMS != (sql.NullInt64{Int64: 2000, Valid: true}) || endMS.Valid ||
					scene.String != "现场" || occasion.String != "外出讨论" || occasionStarts.Int64 != 2000 || location.String != "南楼" || enrollment.Valid {
					t.Errorf("expected the attempted confirmation provenance for %s, got %v %v %v %v %v %v %v %v", id, source, startMS, endMS, scene, occasion, occasionStarts, location, enrollment)
				}
			case show && id == "e":
				if source.String != "e" || startMS.Int64 != 6110 || endMS.Int64 != 6900 ||
					scene.String != "办公室" || occasion.String != "项目会议" || occasionStarts.Int64 != 1000 || location.String != "北楼" || enrollment.String != "current-sample" {
					t.Errorf("expected the selected sample and its current default occasion, got %v %v %v %v %v %v %v %v", source, startMS, endMS, scene, occasion, occasionStarts, location, enrollment)
				}
			default:
				if source.Valid || startMS.Valid || endMS.Valid || scene.Valid || occasion.Valid || occasionStarts.Valid || location.Valid || enrollment.Valid {
					t.Errorf("unexpected enrollment provenance for %s while shown=%v", id, show)
				}
			}
		}
		if err := rows.Close(); err != nil {
			t.Fatal(err)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		want := map[string]string{"a-first": ":", "a-later": ":", "b": ":", "c": ":", "d": ":", "e": ":"}
		if show {
			want["a-first"], want["a-later"] = "rejected:recorder.voice_sample_unavailable", "rejected:recorder.voice_sample_unavailable"
			want["b"] = "needs_consent:"
			want["e"] = "registered:"
		}
		if !maps.Equal(got, want) {
			t.Errorf("voice enrollment shown=%v: got %v, want %v", show, got, want)
		}
	}
}

func TestConfirmedSpeakersAtOccasionBoundaries(t *testing.T) {
	db := openQueryTestDatabase(t)

	ctx := context.Background()
	_, err := db.ExecContext(ctx, `
		CREATE TEMP TABLE recording (record_id TEXT, occasion TEXT, status TEXT);
		CREATE TEMP TABLE recording_occasion_range (record_id TEXT, recording TEXT, occasion TEXT, active BOOLEAN, start_ms BIGINT, end_ms BIGINT);
		CREATE TEMP TABLE transcript_segment (recording TEXT, speaker_label TEXT, superseded BOOLEAN, start_ms BIGINT, end_ms BIGINT);
		CREATE TEMP TABLE speaker_assignment (record_id TEXT, recording TEXT, speaker_label TEXT, contact TEXT, revision BIGINT);
		CREATE TEMP TABLE contact (record_id TEXT, name TEXT, status TEXT, voice_authorized_at BIGINT, voice_consent_epoch BIGINT);
		CREATE TEMP TABLE occasion (record_id TEXT, title TEXT, scene TEXT, starts_at BIGINT, ends_at BIGINT, location TEXT, notes TEXT);
		CREATE TEMP TABLE occasion_participant (record_id TEXT, contact TEXT, occasion TEXT, active BOOLEAN);
		CREATE TEMP TABLE voiceprint_enrollment (record_id TEXT, recording TEXT, assignment TEXT, contact TEXT, status TEXT,
			assignment_revision BIGINT, consent_epoch BIGINT, occasion_range TEXT, start_ms BIGINT, end_ms BIGINT);

		INSERT INTO recording VALUES ('r', 'default', 'succeeded'), ('removing', 'deleted-source', 'deleting');
		INSERT INTO occasion VALUES
			('default', 'default', 'scene', 1, NULL, '', ''), ('work', 'work', 'scene', 2, NULL, '', ''),
			('other', 'other', 'scene', 3, NULL, '', ''), ('manual', 'manual', 'scene', 4, NULL, '', ''),
			('deleted-source', 'deleted-source', 'scene', 5, NULL, '', '');
		INSERT INTO occasion_participant VALUES
			('manual-entry', 'A', 'manual', TRUE), ('duplicate-evidence', 'B', 'work', TRUE),
			('removed-entry', 'D', 'manual', FALSE), ('deleting-contact', 'I', 'manual', TRUE);
		INSERT INTO recording_occasion_range VALUES
			('first', 'r', 'work', TRUE, 3000, 5000),
			('second', 'r', 'other', TRUE, 5000, 7000),
			('later', 'r', 'work', TRUE, 8500, 9500),
			('inactive', 'r', 'work', FALSE, 1000, 2500);
		INSERT INTO transcript_segment VALUES
			('r', 'A', FALSE, 1000, 2500),
			('r', 'B', FALSE, 2800, 3400),
			('r', 'C', FALSE, 3000, 4000),
			('r', 'D', FALSE, 7000, 8000),
			('r', 'E', FALSE, 4700, 5200),
			('r', 'F', FALSE, 8500, 9400),
			('r', 'G', TRUE, 3100, 3900),
			('r', 'I', FALSE, 3300, 3500),
			('r', 'unknown', FALSE, 3300, 4200);
		INSERT INTO contact
			SELECT speaker_label, speaker_label, 'active', 1, 1 FROM transcript_segment WHERE speaker_label <> 'unknown';
		UPDATE contact SET status = 'archived' WHERE record_id = 'F';
		UPDATE contact SET status = 'deleting' WHERE record_id = 'I';
		INSERT INTO speaker_assignment
			SELECT speaker_label, recording, speaker_label, record_id, 1
			FROM transcript_segment LEFT JOIN contact ON name = speaker_label;
		INSERT INTO transcript_segment VALUES ('removing', 'Z', FALSE, 1000, 2500);
		INSERT INTO speaker_assignment VALUES ('Z', 'removing', 'Z', 'A', 1);
		INSERT INTO contact VALUES ('H', 'H', 'active', 0, 1);
		INSERT INTO speaker_assignment VALUES ('H', 'r', 'H', 'H', 1);
		INSERT INTO voiceprint_enrollment VALUES
			('early', 'r', 'A', 'A', 'registered', 1, 1, NULL, 1200, 2200),
			('explicit', 'r', 'C', 'C', 'registered', 1, 1, 'first', 3100, 3900),
			('resumed', 'r', 'D', 'D', 'registered', 1, 1, NULL, 7100, 7900),
			('unconsented', 'r', 'C', 'C', 'registered', 1, 2, 'first', 3100, 3900),
			('withdrawn', 'r', 'H', 'H', 'registered', 1, 1, 'first', 3100, 3900);
	`)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name  string
		query string
		args  []sql.NamedArg
		want  []string
	}{
		{"early default source", recordingSpeakersSQL, sourceSpeakerParameters("early"), []string{"A", "B"}},
		{"explicit source", recordingSpeakersSQL, sourceSpeakerParameters("explicit"), []string{"B", "C", "E"}},
		{"resumed default source", recordingSpeakersSQL, sourceSpeakerParameters("resumed"), []string{"D"}},
		{"invalid consent epoch", recordingSpeakersSQL, sourceSpeakerParameters("unconsented"), nil},
		{"withdrawn at current epoch", recordingSpeakersSQL, sourceSpeakerParameters("withdrawn"), nil},
		{"default occasion", occasionSpeakersSQL, occasionSpeakerParameters("default"), []string{"A", "B", "D"}},
		{"repeated explicit occasion", occasionSpeakersSQL, occasionSpeakerParameters("work"), []string{"B", "C", "E", "F"}},
		{"adjacent explicit occasion", occasionSpeakersSQL, occasionSpeakerParameters("other"), []string{"E"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := db.QueryContext(ctx, tc.query, tc.args...)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			var got []string
			for rows.Next() {
				var id, name string
				if err := rows.Scan(&id, &name); err != nil {
					t.Fatal(err)
				}
				got = append(got, name)
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("confirmed speakers = %v, want %v", got, tc.want)
			}
		})
	}

	for _, tc := range []struct {
		contact string
		want    []string
	}{
		{"A", []string{"default", "manual"}},
		{"B", []string{"default", "work"}},
		{"D", []string{"default"}},
		{"E", []string{"other", "work"}},
		{"F", []string{"work"}},
		{"G", nil},
		{"I", nil},
	} {
		t.Run("contact occasions "+tc.contact, func(t *testing.T) {
			rows, err := db.QueryContext(ctx, "SELECT id FROM ("+contactOccasionsSQL+") ORDER BY id",
				sql.Named("contact", tc.contact), sql.Named("active", true),
				sql.Named("deleting_contact", "deleting"), sql.Named("deleting_recording", "deleting"),
				sql.Named("superseded", false))
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			var got []string
			for rows.Next() {
				var id string
				if err := rows.Scan(&id); err != nil {
					t.Fatal(err)
				}
				got = append(got, id)
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("contact occasions = %v, want %v", got, tc.want)
			}
		})
	}
}

func sourceSpeakerParameters(enrollment string) []sql.NamedArg {
	return []sql.NamedArg{
		sql.Named("enrollment", enrollment),
		sql.Named("recording", "r"),
		sql.Named("active", true),
		sql.Named("superseded", false),
		sql.Named("registered", "registered"),
		sql.Named("contact_status", "active"),
		sql.Named("authorization_start", 0),
		sql.Named("deleting_contact", "deleting"),
	}
}

func occasionSpeakerParameters(occasion string) []sql.NamedArg {
	return []sql.NamedArg{
		sql.Named("occasion", occasion),
		sql.Named("active", true),
		sql.Named("superseded", false),
		sql.Named("deleting_recording", "deleting"),
		sql.Named("deleting_contact", "deleting"),
	}
}

func TestOccasionRecordingsOnlyUseTheDefaultForUncoveredTime(t *testing.T) {
	db := openQueryTestDatabase(t)
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `
		CREATE TEMP TABLE recording (record_id TEXT, occasion TEXT, title TEXT, source TEXT, status TEXT, duration_ms BIGINT, saved_at BIGINT, recorded_at BIGINT);
		CREATE TEMP TABLE recording_occasion_range (record_id TEXT, recording TEXT, occasion TEXT, active BOOLEAN, start_ms BIGINT, end_ms BIGINT);
		INSERT INTO recording VALUES
			('uncovered', 'default', '', 'file', 'succeeded', 100, 1797181220000, NULL),
			('prefix-gap', 'default', '', 'file', 'succeeded', 100, 1797181220000, 1796866200000),
			('interior-gap', 'default', '', 'file', 'succeeded', 100, 1797181220000, NULL),
			('suffix-gap', 'default', '', 'file', 'succeeded', 100, 1797181220000, NULL),
			('one-range', 'default', '', 'file', 'succeeded', 100, 1797181220000, NULL),
			('adjacent-ranges', 'default', '', 'file', 'succeeded', 100, 1797181220000, NULL),
			('explicit-default', 'default', '', 'file', 'succeeded', 100, 1797181220000, NULL),
			('inactive-range', 'default', '', 'file', 'succeeded', 100, 1797181220000, NULL);
		INSERT INTO recording_occasion_range VALUES
			('prefix', 'prefix-gap', 'other', TRUE, 1, 100),
			('left', 'interior-gap', 'other', TRUE, 0, 49),
			('right', 'interior-gap', 'other', TRUE, 50, 100),
			('suffix', 'suffix-gap', 'other', TRUE, 0, 99),
			('whole', 'one-range', 'other', TRUE, 0, 100),
			('first', 'adjacent-ranges', 'other', TRUE, 0, 50),
			('second', 'adjacent-ranges', 'other', TRUE, 50, 100),
			('explicit', 'explicit-default', 'default', TRUE, 0, 50),
			('remaining', 'explicit-default', 'other', TRUE, 50, 100),
			('removed', 'inactive-range', 'other', FALSE, 0, 100);
	`)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		occasion string
		want     []string
	}{
		{"default", []string{"explicit-default", "inactive-range", "interior-gap", "prefix-gap", "suffix-gap", "uncovered"}},
		{"other", []string{"adjacent-ranges", "explicit-default", "interior-gap", "one-range", "prefix-gap", "suffix-gap"}},
	} {
		t.Run(tc.occasion, func(t *testing.T) {
			rows, err := db.QueryContext(ctx, `SELECT id, recorded_at FROM (`+occasionRecordingsSQL+`) ORDER BY id`,
				sql.Named("occasion", tc.occasion), sql.Named("active", true))
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			var got []string
			for rows.Next() {
				var id string
				var recordedAt sql.NullInt64
				if err := rows.Scan(&id, &recordedAt); err != nil {
					t.Fatal(err)
				}
				if id == "prefix-gap" {
					if !recordedAt.Valid || recordedAt.Int64 != 1796866200000 {
						t.Errorf("recorded_at = %+v, want the known acquisition time", recordedAt)
					}
				} else if recordedAt.Valid {
					t.Errorf("recording %s was assigned an acquisition time", id)
				}
				got = append(got, id)
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("recordings = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestContactSpeechShowsTheOccasionAtSpeechStart(t *testing.T) {
	db := openQueryTestDatabase(t)
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `
		CREATE TEMP TABLE recording (record_id TEXT, occasion TEXT, title TEXT, status TEXT, saved_at BIGINT);
		CREATE TEMP TABLE recording_occasion_range (record_id TEXT, recording TEXT, occasion TEXT, active BOOLEAN, start_ms BIGINT, end_ms BIGINT);
		CREATE TEMP TABLE transcript_segment (record_id TEXT, recording TEXT, speaker_label TEXT, superseded BOOLEAN, start_ms BIGINT, end_ms BIGINT, text TEXT);
		CREATE TEMP TABLE speaker_assignment (recording TEXT, speaker_label TEXT, contact TEXT);
		CREATE TEMP TABLE contact (record_id TEXT, status TEXT);
		CREATE TEMP TABLE occasion (record_id TEXT, title TEXT);
		INSERT INTO contact VALUES ('person', 'active');
		INSERT INTO recording VALUES ('r', 'fallback', '', 'succeeded', 1), ('unassigned', NULL, '', 'succeeded', 1);
		INSERT INTO occasion VALUES ('fallback', 'Default'), ('work', 'Project'), ('next', 'Follow-up');
		INSERT INTO recording_occasion_range VALUES
			('old', 'r', 'next', FALSE, 1000, 3000),
			('first', 'r', 'work', TRUE, 3000, 5000),
			('second', 'r', 'next', TRUE, 5500, 7000),
			('one', 'unassigned', 'work', TRUE, 3000, 5000);
		INSERT INTO speaker_assignment VALUES ('r', 'speaker', 'person'), ('unassigned', 'speaker', 'person');
		INSERT INTO transcript_segment VALUES
			('default', 'r', 'speaker', FALSE, 1000, 3000, ''),
			('enter', 'r', 'speaker', FALSE, 2500, 3500, ''),
			('starting-exact', 'r', 'speaker', FALSE, 3000, 5000, ''),
			('many-ranges', 'r', 'speaker', FALSE, 3500, 6500, ''),
			('superseded', 'r', 'speaker', TRUE, 3500, 6500, ''),
			('unclassified-start', 'unassigned', 'speaker', FALSE, 2500, 3500, '');
	`)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := db.QueryContext(ctx, `SELECT id, occasion_title, crosses_occasion_range FROM (`+contactSpeechSQL+`)`,
		sql.Named("active", true), sql.Named("contact", "person"), sql.Named("superseded", false),
		sql.Named("deleting_recording", "deleting"), sql.Named("deleting_contact", "deleting"))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	type occasionContext struct {
		title   string
		crosses bool
	}
	got := make(map[string]occasionContext)
	for rows.Next() {
		var id string
		var title sql.NullString
		var crosses bool
		if err := rows.Scan(&id, &title, &crosses); err != nil {
			t.Fatal(err)
		}
		if _, exists := got[id]; exists {
			t.Fatalf("speech %q appeared twice", id)
		}
		got[id] = occasionContext{title.String, crosses}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := map[string]occasionContext{
		"default":            {"Default", false},
		"enter":              {"Default", true},
		"starting-exact":     {"Project", false},
		"many-ranges":        {"Project", true},
		"unclassified-start": {"", true},
	}
	if !maps.Equal(got, want) {
		t.Errorf("contact speech occasions = %v, want %v", got, want)
	}
}

func TestVoiceprintSourceUsesConfirmationUntilRegistration(t *testing.T) {
	db := openQueryTestDatabase(t)
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `
		CREATE TEMP TABLE recording (record_id TEXT, occasion TEXT, status TEXT, title TEXT, saved_at BIGINT, recorded_at BIGINT, source TEXT);
		CREATE TEMP TABLE recording_occasion_range (record_id TEXT, occasion TEXT, active BOOLEAN);
		CREATE TEMP TABLE speaker_assignment (record_id TEXT, contact TEXT, revision BIGINT, recording TEXT DEFAULT 'r');
		CREATE TEMP TABLE contact (record_id TEXT, name TEXT, status TEXT, voice_authorized_at BIGINT, voice_consent_epoch BIGINT);
		CREATE TEMP TABLE occasion (record_id TEXT, title TEXT, scene TEXT, starts_at BIGINT, location TEXT);
		CREATE TEMP TABLE scene (record_id TEXT, name TEXT);
		CREATE TEMP TABLE voiceprint_enrollment (record_id TEXT, recording TEXT, assignment TEXT, contact TEXT, status TEXT,
			assignment_revision BIGINT, consent_epoch BIGINT, occasion_range TEXT, confirmation_default_occasion TEXT,
			start_ms BIGINT, end_ms BIGINT, source_segment TEXT, failure_code TEXT, speaker_model_revision TEXT);

		INSERT INTO scene VALUES ('old-scene', 'Earlier'), ('new-scene', 'Later');
		INSERT INTO occasion VALUES
			('old', 'Weekly note', 'old-scene', 1796004000000, 'North room'),
			('new', 'Weekly note', 'new-scene', 1796608800000, 'South room');
		INSERT INTO recording VALUES ('r', 'new', 'succeeded', 'Recording', 1, 1, 'microphone');
		INSERT INTO contact VALUES ('c', 'Contact', 'active', 1, 1), ('withdrawn', 'Withdrawn', 'active', 0, 1);
		INSERT INTO speaker_assignment VALUES ('a', 'c', 1), ('a-withdrawn', 'withdrawn', 1);
		INSERT INTO recording_occasion_range VALUES ('removed', 'old', FALSE), ('active', 'old', TRUE);
		INSERT INTO voiceprint_enrollment VALUES
			('default-rejected', 'r', 'a', 'c', 'rejected', 1, 1, NULL, 'old', 7780, NULL, 'label', 'too-short', NULL),
			('explicit-rejected', 'r', 'a', 'c', 'rejected', 1, 1, 'removed', NULL, 7780, NULL, 'label', 'too-short', NULL),
			('explicit-registered', 'r', 'a', 'c', 'registered', 1, 1, 'active', NULL, 1070, 5070, 'sample', NULL, 'model'),
			('unclassified', 'r', 'a', 'c', 'queued', 1, 1, NULL, NULL, 7780, NULL, 'label', NULL, NULL),
			('registered', 'r', 'a', 'c', 'registered', 1, 1, NULL, NULL, 1070, 5070, 'sample', NULL, 'model'),
			('withdrawn-sample', 'r', 'a-withdrawn', 'withdrawn', 'registered', 1, 1, NULL, NULL, 1070, 5070, 'sample', NULL, 'model');
		ALTER TABLE voiceprint_enrollment ADD COLUMN retained_owner TEXT;
		INSERT INTO contact VALUES ('retained', 'Retained', 'active', 1, 2);
		INSERT INTO voiceprint_enrollment (record_id, contact, status, consent_epoch, retained_owner) VALUES
			('retained-valid', 'retained', 'registered', 2, 'owner'),
			('revoked-epoch', 'retained', 'registered', 1, 'owner'),
			('invalid', 'retained', 'rejected', 2, 'owner'),
			('orphan', 'retained', 'registered', 2, NULL);
	`)
	if err != nil {
		t.Fatal(err)
	}
	type source struct {
		id       string
		startsAt int64
		location string
	}
	for _, tc := range []struct {
		name, contact, scene, occasion string
		want                           []source
	}{
		{"explicit range and confirmation filters", "c", "old-scene", "old", []source{
			{"default-rejected", 1796004000000, "North room"}, {"explicit-registered", 1796004000000, "North room"},
			{"explicit-rejected", 1796004000000, "North room"},
		}},
		{"current default occasion", "c", "new-scene", "new", []source{{"registered", 1796608800000, "South room"}}},
		{"mismatched scene and occasion", "c", "old-scene", "new", nil},
		{"withdrawn at current epoch", "withdrawn", "new-scene", "new", nil},
		{"retained without playback", "retained", "", "", []source{{"retained-valid", 0, ""}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := db.QueryContext(ctx, `SELECT id, COALESCE(occasion_starts_at, 0), COALESCE(occasion_location, '') FROM (`+contactVoiceprintsSQL+`)`,
				sql.Named("active", true), sql.Named("registered", "registered"), sql.Named("deleting_recording", "deleting"),
				sql.Named("authorization_start", 0),
				sql.Named("status", "active"), sql.Named("contact", tc.contact), sql.Named("enrollment", nil),
				sql.Named("enrollment_status", nil), sql.Named("scene", sql.NullString{String: tc.scene, Valid: tc.scene != ""}), sql.Named("occasion", sql.NullString{String: tc.occasion, Valid: tc.occasion != ""}))
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			var got []source
			for rows.Next() {
				var item source
				if err := rows.Scan(&item.id, &item.startsAt, &item.location); err != nil {
					t.Fatal(err)
				}
				got = append(got, item)
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("voiceprint sources = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRetainedMatchIdentifiesContactWithoutPlayback(t *testing.T) {
	db := openQueryTestDatabase(t)
	ctx := t.Context()
	_, err := db.ExecContext(ctx, `
		CREATE TEMP TABLE speaker_voice_match (record_id TEXT, updated_at BIGINT, recording TEXT, speaker_label TEXT,
			status TEXT, failure_code TEXT, score REAL, second_score REAL, review_threshold REAL,
			candidate_threshold REAL, match_margin REAL, match_profile TEXT, source_segment TEXT, enrollment TEXT, contact TEXT);
		CREATE TEMP TABLE transcript_segment (record_id TEXT, recording TEXT, speaker_label TEXT, superseded BOOLEAN, start_ms BIGINT);
		CREATE TEMP TABLE recording (record_id TEXT, status TEXT);
		CREATE TEMP TABLE speaker_assignment (record_id TEXT, recording TEXT, contact TEXT, revision BIGINT);
		CREATE TEMP TABLE contact (record_id TEXT, name TEXT, status TEXT, voice_authorized_at BIGINT, voice_consent_epoch BIGINT);
		CREATE TEMP TABLE voiceprint_enrollment (record_id TEXT, recording TEXT, assignment TEXT, contact TEXT, status TEXT,
			assignment_revision BIGINT, consent_epoch BIGINT, retained_owner TEXT);
		INSERT INTO contact VALUES ('person', 'Contact', 'active', 1, 2);
		INSERT INTO voiceprint_enrollment VALUES ('saved', NULL, NULL, 'person', 'registered', 1, 2, 'owner'),
			('expired', NULL, NULL, 'person', 'registered', 1, 1, 'owner'),
			('live', 'source', 'label', 'person', 'registered', 1, 2, NULL);
		INSERT INTO recording VALUES ('source','succeeded');
		INSERT INTO speaker_assignment VALUES ('label','source','person',1);
		INSERT INTO speaker_voice_match (record_id, recording, speaker_label, enrollment, contact) VALUES
			('m1','target','speaker_0','saved','person'), ('m2','target','speaker_0','expired','person'),
			('m3','target','speaker_0','live','person');
	`)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := db.QueryContext(ctx, `SELECT match_id, COALESCE(contact_name, ''), COALESCE(enrollment, '') FROM (`+speakerVoiceMatchesSQL+`) ORDER BY match_id`,
		sql.Named("superseded", false), sql.Named("registered", "registered"), sql.Named("deleting_recording", "deleting"),
		sql.Named("active", "active"), sql.Named("authorization_start", 0), sql.Named("recording", "target"), sql.Named("speaker_labels", "speaker_0"))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got [][3]string
	for rows.Next() {
		var item [3]string
		if err := rows.Scan(&item[0], &item[1], &item[2]); err != nil {
			t.Fatal(err)
		}
		got = append(got, item)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if want := [][3]string{{"m1", "Contact", ""}, {"m2", "", ""}, {"m3", "Contact", "live"}}; !slices.Equal(got, want) {
		t.Fatalf("match metadata = %v, want %v", got, want)
	}
}
