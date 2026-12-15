SELECT c.record_id AS id, c.name AS name
FROM recording r
JOIN voiceprint_enrollment e ON e.recording = r.record_id AND e.record_id = :enrollment
JOIN speaker_assignment owner ON owner.record_id = e.assignment
JOIN contact voice_owner ON voice_owner.record_id = e.contact
JOIN transcript_segment s ON s.recording = r.record_id
JOIN speaker_assignment a ON a.recording = r.record_id AND a.speaker_label = s.speaker_label
JOIN contact c ON c.record_id = a.contact AND c.status <> :deleting_contact
LEFT JOIN recording_occasion_range p
    ON p.record_id = e.occasion_range AND p.recording = r.record_id AND p.active = :active
WHERE r.record_id = :recording AND s.superseded = :superseded
  AND e.status = :registered AND owner.revision = e.assignment_revision
  AND owner.contact = e.contact AND voice_owner.status = :contact_status
  AND voice_owner.voice_authorized_at > :authorization_start AND voice_owner.voice_consent_epoch = e.consent_epoch
  AND ((e.occasion_range IS NULL AND NOT EXISTS (
        SELECT 1 FROM recording_occasion_range boundary
        WHERE boundary.recording = r.record_id AND boundary.active = :active
          AND ((boundary.start_ms < e.end_ms AND boundary.end_ms > e.start_ms)
            OR (boundary.end_ms <= e.start_ms AND s.end_ms <= boundary.end_ms)
            OR (boundary.start_ms >= e.end_ms AND s.start_ms >= boundary.start_ms))
      ))
    OR (p.start_ms <= e.start_ms AND p.end_ms >= e.end_ms
        AND p.start_ms < s.end_ms AND p.end_ms > s.start_ms))
GROUP BY c.record_id, c.name
ORDER BY c.name, c.record_id
