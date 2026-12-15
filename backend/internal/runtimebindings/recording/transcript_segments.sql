SELECT s.record_id AS id,
       s.start_ms AS start_ms,
       s.end_ms AS end_ms,
       s.text AS text,
       s.model_text AS model_text,
       s.speaker_label AS speaker_label,
       s.model_speaker_label AS model_speaker_label,
       s.derived AS derived,
       a.revision AS assignment_revision,
       c.record_id AS contact,
       c.name AS contact_name,
       c.status AS contact_status,
       CASE WHEN :show_voice_enrollment AND c.status = :contact_status THEN
           CASE WHEN c.voice_authorized_at > :authorization_start THEN e.status ELSE :needs_consent END
       END AS voice_enrollment_status,
       e.failure_code AS voice_enrollment_failure,
       e.source_segment AS voice_source_segment,
       e.start_ms AS voice_source_start_ms,
       CASE WHEN e.status = :registered THEN e.end_ms END AS voice_source_end_ms,
       CASE WHEN e.status = :registered THEN e.record_id END AS enrollment,
       vo.title AS occasion_title,
       vo.starts_at AS occasion_starts_at,
       vo.location AS occasion_location,
       vs.name AS scene_name
FROM recording r
JOIN transcript_segment s ON s.recording = r.record_id
LEFT JOIN speaker_assignment a ON a.recording = r.record_id AND a.speaker_label = s.speaker_label
LEFT JOIN contact c ON c.record_id = a.contact AND c.status <> :deleting_contact
LEFT JOIN voiceprint_enrollment e ON :show_voice_enrollment AND e.recording = r.record_id
    AND e.assignment = a.record_id AND e.assignment_revision = a.revision
    AND e.contact = c.record_id AND e.consent_epoch = c.voice_consent_epoch
    AND c.status = :contact_status AND c.voice_authorized_at > :authorization_start
LEFT JOIN recording_occasion_range vr ON vr.record_id = e.occasion_range AND vr.recording = r.record_id
    AND (vr.active = :active OR e.status <> :registered)
LEFT JOIN occasion vo ON vo.record_id = vr.occasion
    OR (vo.record_id = r.occasion AND e.occasion_range IS NULL AND e.status = :registered)
    OR (vo.record_id = e.confirmation_default_occasion AND e.occasion_range IS NULL AND e.status <> :registered)
LEFT JOIN scene vs ON vs.record_id = vo.scene
WHERE r.record_id = :recording AND s.superseded = :superseded
  AND (COALESCE(:keyword, NULL) IS NULL OR CONTAINS(s.text, :keyword))
ORDER BY s.start_ms, s.end_ms, s.record_id
