SELECT s.record_id AS id,
       s.superseded AS superseded
FROM recording r
JOIN transcript_segment_origin edge ON edge.recording = r.record_id
JOIN transcript_segment original ON original.record_id = edge.source_segment AND original.recording = r.record_id
JOIN transcript_segment s ON s.record_id = edge.segment AND s.recording = r.record_id
WHERE r.record_id = :recording AND original.record_id = :segment
    AND s.start_ms <= :start_ms AND s.end_ms > :start_ms
ORDER BY s.record_id
