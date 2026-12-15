SELECT s.record_id AS id,
       s.start_ms AS start_ms,
       s.end_ms AS end_ms,
       s.text AS text,
       s.model_text AS model_text,
       s.speaker_label AS speaker_label,
       s.model_speaker_label AS model_speaker_label,
       s.derived AS derived
FROM transcript_segment_origin o
JOIN transcript_segment s ON s.record_id = o.source_segment
WHERE o.recording = :recording AND o.segment = :segment
ORDER BY s.start_ms, s.end_ms, s.record_id
