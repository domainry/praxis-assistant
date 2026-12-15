package knowledge

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var (
	ErrForbidden          = errors.New("knowledge access forbidden")
	ErrUnauthenticated    = errors.New("push credential invalid or revoked")
	ErrConflict           = errors.New("resource conflict or duplicate claim")
	ErrNotFound           = errors.New("knowledge resource not found")
	ErrInvalid            = errors.New("invalid knowledge request")
)

const (
	SpaceKindEnterprise = "enterprise"
	SpaceKindPersonal   = "personal"

	SourceKindFeishu   = "feishu"
	SourceKindFilez    = "filez"
	SourceKindAPIPush  = "api_push"
	SourceKindPersonal = "personal"

	PermRead  = "read"
	PermWrite = "write"
)

type KnowledgeSpace struct {
	ID             string `json:"id"`
	TenantID       string `json:"tenant_id"`
	Kind           string `json:"kind"` // enterprise | personal
	OwnerUserID    string `json:"owner_user_id,omitempty"`
	Name           string `json:"name"`
	RuntimeBinding string `json:"runtime_binding,omitempty"`
	IndexMode      string `json:"index_mode"` // hybrid | bm25 | vector
	Status         string `json:"status"`     // active | paused | revoked
	Revision       int64  `json:"revision"`
	UpdatedAt      int64  `json:"updated_at"`
}

type KnowledgeSource struct {
	ID              string `json:"id"`
	TenantID        string `json:"tenant_id"`
	SpaceID         string `json:"space_id"`
	Kind            string `json:"kind"` // feishu | filez | api_push | personal
	OwnerUserID     string `json:"owner_user_id,omitempty"`
	Name            string `json:"name"`
	SecretRef       string `json:"secret_ref,omitempty"`
	ScanScope       string `json:"scan_scope,omitempty"`
	SyncStatus      string `json:"sync_status"` // idle | syncing | synced | failed | paused
	Status          string `json:"status"`      // active | revoked
	Revision        int64  `json:"revision"`
	UpdatedAt       int64  `json:"updated_at"`
}

type KnowledgeDocument struct {
	ID            string `json:"id"`
	TenantID      string `json:"tenant_id"`
	SpaceID       string `json:"space_id"`
	SourceID      string `json:"source_id"`
	ExternalDocID string `json:"external_doc_id"`
	Title         string `json:"title"`
	Content       string `json:"content"`
	Archived      bool   `json:"archived"`
	Version       int64  `json:"version"`
	UpdatedAt     int64  `json:"updated_at"`
}

type SearchHit struct {
	DocumentID string `json:"document_id"`
	SourceID   string `json:"source_id"`
	Title      string `json:"title"`
	Snippet    string `json:"snippet"`
	Version    int64  `json:"version"`
}

type WriteReceipt struct {
	CommandID  string `json:"command_id"`
	DocumentID string `json:"document_id"`
	Action     string `json:"action"`
	NewVersion int64  `json:"new_version"`
	Replayed   bool   `json:"replayed"`
	ExecutedAt int64  `json:"executed_at"`
}

type Suggestion struct {
	ID          string `json:"id"`
	TenantID    string `json:"tenant_id"`
	DocumentID  string `json:"document_id"`
	BaseVersion int64  `json:"base_version"`
	ProposedBy  string `json:"proposed_by"`
	PatchText   string `json:"patch_text"`
	Status      string `json:"status"` // pending | accepted | rejected
	ReviewedBy  string `json:"reviewed_by,omitempty"`
	UpdatedAt   int64  `json:"updated_at"`
}

type Store struct {
	db *sql.DB
}

func NewStore(dbPath string) (*Store, error) {
	if strings.TrimSpace(dbPath) == "" {
		dbPath = ":memory:"
	} else {
		dbPath = filepath.Clean(dbPath)
	}
	dsn := dbPath
	if dbPath != ":memory:" {
		dsn = dbPath + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.initSchema(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) initSchema() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS knowledge_spaces (
			id TEXT PRIMARY KEY,
			tenant_id TEXT NOT NULL,
			kind TEXT NOT NULL,
			owner_user_id TEXT NOT NULL DEFAULT '',
			name TEXT NOT NULL,
			runtime_binding TEXT NOT NULL DEFAULT '',
			index_mode TEXT NOT NULL DEFAULT 'hybrid',
			status TEXT NOT NULL DEFAULT 'active',
			revision INTEGER NOT NULL DEFAULT 1,
			updated_at_ms INTEGER NOT NULL,
			UNIQUE(tenant_id, kind, owner_user_id, name)
		)`,
		`CREATE TABLE IF NOT EXISTS knowledge_sources (
			id TEXT PRIMARY KEY,
			tenant_id TEXT NOT NULL,
			space_id TEXT NOT NULL,
			kind TEXT NOT NULL,
			owner_user_id TEXT NOT NULL DEFAULT '',
			name TEXT NOT NULL,
			secret_ref TEXT NOT NULL DEFAULT '',
			scan_scope TEXT NOT NULL DEFAULT '',
			sync_status TEXT NOT NULL DEFAULT 'idle',
			status TEXT NOT NULL DEFAULT 'active',
			revision INTEGER NOT NULL DEFAULT 1,
			updated_at_ms INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS knowledge_source_permissions (
			tenant_id TEXT NOT NULL,
			source_id TEXT NOT NULL,
			user_id TEXT NOT NULL,
			permission TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'active',
			updated_at_ms INTEGER NOT NULL,
			PRIMARY KEY (tenant_id, source_id, user_id, permission)
		)`,
		`CREATE TABLE IF NOT EXISTS knowledge_document_permissions (
			tenant_id TEXT NOT NULL,
			doc_id TEXT NOT NULL,
			user_id TEXT NOT NULL,
			permission TEXT NOT NULL,
			PRIMARY KEY (tenant_id, doc_id, user_id, permission)
		)`,
		`CREATE TABLE IF NOT EXISTS knowledge_push_credentials (
			id TEXT PRIMARY KEY,
			tenant_id TEXT NOT NULL,
			source_id TEXT NOT NULL,
			token_sha256 TEXT NOT NULL UNIQUE,
			status TEXT NOT NULL DEFAULT 'active',
			created_at_ms INTEGER NOT NULL,
			revoked_at_ms INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS knowledge_documents (
			id TEXT PRIMARY KEY,
			tenant_id TEXT NOT NULL,
			space_id TEXT NOT NULL,
			source_id TEXT NOT NULL,
			external_doc_id TEXT NOT NULL,
			title TEXT NOT NULL,
			content TEXT NOT NULL,
			archived INTEGER NOT NULL DEFAULT 0,
			version INTEGER NOT NULL DEFAULT 1,
			updated_at_ms INTEGER NOT NULL,
			UNIQUE(tenant_id, source_id, external_doc_id)
		)`,
		`CREATE TABLE IF NOT EXISTS knowledge_write_receipts (
			tenant_id TEXT NOT NULL,
			command_id TEXT NOT NULL,
			document_id TEXT NOT NULL,
			action TEXT NOT NULL,
			new_version INTEGER NOT NULL,
			executed_at_ms INTEGER NOT NULL,
			PRIMARY KEY (tenant_id, command_id)
		)`,
		`CREATE TABLE IF NOT EXISTS knowledge_suggestions (
			id TEXT PRIMARY KEY,
			tenant_id TEXT NOT NULL,
			document_id TEXT NOT NULL,
			base_version INTEGER NOT NULL DEFAULT 0,
			proposed_by TEXT NOT NULL,
			patch_text TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending',
			reviewed_by TEXT NOT NULL DEFAULT '',
			updated_at_ms INTEGER NOT NULL
		)`,
	}
	for _, stmt := range stmts {
		if _, err := s.db.Exec(stmt); err != nil {
			return err
		}
	}
	_, _ = s.db.Exec(`ALTER TABLE knowledge_suggestions ADD COLUMN base_version INTEGER NOT NULL DEFAULT 0`)
	return nil
}

func newID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}

func sha256Hex(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// --- K01: Enterprise & Personal Spaces + Sources ---

func (s *Store) CreateSpace(space KnowledgeSpace) (KnowledgeSpace, error) {
	if space.TenantID == "" || space.Name == "" {
		return KnowledgeSpace{}, ErrInvalid
	}
	if space.Kind != SpaceKindEnterprise && space.Kind != SpaceKindPersonal {
		return KnowledgeSpace{}, ErrInvalid
	}
	if space.Kind == SpaceKindPersonal && space.OwnerUserID == "" {
		return KnowledgeSpace{}, ErrInvalid
	}
	if space.IndexMode == "" {
		space.IndexMode = "hybrid"
	}
	space.ID = newID("ksp")
	space.Status = "active"
	space.Revision = 1
	space.UpdatedAt = time.Now().UTC().UnixMilli()
	_, err := s.db.Exec(`
		INSERT INTO knowledge_spaces (id, tenant_id, kind, owner_user_id, name, runtime_binding, index_mode, status, revision, updated_at_ms)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'active', 1, ?)
	`, space.ID, space.TenantID, space.Kind, space.OwnerUserID, space.Name, space.RuntimeBinding, space.IndexMode, space.UpdatedAt)
	if err != nil {
		return KnowledgeSpace{}, ErrConflict
	}
	return space, nil
}

func (s *Store) CreateSource(src KnowledgeSource) (KnowledgeSource, error) {
	if src.TenantID == "" || src.SpaceID == "" || src.Name == "" {
		return KnowledgeSource{}, ErrInvalid
	}
	var spaceTenant string
	if err := s.db.QueryRow(`SELECT tenant_id FROM knowledge_spaces WHERE id = ?`, src.SpaceID).Scan(&spaceTenant); err != nil {
		return KnowledgeSource{}, ErrNotFound
	}
	if spaceTenant != src.TenantID {
		return KnowledgeSource{}, ErrForbidden
	}
	src.ID = newID("ksrc")
	src.SyncStatus = "synced"
	src.Status = "active"
	src.Revision = 1
	src.UpdatedAt = time.Now().UTC().UnixMilli()
	_, err := s.db.Exec(`
		INSERT INTO knowledge_sources (id, tenant_id, space_id, kind, owner_user_id, name, secret_ref, scan_scope, sync_status, status, revision, updated_at_ms)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'synced', 'active', 1, ?)
	`, src.ID, src.TenantID, src.SpaceID, src.Kind, src.OwnerUserID, src.Name, src.SecretRef, src.ScanScope, src.UpdatedAt)
	if err != nil {
		return KnowledgeSource{}, err
	}
	return src, nil
}

// --- K02: Source Permission Grant & Revocation (Feishu / Filez / Enterprise) ---

func (s *Store) GrantSourcePermission(tenantID, sourceID, userID, permission string) error {
	if permission != PermRead && permission != PermWrite {
		return ErrInvalid
	}
	_, err := s.db.Exec(`
		INSERT INTO knowledge_source_permissions (tenant_id, source_id, user_id, permission, status, updated_at_ms)
		VALUES (?, ?, ?, ?, 'active', ?)
		ON CONFLICT(tenant_id, source_id, user_id, permission) DO UPDATE SET status = 'active', updated_at_ms = excluded.updated_at_ms
	`, tenantID, sourceID, userID, permission, time.Now().UTC().UnixMilli())
	return err
}

func (s *Store) RevokeSourcePermission(tenantID, sourceID, userID, permission string) error {
	_, err := s.db.Exec(`
		UPDATE knowledge_source_permissions SET status = 'revoked', updated_at_ms = ?
		WHERE tenant_id = ? AND source_id = ? AND user_id = ? AND (? = '' OR permission = ?)
	`, time.Now().UTC().UnixMilli(), tenantID, sourceID, userID, permission, permission)
	return err
}

func (s *Store) hasSourcePermission(tenantID, sourceID, userID, requiredPerm string) bool {
	var kind, owner, status string
	if err := s.db.QueryRow(`SELECT kind, owner_user_id, status FROM knowledge_sources WHERE id = ? AND tenant_id = ?`, sourceID, tenantID).
		Scan(&kind, &owner, &status); err != nil || status != "active" {
		return false
	}
	// K03: Personal source is strictly isolated to its owner
	if kind == SourceKindPersonal {
		return owner != "" && owner == userID
	}
	var count int
	if requiredPerm == PermRead {
		_ = s.db.QueryRow(`
			SELECT COUNT(1) FROM knowledge_source_permissions
			WHERE tenant_id = ? AND source_id = ? AND user_id = ? AND permission IN ('read','write') AND status = 'active'
		`, tenantID, sourceID, userID).Scan(&count)
	} else {
		_ = s.db.QueryRow(`
			SELECT COUNT(1) FROM knowledge_source_permissions
			WHERE tenant_id = ? AND source_id = ? AND user_id = ? AND permission = 'write' AND status = 'active'
		`, tenantID, sourceID, userID).Scan(&count)
	}
	return count > 0
}

// --- K03: Enterprise API Push Credentials & Idempotent Document Push ---

func (s *Store) IssuePushCredential(tenantID, sourceID string) (string, string, error) {
	credID := newID("kcred")
	rawToken := "pk_" + newID("tok") + newID("sec")
	_, err := s.db.Exec(`
		INSERT INTO knowledge_push_credentials (id, tenant_id, source_id, token_sha256, status, created_at_ms)
		VALUES (?, ?, ?, ?, 'active', ?)
	`, credID, tenantID, sourceID, sha256Hex(rawToken), time.Now().UTC().UnixMilli())
	if err != nil {
		return "", "", err
	}
	return credID, rawToken, nil
}

func (s *Store) RevokePushCredential(tenantID, credID string) error {
	_, err := s.db.Exec(`UPDATE knowledge_push_credentials SET status = 'revoked', revoked_at_ms = ? WHERE id = ? AND tenant_id = ?`,
		time.Now().UTC().UnixMilli(), credID, tenantID)
	return err
}

func (s *Store) PushDocumentByToken(rawToken, externalDocID, title, content string) (KnowledgeDocument, error) {
	var tenantID, sourceID, status string
	err := s.db.QueryRow(`SELECT tenant_id, source_id, status FROM knowledge_push_credentials WHERE token_sha256 = ?`, sha256Hex(rawToken)).
		Scan(&tenantID, &sourceID, &status)
	if err != nil || status != "active" {
		return KnowledgeDocument{}, ErrUnauthenticated
	}
	return s.UpsertDocument(tenantID, sourceID, externalDocID, title, content)
}

// DeleteDocumentByToken deletes a pushed document by external_doc_id using an active push credential (K03).
func (s *Store) DeleteDocumentByToken(rawToken, externalDocID string) error {
	var tenantID, sourceID, status string
	err := s.db.QueryRow(`SELECT tenant_id, source_id, status FROM knowledge_push_credentials WHERE token_sha256 = ?`, sha256Hex(rawToken)).
		Scan(&tenantID, &sourceID, &status)
	if err != nil || status != "active" {
		return ErrUnauthenticated
	}
	if strings.TrimSpace(externalDocID) == "" {
		return ErrInvalid
	}
	res, err := s.db.Exec(`DELETE FROM knowledge_documents WHERE tenant_id = ? AND source_id = ? AND external_doc_id = ?`,
		tenantID, sourceID, strings.TrimSpace(externalDocID))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) UpsertDocument(tenantID, sourceID, externalDocID, title, content string) (KnowledgeDocument, error) {
	var spaceID string
	if err := s.db.QueryRow(`SELECT space_id FROM knowledge_sources WHERE id = ? AND tenant_id = ? AND status = 'active'`, sourceID, tenantID).Scan(&spaceID); err != nil {
		return KnowledgeDocument{}, ErrNotFound
	}
	now := time.Now().UTC().UnixMilli()
	var docID string
	var ver int64
	err := s.db.QueryRow(`SELECT id, version FROM knowledge_documents WHERE tenant_id = ? AND source_id = ? AND external_doc_id = ?`,
		tenantID, sourceID, externalDocID).Scan(&docID, &ver)
	if errors.Is(err, sql.ErrNoRows) {
		docID = newID("kdoc")
		ver = 1
		_, err = s.db.Exec(`
			INSERT INTO knowledge_documents (id, tenant_id, space_id, source_id, external_doc_id, title, content, archived, version, updated_at_ms)
			VALUES (?, ?, ?, ?, ?, ?, ?, 0, 1, ?)
		`, docID, tenantID, spaceID, sourceID, externalDocID, title, content, now)
		if err != nil {
			return KnowledgeDocument{}, err
		}
	} else if err != nil {
		return KnowledgeDocument{}, err
	} else {
		ver++
		_, err = s.db.Exec(`UPDATE knowledge_documents SET title = ?, content = ?, version = ?, updated_at_ms = ? WHERE id = ?`,
			title, content, ver, now, docID)
		if err != nil {
			return KnowledgeDocument{}, err
		}
	}
	return KnowledgeDocument{
		ID: docID, TenantID: tenantID, SpaceID: spaceID, SourceID: sourceID,
		ExternalDocID: externalDocID, Title: title, Content: content, Version: ver, UpdatedAt: now,
	}, nil
}

// --- K04: Permission-Enforced Search, Original Document Read, Citation & Download ---

func (s *Store) hasDocumentPermission(tenantID, docID, sourceID, userID, requiredPerm string) bool {
	// K03: Personal spaces/sources are STRICTLY owner-only — per-document ACL rows can NEVER grant another user access or lock out the owner!
	var spaceKind, spaceOwner, srcKind, srcOwner string
	if err := s.db.QueryRow(`
		SELECT sp.kind, sp.owner_user_id, src.kind, src.owner_user_id
		FROM knowledge_sources src
		JOIN knowledge_spaces sp ON sp.id = src.space_id AND sp.tenant_id = src.tenant_id
		WHERE src.id = ? AND src.tenant_id = ?
	`, sourceID, tenantID).Scan(&spaceKind, &spaceOwner, &srcKind, &srcOwner); err != nil {
		return false
	}
	if spaceKind == SpaceKindPersonal || srcKind == SourceKindPersonal {
		owner := spaceOwner
		if owner == "" {
			owner = srcOwner
		}
		return owner != "" && userID == owner
	}

	// K02: If per-document ACL rows exist for this document (including __acl_empty__ sentinel),
	// enforce strictly per-document ACL — source-level grant CANNOT bypass, and DB errors fail closed!
	var docACLCount int
	if err := s.db.QueryRow(`SELECT COUNT(1) FROM knowledge_document_permissions WHERE tenant_id = ? AND doc_id = ?`, tenantID, docID).Scan(&docACLCount); err != nil {
		return false
	}
	if docACLCount > 0 {
		var matched int
		var err error
		if requiredPerm == PermRead {
			err = s.db.QueryRow(`SELECT COUNT(1) FROM knowledge_document_permissions WHERE tenant_id = ? AND doc_id = ? AND user_id = ? AND permission IN ('read','write')`,
				tenantID, docID, userID).Scan(&matched)
		} else {
			err = s.db.QueryRow(`SELECT COUNT(1) FROM knowledge_document_permissions WHERE tenant_id = ? AND doc_id = ? AND user_id = ? AND permission = 'write'`,
				tenantID, docID, userID).Scan(&matched)
		}
		if err != nil {
			return false
		}
		return matched > 0
	}
	return s.hasSourcePermission(tenantID, sourceID, userID, requiredPerm)
}

func (s *Store) SearchDocuments(tenantID, userID, query string) ([]SearchHit, error) {
	like := "%" + strings.ToLower(strings.TrimSpace(query)) + "%"
	rows, err := s.db.Query(`
		SELECT id, source_id, title, content, version
		FROM knowledge_documents
		WHERE tenant_id = ? AND archived = 0 AND (LOWER(title) LIKE ? OR LOWER(content) LIKE ?)
		ORDER BY updated_at_ms DESC LIMIT 50
	`, tenantID, like, like)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type rawHit struct {
		id, sourceID, title, content string
		ver                          int64
	}
	var candidates []rawHit
	for rows.Next() {
		var r rawHit
		if err := rows.Scan(&r.id, &r.sourceID, &r.title, &r.content, &r.ver); err != nil {
			return nil, err
		}
		candidates = append(candidates, r)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var hits []SearchHit
	for _, r := range candidates {
		// K02 + K04: Fail closed — enforce per-document ACL (or source ACL if no per-doc ACL) before returning any snippet!
		if !s.hasDocumentPermission(tenantID, r.id, r.sourceID, userID, PermRead) {
			continue
		}
		snippet := r.content
		if len(snippet) > 160 {
			snippet = snippet[:160]
		}
		hits = append(hits, SearchHit{DocumentID: r.id, SourceID: r.sourceID, Title: r.title, Snippet: snippet, Version: r.ver})
	}
	return hits, nil
}

func (s *Store) GetDocumentForUser(tenantID, userID, docID string) (KnowledgeDocument, error) {
	var doc KnowledgeDocument
	var arch int
	err := s.db.QueryRow(`
		SELECT id, tenant_id, space_id, source_id, external_doc_id, title, content, archived, version, updated_at_ms
		FROM knowledge_documents WHERE id = ? AND tenant_id = ?
	`, docID, tenantID).Scan(&doc.ID, &doc.TenantID, &doc.SpaceID, &doc.SourceID, &doc.ExternalDocID, &doc.Title, &doc.Content, &arch, &doc.Version, &doc.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return KnowledgeDocument{}, ErrNotFound
	}
	if err != nil {
		return KnowledgeDocument{}, err
	}
	doc.Archived = arch != 0
	if !s.hasDocumentPermission(tenantID, doc.ID, doc.SourceID, userID, PermRead) {
		return KnowledgeDocument{}, ErrForbidden
	}
	return doc, nil
}

// --- K05: Controlled Knowledge Writes, Optimistic Versioning & Idempotent Command Receipts ---

func (s *Store) UpdateDocumentWithReceipt(tenantID, userID, commandID, docID, newTitle, newContent string, expectedVersion int64) (WriteReceipt, error) {
	if commandID == "" {
		return WriteReceipt{}, ErrInvalid
	}
	// Check idempotent receipt first
	var existing WriteReceipt
	err := s.db.QueryRow(`SELECT command_id, document_id, action, new_version, executed_at_ms FROM knowledge_write_receipts WHERE tenant_id = ? AND command_id = ?`,
		tenantID, commandID).Scan(&existing.CommandID, &existing.DocumentID, &existing.Action, &existing.NewVersion, &existing.ExecutedAt)
	if err == nil {
		existing.Replayed = true
		return existing, nil
	}

	var sourceID string
	var curVer int64
	if err := s.db.QueryRow(`SELECT source_id, version FROM knowledge_documents WHERE id = ? AND tenant_id = ?`, docID, tenantID).Scan(&sourceID, &curVer); err != nil {
		return WriteReceipt{}, ErrNotFound
	}
	if !s.hasDocumentPermission(tenantID, docID, sourceID, userID, PermWrite) {
		return WriteReceipt{}, ErrForbidden
	}
	if curVer != expectedVersion {
		return WriteReceipt{}, ErrConflict
	}

	tx, err := s.db.Begin()
	if err != nil {
		return WriteReceipt{}, err
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UTC().UnixMilli()
	nextVer := curVer + 1
	res, err := tx.Exec(`UPDATE knowledge_documents SET title = ?, content = ?, version = ?, updated_at_ms = ? WHERE id = ? AND tenant_id = ? AND version = ?`,
		newTitle, newContent, nextVer, now, docID, tenantID, expectedVersion)
	if err != nil {
		return WriteReceipt{}, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return WriteReceipt{}, ErrConflict
	}
	if _, err := tx.Exec(`INSERT INTO knowledge_write_receipts (tenant_id, command_id, document_id, action, new_version, executed_at_ms) VALUES (?, ?, ?, 'page.update', ?, ?)`,
		tenantID, commandID, docID, nextVer, now); err != nil {
		return WriteReceipt{}, err
	}
	if err := tx.Commit(); err != nil {
		return WriteReceipt{}, err
	}
	return WriteReceipt{CommandID: commandID, DocumentID: docID, Action: "page.update", NewVersion: nextVer, Replayed: false, ExecutedAt: now}, nil
}

func (s *Store) ArchiveDocument(tenantID, userID, docID string) error {
	var sourceID string
	if err := s.db.QueryRow(`SELECT source_id FROM knowledge_documents WHERE id = ? AND tenant_id = ?`, docID, tenantID).Scan(&sourceID); err != nil {
		return ErrNotFound
	}
	if !s.hasDocumentPermission(tenantID, docID, sourceID, userID, PermWrite) {
		return ErrForbidden
	}
	_, err := s.db.Exec(`UPDATE knowledge_documents SET archived = 1, version = version + 1, updated_at_ms = ? WHERE id = ? AND tenant_id = ?`,
		time.Now().UTC().UnixMilli(), docID, tenantID)
	return err
}

func (s *Store) CreateSuggestion(tenantID, userID, docID, patchText string) (Suggestion, error) {
	doc, err := s.GetDocumentForUser(tenantID, userID, docID)
	if err != nil {
		return Suggestion{}, err
	}
	sug := Suggestion{
		ID: newID("ksug"), TenantID: tenantID, DocumentID: docID, BaseVersion: doc.Version,
		ProposedBy: userID, PatchText: patchText, Status: "pending", UpdatedAt: time.Now().UTC().UnixMilli(),
	}
	_, err = s.db.Exec(`INSERT INTO knowledge_suggestions (id, tenant_id, document_id, base_version, proposed_by, patch_text, status, updated_at_ms) VALUES (?, ?, ?, ?, ?, ?, 'pending', ?)`,
		sug.ID, tenantID, docID, sug.BaseVersion, userID, patchText, sug.UpdatedAt)
	return sug, err
}

func (s *Store) ReviewSuggestion(tenantID, reviewerID, suggestionID, decision string) (Suggestion, error) {
	if decision != "accepted" && decision != "rejected" {
		return Suggestion{}, ErrInvalid
	}
	var sug Suggestion
	if err := s.db.QueryRow(`SELECT id, tenant_id, document_id, base_version, proposed_by, patch_text, status, updated_at_ms FROM knowledge_suggestions WHERE id = ? AND tenant_id = ?`,
		suggestionID, tenantID).Scan(&sug.ID, &sug.TenantID, &sug.DocumentID, &sug.BaseVersion, &sug.ProposedBy, &sug.PatchText, &sug.Status, &sug.UpdatedAt); err != nil {
		return Suggestion{}, ErrNotFound
	}
	if sug.Status != "pending" {
		return Suggestion{}, ErrConflict
	}
	var sourceID string
	var currentDocVer int64
	if err := s.db.QueryRow(`SELECT source_id, version FROM knowledge_documents WHERE id = ? AND tenant_id = ?`, sug.DocumentID, tenantID).Scan(&sourceID, &currentDocVer); err != nil {
		return Suggestion{}, ErrNotFound
	}
	if !s.hasDocumentPermission(tenantID, sug.DocumentID, sourceID, reviewerID, PermWrite) {
		return Suggestion{}, ErrForbidden
	}
	// K05: Reject stale suggestions if the document has advanced past sug.BaseVersion (prevent overwriting newer edits!)
	if decision == "accepted" && sug.BaseVersion > 0 && currentDocVer != sug.BaseVersion {
		return Suggestion{}, ErrConflict
	}
	now := time.Now().UTC().UnixMilli()
	tx, err := s.db.Begin()
	if err != nil {
		return Suggestion{}, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.Exec(`UPDATE knowledge_suggestions SET status = ?, reviewed_by = ?, updated_at_ms = ? WHERE id = ? AND tenant_id = ? AND status = 'pending'`,
		decision, reviewerID, now, suggestionID, tenantID)
	if err != nil {
		return Suggestion{}, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return Suggestion{}, ErrConflict
	}
	// K05: When accepted, atomically apply patch ONLY if document version still matches BaseVersion!
	if decision == "accepted" {
		var docRes sql.Result
		if sug.BaseVersion > 0 {
			docRes, err = tx.Exec(`UPDATE knowledge_documents SET content = ?, version = version + 1, updated_at_ms = ? WHERE id = ? AND tenant_id = ? AND version = ?`,
				sug.PatchText, now, sug.DocumentID, tenantID, sug.BaseVersion)
		} else {
			docRes, err = tx.Exec(`UPDATE knowledge_documents SET content = ?, version = version + 1, updated_at_ms = ? WHERE id = ? AND tenant_id = ?`,
				sug.PatchText, now, sug.DocumentID, tenantID)
		}
		if err != nil {
			return Suggestion{}, err
		}
		if n, _ := docRes.RowsAffected(); n != 1 {
			return Suggestion{}, ErrConflict
		}
	}
	if err := tx.Commit(); err != nil {
		return Suggestion{}, err
	}
	sug.Status = decision
	sug.ReviewedBy = reviewerID
	sug.UpdatedAt = now
	return sug, nil
}
