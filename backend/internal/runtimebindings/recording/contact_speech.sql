SELECT s.record_id AS id,
       r.record_id AS recording_id,
       r.title AS title,
       MAX(CASE
         WHEN starting.record_id IS NULL THEN d.title
         ELSE o.title
       END) AS occasion_title,
       MAX(CASE
         WHEN p.start_ms > s.start_ms OR p.end_ms < s.end_ms THEN 1
         ELSE 0
       END) AS crosses_occasion_range,
       s.start_ms AS start_ms,
       s.text AS text
FROM recording r
JOIN speaker_assignment a ON a.recording = r.record_id
JOIN contact c ON c.record_id = a.contact AND c.status <> :deleting_contact
JOIN transcript_segment s ON s.recording = r.record_id AND s.speaker_label = a.speaker_label
LEFT JOIN recording_occasion_range p
    ON p.recording = r.record_id AND p.active = :active
    AND p.start_ms < s.end_ms AND p.end_ms > s.start_ms
LEFT JOIN recording_occasion_range starting
    ON starting.recording = r.record_id AND starting.active = :active
    AND starting.start_ms <= s.start_ms AND starting.end_ms > s.start_ms
LEFT JOIN occasion o ON o.record_id = starting.occasion
LEFT JOIN occasion d ON d.record_id = r.occasion
WHERE a.contact = :contact AND s.superseded = :superseded AND r.status <> :deleting_recording
GROUP BY s.record_id, r.record_id, r.title, r.saved_at, s.start_ms, s.end_ms, s.text
ORDER BY r.saved_at DESC, r.record_id, s.start_ms, s.end_ms, s.record_id
