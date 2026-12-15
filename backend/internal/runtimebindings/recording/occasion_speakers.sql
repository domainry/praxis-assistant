SELECT c.record_id AS id, c.name AS name
FROM recording r
JOIN transcript_segment s ON s.recording = r.record_id
JOIN speaker_assignment a ON a.recording = r.record_id AND a.speaker_label = s.speaker_label
JOIN contact c ON c.record_id = a.contact AND c.status <> :deleting_contact
LEFT JOIN recording_occasion_range speech_range
    ON speech_range.recording = r.record_id AND speech_range.active = :active
    AND speech_range.start_ms < s.end_ms AND speech_range.end_ms > s.start_ms
WHERE s.superseded = :superseded AND r.status <> :deleting_recording
  AND {{speech_overlaps_occasion}}
GROUP BY c.record_id, c.name
ORDER BY c.name, c.record_id
