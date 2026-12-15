(
    speech_range.occasion = {{occasion}}
    OR (r.occasion = {{occasion}} AND (
        NOT EXISTS (
            SELECT 1 FROM recording_occasion_range covering_start
            WHERE covering_start.recording = r.record_id AND covering_start.active = :active
              AND covering_start.start_ms <= s.start_ms AND covering_start.end_ms > s.start_ms
        )
        OR (speech_range.end_ms < s.end_ms AND NOT EXISTS (
            SELECT 1 FROM recording_occasion_range following
            WHERE following.recording = r.record_id AND following.active = :active
              AND following.start_ms = speech_range.end_ms
        ))
    ))
)
