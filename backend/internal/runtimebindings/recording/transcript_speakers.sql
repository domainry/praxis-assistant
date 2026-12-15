SELECT s.speaker_label AS id,
       MIN(s.start_ms) AS start_ms,
       c.name AS contact_name
FROM recording r
JOIN transcript_segment s ON s.recording = r.record_id
LEFT JOIN speaker_assignment a ON a.recording = r.record_id AND a.speaker_label = s.speaker_label
LEFT JOIN contact c ON c.record_id = a.contact AND c.status <> :deleting_contact
WHERE r.record_id = :recording AND s.speaker_label IS NOT NULL AND s.superseded = :superseded
GROUP BY s.speaker_label, c.name
ORDER BY start_ms, id
