SELECT m.record_id AS id,
       m.kind AS kind,
       m.text AS text,
       m.status AS status,
       m.draft_origin AS draft_origin,
       m.draft_model AS draft_model,
       m.generation_attempt AS generation_attempt,
       m.revision AS revision,
       m.segment AS segment,
       m.start_ms AS start_ms,
       m.end_ms AS end_ms,
       m.source_text_sha256 AS source_text_sha256,
       m.source_speaker AS source_speaker,
       m.source_contact AS source_contact,
       m.source_fragments AS source_fragments,
       CASE WHEN s.superseded = :superseded THEN s.text ELSE NULL END AS evidence_text,
       s.speaker_label AS current_speaker,
       a.contact AS current_contact
FROM recording_summary m
JOIN recording r ON r.record_id = m.recording
LEFT JOIN transcript_segment s ON s.record_id = m.segment AND s.recording = r.record_id
LEFT JOIN speaker_assignment a ON a.recording = r.record_id AND a.speaker_label = s.speaker_label
WHERE r.record_id = :recording AND m.status <> :removed
ORDER BY m.start_ms, m.record_id
