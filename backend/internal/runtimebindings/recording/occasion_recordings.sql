SELECT r.record_id AS id,
       r.title AS title,
       r.source AS source,
       r.status AS status,
       r.duration_ms AS duration_ms,
       r.saved_at AS saved_at,
       r.recorded_at AS recorded_at,
       r.occasion AS occasion
FROM recording r
LEFT JOIN recording_occasion_range first_range
    ON first_range.recording = r.record_id AND first_range.active = :active
    AND first_range.start_ms = 0 AND r.occasion = :occasion
LEFT JOIN recording_occasion_range ending
    ON ending.recording = r.record_id AND ending.active = :active
    AND ending.end_ms < r.duration_ms AND r.occasion = :occasion
WHERE (r.occasion = :occasion AND (
        first_range.record_id IS NULL OR (ending.record_id IS NOT NULL AND NOT EXISTS (
            SELECT 1 FROM recording_occasion_range following
            WHERE following.recording = r.record_id AND following.active = :active
              AND following.start_ms = ending.end_ms
        ))
   ))
   OR EXISTS (
        SELECT 1 FROM recording_occasion_range p
        WHERE p.recording = r.record_id AND p.active = :active AND p.occasion = :occasion
   )
GROUP BY r.record_id, r.title, r.source, r.status, r.duration_ms, r.saved_at, r.recorded_at, r.occasion
ORDER BY r.saved_at DESC, r.record_id
