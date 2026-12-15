package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// SourceScanStatus tracks K01 source indexing configuration and real scan outcomes.
type SourceScanStatus struct {
	SourceID      string `json:"source_id"`
	TenantID      string `json:"tenant_id"`
	Status        string `json:"status"` // idle | scanning | succeeded | failed
	ChunkSize     int    `json:"chunk_size"`
	ChunkOverlap  int    `json:"chunk_overlap"`
	ScannedCount  int    `json:"scanned_count"`
	LastError     string `json:"last_error,omitempty"`
	LastScannedAt int64  `json:"last_scanned_at_ms"`
}

// RemoteDocumentSnapshot represents a document + its authoritative ACL from Feishu or Filez (K02).
type RemoteDocumentSnapshot struct {
	ExternalDocID string   `json:"external_doc_id"`
	Title         string   `json:"title"`
	Content       string   `json:"content"`
	AllowedUsers  []string `json:"allowed_users"`
}

// RemoteSourceConnector fetches real documents and authoritative ACLs from Feishu/Filez/enterprise sources (K02).
type RemoteSourceConnector interface {
	FetchSnapshot(ctx context.Context, source KnowledgeSource) ([]RemoteDocumentSnapshot, error)
}

// HTTPRemoteSourceConnector pulls documents and ACLs from a configured connector endpoint (Feishu/Filez bridge).
type HTTPRemoteSourceConnector struct {
	Endpoint   string
	Token      string
	HTTPClient *http.Client
}

func (c *HTTPRemoteSourceConnector) FetchSnapshot(ctx context.Context, source KnowledgeSource) ([]RemoteDocumentSnapshot, error) {
	if c == nil || strings.TrimSpace(c.Endpoint) == "" {
		return nil, errors.New("remote source connector endpoint is not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.Endpoint, "/")+"/snapshot?source_id="+source.ID+"&source_kind="+source.Kind, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	client := c.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("remote source sync request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("remote source connector returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var payload struct {
		Documents  *[]RemoteDocumentSnapshot `json:"documents"`
		HasMore    bool                      `json:"has_more"`
		Incomplete bool                      `json:"incomplete"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 10<<20)).Decode(&payload); err != nil {
		return nil, fmt.Errorf("decode remote source snapshot: %w", err)
	}
	// K01: Reject missing/null documents array or incomplete pagination so existing documents are NEVER wiped!
	if payload.Documents == nil {
		return nil, errors.New("invalid remote source snapshot: missing or null documents field")
	}
	if payload.HasMore || payload.Incomplete {
		return nil, errors.New("incomplete remote source snapshot: partial pagination cannot be used for full reconciliation")
	}
	return *payload.Documents, nil
}

func (s *Store) ensureScanTable() error {
	_, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS knowledge_source_scans (
		source_id TEXT PRIMARY KEY,
		tenant_id TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'idle',
		chunk_size INTEGER NOT NULL DEFAULT 800,
		chunk_overlap INTEGER NOT NULL DEFAULT 120,
		scanned_count INTEGER NOT NULL DEFAULT 0,
		last_error TEXT NOT NULL DEFAULT '',
		last_scanned_at_ms INTEGER NOT NULL DEFAULT 0
	)`)
	return err
}

func (s *Store) GetSourceScanStatus(tenantID, sourceID string) (SourceScanStatus, error) {
	if err := s.ensureScanTable(); err != nil {
		return SourceScanStatus{}, err
	}
	var st SourceScanStatus
	err := s.db.QueryRow(`SELECT source_id, tenant_id, status, chunk_size, chunk_overlap, scanned_count, last_error, last_scanned_at_ms FROM knowledge_source_scans WHERE tenant_id = ? AND source_id = ?`,
		tenantID, sourceID).Scan(&st.SourceID, &st.TenantID, &st.Status, &st.ChunkSize, &st.ChunkOverlap, &st.ScannedCount, &st.LastError, &st.LastScannedAt)
	if err != nil {
		return SourceScanStatus{SourceID: sourceID, TenantID: tenantID, Status: "idle", ChunkSize: 800, ChunkOverlap: 120}, nil
	}
	return st, nil
}

// SyncRemoteSource executes a real K01+K02 sync: pulls documents + ACLs, upserts docs, grants active users,
// AND revokes any user removed from the upstream Feishu/Filez ACL, updating scan status with real counts or errors.
func (s *Store) SyncRemoteSource(ctx context.Context, tenantID, sourceID string, chunkSize, chunkOverlap int, connector RemoteSourceConnector) (SourceScanStatus, error) {
	if err := s.ensureScanTable(); err != nil {
		return SourceScanStatus{}, err
	}
	if chunkSize <= 0 {
		chunkSize = 800
	}
	if chunkOverlap < 0 || chunkOverlap >= chunkSize {
		chunkOverlap = 120
	}
	var src KnowledgeSource
	err := s.db.QueryRow(`SELECT id, tenant_id, space_id, kind, name, status, updated_at_ms FROM knowledge_sources WHERE id = ? AND tenant_id = ?`,
		sourceID, tenantID).Scan(&src.ID, &src.TenantID, &src.SpaceID, &src.Kind, &src.Name, &src.Status, &src.UpdatedAt)
	if err != nil {
		return SourceScanStatus{}, ErrNotFound
	}
	// K03: Personal spaces/sources MUST NOT accept enterprise remote sync!
	var spaceKind string
	_ = s.db.QueryRow(`SELECT kind FROM knowledge_spaces WHERE id = ? AND tenant_id = ?`, src.SpaceID, tenantID).Scan(&spaceKind)
	if src.Kind == SourceKindPersonal || spaceKind == SpaceKindPersonal {
		return SourceScanStatus{}, ErrForbidden
	}
	now := time.Now().UTC().UnixMilli()
	_, _ = s.db.Exec(`INSERT INTO knowledge_source_scans (source_id, tenant_id, status, chunk_size, chunk_overlap, scanned_count, last_error, last_scanned_at_ms)
		VALUES (?, ?, 'scanning', ?, ?, 0, '', ?)
		ON CONFLICT(source_id) DO UPDATE SET status='scanning', chunk_size=excluded.chunk_size, chunk_overlap=excluded.chunk_overlap, last_error='', last_scanned_at_ms=excluded.last_scanned_at_ms`,
		sourceID, tenantID, chunkSize, chunkOverlap, now)

	if connector == nil {
		errMsg := "remote source connector is not configured"
		_, _ = s.db.Exec(`UPDATE knowledge_source_scans SET status='failed', last_error=?, last_scanned_at_ms=? WHERE source_id=?`, errMsg, now, sourceID)
		st, _ := s.GetSourceScanStatus(tenantID, sourceID)
		return st, errors.New(errMsg)
	}

	docs, syncErr := connector.FetchSnapshot(ctx, src)
	if syncErr != nil {
		_, _ = s.db.Exec(`UPDATE knowledge_source_scans SET status='failed', last_error=?, last_scanned_at_ms=? WHERE source_id=?`, syncErr.Error(), now, sourceID)
		st, _ := s.GetSourceScanStatus(tenantID, sourceID)
		return st, syncErr
	}

	// K02: Atomically sync documents, per-document ACLs, AND remove documents absent from the full snapshot in ONE transaction!
	tx, err := s.db.Begin()
	if err != nil {
		_, _ = s.db.Exec(`UPDATE knowledge_source_scans SET status='failed', last_error=?, last_scanned_at_ms=? WHERE source_id=?`, err.Error(), now, sourceID)
		st, _ := s.GetSourceScanStatus(tenantID, sourceID)
		return st, err
	}
	defer func() { _ = tx.Rollback() }()

	seenDocIDs := make(map[string]struct{}, len(docs))
	for _, doc := range docs {
		var docID string
		var ver int64
		qErr := tx.QueryRow(`SELECT id, version FROM knowledge_documents WHERE tenant_id = ? AND source_id = ? AND external_doc_id = ?`,
			tenantID, sourceID, doc.ExternalDocID).Scan(&docID, &ver)
		if qErr != nil {
			docID = newID("kdoc")
			if _, err := tx.Exec(`
				INSERT INTO knowledge_documents (id, tenant_id, space_id, source_id, external_doc_id, title, content, archived, version, updated_at_ms)
				VALUES (?, ?, ?, ?, ?, ?, ?, 0, 1, ?)
			`, docID, tenantID, src.SpaceID, sourceID, doc.ExternalDocID, doc.Title, doc.Content, now); err != nil {
				_ = tx.Rollback()
				_, _ = s.db.Exec(`UPDATE knowledge_source_scans SET status='failed', last_error=?, last_scanned_at_ms=? WHERE source_id=?`, err.Error(), now, sourceID)
				st, _ := s.GetSourceScanStatus(tenantID, sourceID)
				return st, err
			}
		} else {
			if _, err := tx.Exec(`
				UPDATE knowledge_documents SET title = ?, content = ?, archived = 0, version = ?, updated_at_ms = ?
				WHERE id = ? AND tenant_id = ?
			`, doc.Title, doc.Content, ver+1, now, docID, tenantID); err != nil {
				_ = tx.Rollback()
				_, _ = s.db.Exec(`UPDATE knowledge_source_scans SET status='failed', last_error=?, last_scanned_at_ms=? WHERE source_id=?`, err.Error(), now, sourceID)
				st, _ := s.GetSourceScanStatus(tenantID, sourceID)
				return st, err
			}
		}
		seenDocIDs[docID] = struct{}{}

		// Replace per-document ACL atomically — ANY error rolls back the entire sync and fails!
		if _, err := tx.Exec(`DELETE FROM knowledge_document_permissions WHERE tenant_id = ? AND doc_id = ?`, tenantID, docID); err != nil {
			_ = tx.Rollback()
			_, _ = s.db.Exec(`UPDATE knowledge_source_scans SET status='failed', last_error=?, last_scanned_at_ms=? WHERE source_id=?`, err.Error(), now, sourceID)
			st, _ := s.GetSourceScanStatus(tenantID, sourceID)
			return st, err
		}
		// K02: Normalize allowed_users FIRST (trim & drop blanks) BEFORE deciding empty vs populated!
		cleanAllowed := make([]string, 0, len(doc.AllowedUsers))
		seenUser := make(map[string]struct{}, len(doc.AllowedUsers))
		for _, u := range doc.AllowedUsers {
			if trimmed := strings.TrimSpace(u); trimmed != "" {
				if _, dup := seenUser[trimmed]; !dup {
					seenUser[trimmed] = struct{}{}
					cleanAllowed = append(cleanAllowed, trimmed)
				}
			}
		}
		if len(cleanAllowed) == 0 {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO knowledge_document_permissions (tenant_id, doc_id, user_id, permission) VALUES (?, ?, '__acl_empty__', 'none')`,
				tenantID, docID); err != nil {
				_ = tx.Rollback()
				_, _ = s.db.Exec(`UPDATE knowledge_source_scans SET status='failed', last_error=?, last_scanned_at_ms=? WHERE source_id=?`, err.Error(), now, sourceID)
				st, _ := s.GetSourceScanStatus(tenantID, sourceID)
				return st, err
			}
		} else {
			for _, trimmed := range cleanAllowed {
				if _, err := tx.Exec(`INSERT OR IGNORE INTO knowledge_document_permissions (tenant_id, doc_id, user_id, permission) VALUES (?, ?, ?, 'read')`,
					tenantID, docID, trimmed); err != nil {
					_ = tx.Rollback()
					_, _ = s.db.Exec(`UPDATE knowledge_source_scans SET status='failed', last_error=?, last_scanned_at_ms=? WHERE source_id=?`, err.Error(), now, sourceID)
					st, _ := s.GetSourceScanStatus(tenantID, sourceID)
					return st, err
				}
			}
		}
	}

	// Remove documents that disappeared from this full upstream snapshot (along with their ACLs)
	rows, err := tx.Query(`SELECT id FROM knowledge_documents WHERE tenant_id = ? AND source_id = ?`, tenantID, sourceID)
	if err != nil {
		_ = tx.Rollback()
		_, _ = s.db.Exec(`UPDATE knowledge_source_scans SET status='failed', last_error=?, last_scanned_at_ms=? WHERE source_id=?`, err.Error(), now, sourceID)
		st, _ := s.GetSourceScanStatus(tenantID, sourceID)
		return st, err
	}
	var staleDocIDs []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			if _, ok := seenDocIDs[id]; !ok {
				staleDocIDs = append(staleDocIDs, id)
			}
		}
	}
	_ = rows.Close()
	for _, staleID := range staleDocIDs {
		if _, err := tx.Exec(`DELETE FROM knowledge_document_permissions WHERE tenant_id = ? AND doc_id = ?`, tenantID, staleID); err != nil {
			_ = tx.Rollback()
			_, _ = s.db.Exec(`UPDATE knowledge_source_scans SET status='failed', last_error=?, last_scanned_at_ms=? WHERE source_id=?`, err.Error(), now, sourceID)
			st, _ := s.GetSourceScanStatus(tenantID, sourceID)
			return st, err
		}
		if _, err := tx.Exec(`DELETE FROM knowledge_documents WHERE tenant_id = ? AND id = ?`, tenantID, staleID); err != nil {
			_ = tx.Rollback()
			_, _ = s.db.Exec(`UPDATE knowledge_source_scans SET status='failed', last_error=?, last_scanned_at_ms=? WHERE source_id=?`, err.Error(), now, sourceID)
			st, _ := s.GetSourceScanStatus(tenantID, sourceID)
			return st, err
		}
	}

	if err := tx.Commit(); err != nil {
		_, _ = s.db.Exec(`UPDATE knowledge_source_scans SET status='failed', last_error=?, last_scanned_at_ms=? WHERE source_id=?`, err.Error(), now, sourceID)
		st, _ := s.GetSourceScanStatus(tenantID, sourceID)
		return st, err
	}

	doneAt := time.Now().UTC().UnixMilli()
	_, _ = s.db.Exec(`UPDATE knowledge_source_scans SET status='succeeded', scanned_count=?, last_error='', last_scanned_at_ms=? WHERE source_id=?`,
		len(docs), doneAt, sourceID)
	return s.GetSourceScanStatus(tenantID, sourceID)
}
