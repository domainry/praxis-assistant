package knowledge

import (
	"path/filepath"
	"testing"
)

func TestK01ToK05KnowledgeSpacesSourcesPermissionsPushAndControlledWrites(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "knowledge.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// K01: Enterprise space vs personal space; duplicate claim rejected
	entSpace, err := store.CreateSpace(KnowledgeSpace{TenantID: "t1", Kind: SpaceKindEnterprise, Name: "Corp Wiki", RuntimeBinding: "rt-1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateSpace(KnowledgeSpace{TenantID: "t1", Kind: SpaceKindEnterprise, Name: "Corp Wiki"}); err != ErrConflict {
		t.Fatalf("expected duplicate space claim conflict, got %v", err)
	}
	personalSpace, err := store.CreateSpace(KnowledgeSpace{TenantID: "t1", Kind: SpaceKindPersonal, OwnerUserID: "emp-alice", Name: "Alice Notes"})
	if err != nil {
		t.Fatal(err)
	}

	// K02: Feishu enterprise source + K03: API push source + personal source
	feishuSrc, err := store.CreateSource(KnowledgeSource{TenantID: "t1", SpaceID: entSpace.ID, Kind: SourceKindFeishu, Name: "Feishu R&D", SecretRef: "secret_feishu_1"})
	if err != nil {
		t.Fatal(err)
	}
	apiSrc, err := store.CreateSource(KnowledgeSource{TenantID: "t1", SpaceID: entSpace.ID, Kind: SourceKindAPIPush, Name: "CI Docs Push"})
	if err != nil {
		t.Fatal(err)
	}
	personalSrc, err := store.CreateSource(KnowledgeSource{TenantID: "t1", SpaceID: personalSpace.ID, Kind: SourceKindPersonal, OwnerUserID: "emp-alice", Name: "Alice Uploads"})
	if err != nil {
		t.Fatal(err)
	}

	// K03: API push credential issuance, idempotent upsert, and revocation
	credID, rawToken, err := store.IssuePushCredential("t1", apiSrc.ID)
	if err != nil {
		t.Fatal(err)
	}
	doc1, err := store.PushDocumentByToken(rawToken, "ext-100", "Architecture Spec", "Confidential blueprint for Q4")
	if err != nil || doc1.Version != 1 {
		t.Fatalf("first push failed: %+v err=%v", doc1, err)
	}
	// Repeated push updates same doc ID without duplicating!
	doc1v2, err := store.PushDocumentByToken(rawToken, "ext-100", "Architecture Spec", "Confidential blueprint for Q4 v2")
	if err != nil || doc1v2.ID != doc1.ID || doc1v2.Version != 2 {
		t.Fatalf("idempotent push failed: %+v err=%v", doc1v2, err)
	}
	// Revoke push credential -> further pushes rejected!
	if err := store.RevokePushCredential("t1", credID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.PushDocumentByToken(rawToken, "ext-101", "Blocked", "nope"); err != ErrUnauthenticated {
		t.Fatalf("expected ErrUnauthenticated after push credential revocation, got %v", err)
	}

	// K03: Personal source strictly isolated to owner
	pDoc, err := store.UpsertDocument("t1", personalSrc.ID, "note-1", "Alice Private", "Secret personal meeting note")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetDocumentForUser("t1", "emp-alice", pDoc.ID); err != nil {
		t.Fatalf("owner should read own personal doc: %v", err)
	}
	if _, err := store.GetDocumentForUser("t1", "emp-bob", pDoc.ID); err != ErrForbidden {
		t.Fatalf("other member MUST NOT read personal doc, got %v", err)
	}

	// K02 + K04: Two employees with different source permissions -> search, original read & citation enforce same permission
	fDoc, err := store.UpsertDocument("t1", feishuSrc.ID, "feishu-1", "Salary Policy", "Internal compensation table")
	if err != nil {
		t.Fatal(err)
	}
	_ = store.GrantSourcePermission("t1", feishuSrc.ID, "emp-alice", PermRead)
	_ = store.GrantSourcePermission("t1", feishuSrc.ID, "emp-editor", PermWrite)

	aliceHits, _ := store.SearchDocuments("t1", "emp-alice", "Salary")
	bobHits, _ := store.SearchDocuments("t1", "emp-bob", "Salary")
	if len(aliceHits) != 1 || len(bobHits) != 0 {
		t.Fatalf("K02/K04 violation: aliceHits=%d bobHits=%d", len(aliceHits), len(bobHits))
	}

	// K04: Revoking source permission immediately blocks search AND direct document read!
	_ = store.RevokeSourcePermission("t1", feishuSrc.ID, "emp-alice", "")
	aliceHitsAfter, _ := store.SearchDocuments("t1", "emp-alice", "Salary")
	if len(aliceHitsAfter) != 0 {
		t.Fatalf("K04 violation: revoked user still got search hits: %+v", aliceHitsAfter)
	}
	if _, err := store.GetDocumentForUser("t1", "emp-alice", fDoc.ID); err != ErrForbidden {
		t.Fatalf("K04 violation: revoked user still read original doc: %v", err)
	}

	// K05: Read-only member cannot write; write member gets idempotent receipt; stale version rejected
	_ = store.GrantSourcePermission("t1", feishuSrc.ID, "emp-readonly", PermRead)
	if _, err := store.UpdateDocumentWithReceipt("t1", "emp-readonly", "cmd-ro-1", fDoc.ID, "Hacked", "bad", fDoc.Version); err != ErrForbidden {
		t.Fatalf("K05 violation: read-only user wrote document: %v", err)
	}
	rcpt1, err := store.UpdateDocumentWithReceipt("t1", "emp-editor", "cmd-edit-1", fDoc.ID, "Salary Policy v2", "Updated table", fDoc.Version)
	if err != nil || rcpt1.Replayed || rcpt1.NewVersion != 2 {
		t.Fatalf("K05 write failed: %+v err=%v", rcpt1, err)
	}
	// Duplicate command_id returns same receipt without bumping version!
	rcpt2, err := store.UpdateDocumentWithReceipt("t1", "emp-editor", "cmd-edit-1", fDoc.ID, "Salary Policy v2", "Updated table", fDoc.Version)
	if err != nil || !rcpt2.Replayed || rcpt2.NewVersion != 2 {
		t.Fatalf("K05 idempotent replay failed: %+v err=%v", rcpt2, err)
	}
	if _, err := store.UpdateDocumentWithReceipt("t1", "emp-editor", "cmd-edit-1", fDoc.ID, "Salary Policy v2", "Different content", fDoc.Version); err != ErrConflict {
		t.Fatalf("reused command with different content should conflict, got %v", err)
	}
	if _, err := store.UpdateDocumentWithReceipt("t1", "emp-readonly", "cmd-edit-1", fDoc.ID, "Salary Policy v2", "Updated table", fDoc.Version); err != ErrForbidden {
		t.Fatalf("read-only caller should not receive a prior receipt, got %v", err)
	}
	// Suggestion + editor acceptance
	sug, err := store.CreateSuggestion("t1", "emp-readonly", fDoc.ID, "Fix typo")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReviewSuggestion("t1", "emp-readonly", sug.ID, "accepted"); err != ErrForbidden {
		t.Fatalf("read-only user should not accept suggestion: %v", err)
	}
	if accepted, err := store.ReviewSuggestion("t1", "emp-editor", sug.ID, "accepted"); err != nil || accepted.Status != "accepted" {
		t.Fatalf("editor accept suggestion failed: %+v err=%v", accepted, err)
	}
}
