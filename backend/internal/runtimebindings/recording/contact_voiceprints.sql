SELECT e.record_id AS id,
       c.record_id AS contact,
       c.name AS contact_name,
       r.record_id AS recording_id,
       r.title AS recording_title,
       r.source AS recording_source,
       r.recorded_at AS recorded_at,
       o.title AS occasion_title,
       o.starts_at AS occasion_starts_at,
       o.location AS occasion_location,
       s.name AS scene_name,
       e.start_ms AS start_ms,
       e.end_ms AS end_ms,
       e.source_segment AS source_segment,
       e.status AS status,
       e.failure_code AS failure_code,
       e.speaker_model_revision AS speaker_model_revision
FROM voiceprint_enrollment e
LEFT JOIN recording r ON r.record_id = e.recording
LEFT JOIN speaker_assignment a ON a.record_id = e.assignment
JOIN contact c ON c.record_id = e.contact
LEFT JOIN recording_occasion_range p ON p.record_id = e.occasion_range AND (p.active = :active OR e.status <> :registered)
LEFT JOIN occasion o ON o.record_id = p.occasion
    OR (o.record_id = r.occasion AND e.occasion_range IS NULL AND e.status = :registered)
    OR (o.record_id = e.confirmation_default_occasion AND e.occasion_range IS NULL AND e.status <> :registered)
LEFT JOIN scene s ON s.record_id = o.scene
WHERE c.voice_authorized_at > :authorization_start
  AND c.status = :status
  AND e.consent_epoch = c.voice_consent_epoch
  AND ((r.status <> :deleting_recording AND e.assignment_revision = a.revision AND a.contact = e.contact AND a.recording = r.record_id)
    OR (e.status = :registered AND e.recording IS NULL AND e.assignment IS NULL AND e.retained_owner IS NOT NULL))
  AND (COALESCE(:contact, NULL) IS NULL OR e.contact = :contact)
  AND (COALESCE(:enrollment, NULL) IS NULL OR e.record_id = :enrollment)
  AND (COALESCE(:enrollment_status, NULL) IS NULL OR e.status = :enrollment_status)
  AND (COALESCE(:scene, NULL) IS NULL OR o.scene = :scene)
  AND (COALESCE(:occasion, NULL) IS NULL OR o.record_id = :occasion)
ORDER BY r.saved_at DESC, e.record_id
