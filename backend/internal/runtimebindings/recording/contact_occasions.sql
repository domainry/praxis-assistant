SELECT o.record_id AS id, o.title AS title, o.scene AS scene,
       o.starts_at AS starts_at, o.ends_at AS ends_at, o.location AS location, o.notes AS notes
FROM contact c
LEFT JOIN occasion_participant p ON p.contact = c.record_id AND p.active = :active
LEFT JOIN speaker_assignment a ON a.contact = c.record_id
LEFT JOIN recording r ON r.record_id = a.recording AND r.status <> :deleting_recording
LEFT JOIN transcript_segment s
    ON s.recording = r.record_id AND s.speaker_label = a.speaker_label AND s.superseded = :superseded
LEFT JOIN recording_occasion_range speech_range
    ON speech_range.recording = r.record_id AND speech_range.active = :active
    AND speech_range.start_ms < s.end_ms AND speech_range.end_ms > s.start_ms
JOIN occasion o ON o.record_id = p.occasion OR o.record_id = speech_range.occasion OR o.record_id = r.occasion
WHERE c.record_id = :contact AND c.status <> :deleting_contact
  AND (o.record_id = p.occasion OR (s.start_ms IS NOT NULL AND {{speech_overlaps_occasion}}))
GROUP BY o.record_id, o.title, o.scene, o.starts_at, o.ends_at, o.location, o.notes
ORDER BY o.starts_at DESC, o.record_id
