SELECT c.record_id AS id, c.name AS name, p.source AS source
FROM occasion_participant p
JOIN contact c ON c.record_id = p.contact AND c.status <> :deleting_contact
WHERE p.occasion = :occasion AND p.active = :active
ORDER BY p.record_id
