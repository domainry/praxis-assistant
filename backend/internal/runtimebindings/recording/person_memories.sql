SELECT m.record_id AS id,
       m.content AS content,
       m.status AS status,
       m.revision AS revision,
       m.confirmed_at AS confirmed_at,
       c.status AS contact_status,
       e.segment AS segment,
       e.start_ms AS start_ms,
       e.end_ms AS end_ms,
       e.source_text_sha256 AS source_text_sha256,
       r.record_id AS recording_id,
       r.title AS recording_title,
       r.recorded_at AS recorded_at,
       CASE WHEN MAX(CASE WHEN p.start_ms <= e.start_ms THEN 1 ELSE 0 END) = 1
            THEN MAX(CASE WHEN p.start_ms <= e.start_ms THEN o.title END)
            ELSE MAX(o.title) END AS occasion_title,
       CASE WHEN MAX(CASE WHEN p.start_ms <= e.start_ms THEN 1 ELSE 0 END) = 1
            THEN MAX(CASE WHEN p.start_ms <= e.start_ms THEN o.starts_at END)
            ELSE MAX(o.starts_at) END AS occasion_starts_at,
       CASE WHEN MAX(CASE WHEN p.start_ms <= e.start_ms THEN 1 ELSE 0 END) = 1
            THEN MAX(CASE WHEN p.start_ms <= e.start_ms THEN o.location END)
            ELSE MAX(o.location) END AS occasion_location,
       CASE WHEN MAX(CASE WHEN p.start_ms <= e.start_ms THEN 1 ELSE 0 END) = 1
            THEN MAX(CASE WHEN p.start_ms <= e.start_ms THEN sc.name END)
            ELSE MAX(sc.name) END AS scene_name,
       MAX(CASE WHEN p.start_ms > e.start_ms OR p.end_ms < e.end_ms THEN 1 ELSE 0 END) AS crosses_occasion_range,
       CASE WHEN a.contact = m.contact AND s.speaker_label = a.speaker_label
                 AND s.superseded = :superseded AND s.start_ms = e.start_ms AND s.end_ms = e.end_ms
            THEN s.text ELSE NULL END AS evidence_text
FROM person_memory m
JOIN contact c ON c.record_id = m.contact AND c.status <> :deleting_contact
JOIN memory_evidence e ON e.memory = m.record_id
JOIN recording r ON r.record_id = e.recording
LEFT JOIN transcript_segment s ON s.record_id = e.segment AND s.recording = r.record_id
LEFT JOIN speaker_assignment a ON a.record_id = e.assignment AND a.recording = r.record_id
LEFT JOIN recording_occasion_range p ON p.recording = r.record_id AND p.active = :active
    AND p.start_ms < e.end_ms AND p.end_ms > e.start_ms
LEFT JOIN occasion o ON (o.record_id = p.occasion AND p.start_ms <= e.start_ms)
    OR (o.record_id = r.occasion AND (p.record_id IS NULL OR p.start_ms > e.start_ms))
LEFT JOIN scene sc ON sc.record_id = o.scene
WHERE m.contact = :contact AND m.status <> :removed AND r.status <> :deleting_recording
  AND (COALESCE(:keyword, NULL) IS NULL OR CONTAINS(m.content, :keyword))
GROUP BY m.record_id, m.content, m.status, m.revision, m.confirmed_at, m.contact, c.status,
         e.segment, e.start_ms, e.end_ms, e.source_text_sha256, r.record_id, r.title, r.recorded_at,
         a.contact, a.speaker_label, s.speaker_label, s.superseded, s.start_ms, s.end_ms, s.text
ORDER BY m.confirmed_at DESC, m.record_id
