SELECT r.status AS status,
       COUNT(r.id) AS recordings,
       COUNT(t.id) AS measured_transcripts,
       SUM(t.inference_ms) AS inference_ms_total
FROM recording AS r
LEFT JOIN transcript AS t ON t.recording = r.record_id
GROUP BY r.status
ORDER BY r.status
