SELECT c.record_id AS id, c.name AS name
FROM recording r
JOIN transcript_segment s ON s.recording = r.record_id
JOIN speaker_assignment a ON a.recording = r.record_id AND a.speaker_label = s.speaker_label
JOIN contact c ON c.record_id = a.contact
WHERE r.record_id = :recording AND s.superseded = :superseded AND c.status = :contact_status
  AND (COALESCE(:keyword, NULL) IS NULL OR CONTAINS(c.name, :keyword))
GROUP BY c.record_id, c.name
ORDER BY c.name, c.record_id
