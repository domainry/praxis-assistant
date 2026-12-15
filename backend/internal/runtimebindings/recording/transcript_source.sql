SELECT s.record_id AS id,
       CASE
         WHEN s.record_id = :segment THEN 0
         WHEN s.end_ms <= :start_ms THEN 4
         WHEN edge.record_id IS NOT NULL THEN 1
         WHEN original.speaker_label = s.speaker_label THEN 2
         ELSE 3
       END AS source_rank
FROM recording r
JOIN transcript_segment s ON s.recording = r.record_id
LEFT JOIN transcript_segment original ON original.recording = r.record_id AND original.record_id = :segment
LEFT JOIN transcript_segment_origin edge ON edge.recording = r.record_id
    AND edge.segment = s.record_id AND edge.source_segment = :segment
WHERE r.record_id = :recording AND s.superseded = :superseded
    AND (s.record_id = :segment OR s.start_ms <= :start_ms)
ORDER BY source_rank, s.start_ms DESC, s.end_ms DESC, s.record_id DESC
