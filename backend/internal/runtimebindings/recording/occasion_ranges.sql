SELECT p.record_id AS id,
       o.record_id AS occasion_id,
       o.title AS title,
       c.name AS scene_name,
       p.start_ms AS start_ms,
       p.end_ms AS end_ms
FROM recording_occasion_range p
JOIN occasion o ON o.record_id = p.occasion
JOIN scene c ON c.record_id = o.scene
WHERE p.recording = :recording AND p.active = :active
ORDER BY p.start_ms, p.record_id
