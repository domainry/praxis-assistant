SELECT s.record_id AS id,
       s.text AS evidence_text,
       s.start_ms AS start_ms,
       s.end_ms AS end_ms,
       s.speaker_label AS current_speaker,
       a.contact AS current_contact
FROM recording r
JOIN transcript_segment s ON s.recording = r.record_id
LEFT JOIN speaker_assignment a ON a.recording = r.record_id AND a.speaker_label = s.speaker_label
WHERE r.record_id = :recording AND s.superseded = :superseded AND s.record_id IN (:segments)
ORDER BY s.record_id
