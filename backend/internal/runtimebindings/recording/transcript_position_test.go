package recording

import (
	"context"
	"database/sql"
	"testing"
)

func TestTranscriptPositionUsesTheVisibleTranscriptOrder(t *testing.T) {
	db := openQueryTestDatabase(t)

	ctx := context.Background()
	_, err := db.ExecContext(ctx, `
		CREATE TEMP TABLE recording (record_id TEXT);
		CREATE TEMP TABLE transcript_segment (record_id TEXT, recording TEXT, start_ms BIGINT, end_ms BIGINT, superseded BOOLEAN);
		INSERT INTO recording VALUES ('recording'), ('other');
		WITH RECURSIVE n(value) AS (SELECT 1 UNION ALL SELECT value+1 FROM n WHERE value < 99)
		INSERT INTO transcript_segment SELECT 'segment-' || value, 'recording', 10*value, 10*value+5, FALSE FROM n;
		INSERT INTO transcript_segment VALUES
			('original', 'recording', 1000, 1500, TRUE),
			('shared-a', 'recording', 1000, 1500, FALSE),
			('shared-b', 'recording', 1000, 1500, FALSE),
			('shared-c', 'recording', 1000, 1600, FALSE),
			('later', 'recording', 1800, 2500, FALSE),
			('foreign', 'other', 150, 500, FALSE);
	`)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		segment any
		atMS    int64
		want    int
	}{
		{"before first", nil, 0, 0},
		{"first tied segment at end of page", "shared-a", 1000, 100},
		{"second tied segment starts next page", "shared-b", 1000, 101},
		{"same start, longer end", "shared-c", 1000, 102},
		{"by time", nil, 1000, 102},
		{"superseded segment uses time", "original", 1000, 102},
		{"other recording uses time", "foreign", 1000, 102},
		{"after last", nil, 3000, 103},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var count int
			err := db.QueryRowContext(ctx, transcriptPositionSQL,
				sql.Named("recording", "recording"), sql.Named("segment", tc.segment),
				sql.Named("start_ms", tc.atMS), sql.Named("superseded", false)).Scan(&count)
			if err != nil {
				t.Fatal(err)
			}
			if count != tc.want {
				t.Fatalf("visible position = %d, want %d", count, tc.want)
			}
		})
	}
}

func TestTranscriptSourceSelectsTheActiveUtteranceBeforeCountingItsPage(t *testing.T) {
	db := openQueryTestDatabase(t)

	ctx := t.Context()
	_, err := db.ExecContext(ctx, `
		CREATE TEMP TABLE recording (record_id TEXT);
		CREATE TEMP TABLE transcript_segment (
			record_id TEXT, recording TEXT, start_ms BIGINT, end_ms BIGINT, superseded BOOLEAN, speaker_label TEXT
		);
		CREATE TEMP TABLE transcript_segment_origin (record_id TEXT, recording TEXT, segment TEXT, source_segment TEXT);
		INSERT INTO recording VALUES ('recording'), ('other');
		WITH RECURSIVE n(value) AS (SELECT 1 UNION ALL SELECT value+1 FROM n WHERE value < 99)
		INSERT INTO transcript_segment SELECT 'earlier-' || value, 'recording', 10*value, 10*value+5, FALSE, '0' FROM n;
		INSERT INTO transcript_segment VALUES
			('original', 'recording', 1000, 1800, TRUE, '0'),
			('former-child', 'recording', 1100, 1800, TRUE, '0'),
			('current-source', 'recording', 1000, 1800, FALSE, '0'),
			('short-overlap', 'recording', 1100, 1150, FALSE, '1'),
			('active-overlap', 'recording', 1200, 1300, FALSE, '1'),
			('next-utterance', 'recording', 1800, 2200, FALSE, '0'),
			('foreign', 'other', 1200, 1700, FALSE, '0');
		INSERT INTO transcript_segment_origin VALUES
			('edge', 'recording', 'current-source', 'original'),
			('foreign-edge', 'other', 'foreign', 'original');
	`)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name     string
		segment  any
		atMS     int64
		want     string
		position int
	}{
		{"confirmed visible segment takes priority", "short-overlap", 1250, "short-overlap", 101},
		{"edited source selected even when a different speaker overlaps", "original", 1250, "current-source", 100},
		{"prefer the old speaker when an edit has no surviving descendant", "former-child", 1250, "current-source", 100},
		{"skip a short segment that ended before the time", nil, 1170, "current-source", 100},
		{"latest active start when the source is unknown", "missing", 1250, "active-overlap", 102},
		{"foreign segment does not affect selection", "foreign", 1250, "active-overlap", 102},
		{"sample time exactly at the end of an utterance", "original", 1800, "next-utterance", 103},
		{"between utterances use closest preceding start", nil, 998, "earlier-99", 99},
		{"before the first utterance", nil, 0, "", 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var id string
			var rank int
			err := db.QueryRowContext(ctx, transcriptSourceSQL+" LIMIT 1",
				sql.Named("recording", "recording"), sql.Named("segment", tc.segment),
				sql.Named("start_ms", tc.atMS), sql.Named("superseded", false)).Scan(&id, &rank)
			if tc.want == "" {
				if err != sql.ErrNoRows {
					t.Fatalf("expected no source, got %q (%v)", id, err)
				}
				return
			}
			if err != nil || id != tc.want {
				t.Fatalf("source = %q (%v), want %q", id, err, tc.want)
			}
			var position int
			err = db.QueryRowContext(ctx, transcriptPositionSQL,
				sql.Named("recording", "recording"), sql.Named("segment", id),
				sql.Named("start_ms", tc.atMS), sql.Named("superseded", false)).Scan(&position)
			if err != nil || position != tc.position {
				t.Fatalf("position = %d (%v), want %d", position, err, tc.position)
			}
		})
	}
}

func TestTranscriptSuccessorKeepsAnEditedSourceOnItsOwnPage(t *testing.T) {
	db := openQueryTestDatabase(t)

	ctx := t.Context()
	_, err := db.ExecContext(ctx, `
		CREATE TEMP TABLE recording (record_id TEXT);
		CREATE TEMP TABLE transcript_segment (
			record_id TEXT, recording TEXT, start_ms BIGINT, end_ms BIGINT, superseded BOOLEAN, speaker_label TEXT
		);
		CREATE TEMP TABLE transcript_segment_origin (record_id TEXT, recording TEXT, segment TEXT, source_segment TEXT);
		INSERT INTO recording VALUES ('recording'), ('other');
		WITH RECURSIVE n(value) AS (SELECT 1 UNION ALL SELECT value+1 FROM n WHERE value < 99)
		INSERT INTO transcript_segment SELECT 'earlier-' || value, 'recording', 10*value, 10*value+5, FALSE, '0' FROM n;
		INSERT INTO transcript_segment VALUES
			('original', 'recording', 1000, 1900, TRUE, '0'),
			('first-left', 'recording', 1000, 1600, TRUE, '0'),
			('first-right', 'recording', 1600, 1900, FALSE, '0'),
			('second-left', 'recording', 1000, 1300, FALSE, '1'),
			('second-right', 'recording', 1300, 1600, FALSE, '0'),
			('unrelated-overlap', 'recording', 1000, 1500, FALSE, '0'),
			('a-foreign', 'other', 1000, 1500, FALSE, '0');
		INSERT INTO transcript_segment_origin VALUES
			('first-left-edge', 'recording', 'first-left', 'original'),
			('first-right-edge', 'recording', 'first-right', 'original'),
			('second-left-edge', 'recording', 'second-left', 'first-left'),
			('second-right-edge', 'recording', 'second-right', 'first-left'),
			('foreign-output-edge', 'recording', 'a-foreign', 'first-left');
	`)
	if err != nil {
		t.Fatal(err)
	}
	position := func(id string) int {
		t.Helper()
		var visiblePosition int
		err := db.QueryRowContext(ctx, transcriptPositionSQL, sql.Named("recording", "recording"),
			sql.Named("segment", id), sql.Named("start_ms", 1000), sql.Named("superseded", false)).Scan(&visiblePosition)
		if err != nil {
			t.Fatal(err)
		}
		return visiblePosition
	}
	var fallback string
	var rank int
	err = db.QueryRowContext(ctx, transcriptSourceSQL+" LIMIT 1", sql.Named("recording", "recording"),
		sql.Named("segment", "original"), sql.Named("start_ms", 1000), sql.Named("superseded", false)).Scan(&fallback, &rank)
	if err != nil || fallback != "unrelated-overlap" || position(fallback) != 101 {
		t.Fatalf("fallback = %q (%v), want unrelated overlap on page 2", fallback, err)
	}
	steps := []struct {
		source     string
		atMS       int
		want       string
		superseded bool
	}{
		{"original", 1000, "first-left", true},
		{"first-left", 1000, "second-left", false},
		{"first-left", 1300, "second-right", false},
		{"original", 1600, "first-right", false},
		{"original", 1900, "", false},
		{"a-foreign", 1000, "", false},
	}
	for _, step := range steps {
		var id string
		var superseded bool
		err := db.QueryRowContext(ctx, transcriptSuccessorSQL, sql.Named("recording", "recording"),
			sql.Named("segment", step.source), sql.Named("start_ms", step.atMS)).Scan(&id, &superseded)
		if step.want == "" && err == sql.ErrNoRows {
			continue
		}
		if err != nil || id != step.want || superseded != step.superseded {
			t.Fatalf("successor(%q, %d) = (%q, %t, %v), want (%q, %t)",
				step.source, step.atMS, id, superseded, err, step.want, step.superseded)
		}
	}
	if got := position("second-left"); got != 100 {
		t.Fatalf("descendant position = %d, want 100 on page 1", got)
	}
}
