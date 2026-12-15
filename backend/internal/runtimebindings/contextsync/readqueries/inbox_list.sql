SELECT
  c.record_id AS id,
  c.source AS source_id,
  s.name AS source_name,
  c.idempotency_key AS idempotency_key,
  c.title AS title,
  c.summary AS summary,
  c.kind AS kind,
  c.topic AS topic,
  c.priority AS priority,
  c.status AS status,
  c.linked_todo AS linked_todo_id,
  c.expires_at AS expires_at,
  c.synced_at AS synced_at,
  c.created_at AS created_at,
  c.updated_at AS updated_at
FROM context_item c
JOIN context_source s ON c.source = s.record_id
WHERE (:status IS NULL OR c.status = :status)
  AND (:source_id IS NULL OR c.source = :source_id)
  AND (:kind IS NULL OR c.kind = :kind)
  AND (:search IS NULL OR CONTAINS(c.title, :search) OR CONTAINS(c.summary, :search) OR CONTAINS(c.topic, :search))
ORDER BY c.synced_at DESC, c.record_id DESC
