SELECT COUNT(DISTINCT s.record_id) AS visible_count
FROM recording r
JOIN transcript_segment s ON s.recording = r.record_id
LEFT JOIN transcript_segment target ON target.recording = r.record_id
    AND target.record_id = :segment AND target.superseded = :superseded
WHERE r.record_id = :recording AND s.superseded = :superseded
  AND (
    (target.record_id IS NULL AND s.start_ms <= :start_ms)
    OR (target.record_id IS NOT NULL AND (
      s.start_ms < target.start_ms
      OR (s.start_ms = target.start_ms AND s.end_ms < target.end_ms)
      OR (s.start_ms = target.start_ms AND s.end_ms = target.end_ms AND s.record_id <= target.record_id)
    ))
  )
