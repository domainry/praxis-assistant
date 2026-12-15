SELECT m.record_id AS match_id,
       m.updated_at AS match_updated_at,
       m.speaker_label AS speaker_label,
       m.status AS match_status,
       m.failure_code AS match_failure,
       m.score AS score,
       m.second_score AS second_score,
       m.review_threshold AS review_threshold,
       m.candidate_threshold AS candidate_threshold,
       m.match_margin AS match_margin,
       m.match_profile AS match_profile,
       probe.record_id AS match_probe_segment,
       probe.start_ms AS match_probe_start_ms,
       c.name AS contact_name,
       CASE WHEN c.record_id IS NOT NULL AND source.record_id IS NOT NULL THEN e.record_id ELSE NULL END AS enrollment
FROM speaker_voice_match m
LEFT JOIN transcript_segment probe ON probe.record_id = m.source_segment AND probe.recording = m.recording
    AND probe.speaker_label = m.speaker_label AND probe.superseded = :superseded
LEFT JOIN voiceprint_enrollment e ON e.record_id = m.enrollment AND e.status = :registered
LEFT JOIN recording source ON source.record_id = e.recording AND source.status <> :deleting_recording
LEFT JOIN speaker_assignment a ON a.record_id = e.assignment AND a.revision = e.assignment_revision AND a.contact = e.contact
LEFT JOIN contact c ON c.record_id = m.contact AND c.status = :active AND c.voice_authorized_at > :authorization_start
    AND c.voice_consent_epoch = e.consent_epoch AND c.record_id = e.contact AND ((a.record_id IS NOT NULL AND source.record_id IS NOT NULL AND a.recording = source.record_id)
      OR (e.recording IS NULL AND e.assignment IS NULL AND e.retained_owner IS NOT NULL))
WHERE m.recording = :recording AND m.speaker_label IN (:speaker_labels)
ORDER BY m.speaker_label, m.record_id
