SELECT
  t.status AS status,
  COUNT(t.id) AS todo_count
FROM todo_item t
GROUP BY t.status
ORDER BY status
LIMIT 20
