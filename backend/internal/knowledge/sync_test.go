package knowledge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestK01ScanStatusAndK02RemoteACLRevocationSync(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "kb-sync.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	sp, err := store.CreateSpace(KnowledgeSpace{
		TenantID: "t1", OwnerUserID: "admin-1", Kind: SpaceKindEnterprise, Name: "Feishu Docs",
	})
	if err != nil {
		t.Fatal(err)
	}
	src, err := store.CreateSource(KnowledgeSource{
		TenantID: "t1", SpaceID: sp.ID, Kind: SourceKindFeishu, Name: "R&D Wiki",
	})
	if err != nil {
		t.Fatal(err)
	}

	// K01: Unconfigured connector records failed status and real last_error
	failedSt, err := store.SyncRemoteSource(context.Background(), "t1", src.ID, 512, 64, nil)
	if err == nil || failedSt.Status != "failed" || failedSt.LastError == "" {
		t.Fatalf("K01 expected failed scan status with error, got %+v err=%v", failedSt, err)
	}

	// K02: Simulated Feishu connector: sync 1 grants emp-1 & emp-2; sync 2 revokes emp-2!
	var syncRound atomic.Int32
	feishuSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if syncRound.Add(1) == 1 {
			_, _ = w.Write([]byte(`{"documents":[{"external_doc_id":"fs-1","title":"Q4 Architecture","content":"secret architecture blueprint","allowed_users":["emp-1","emp-2"]}]}`))
		} else {
			_, _ = w.Write([]byte(`{"documents":[{"external_doc_id":"fs-1","title":"Q4 Architecture","content":"secret architecture blueprint","allowed_users":["emp-1"]}]}`))
		}
	}))
	defer feishuSrv.Close()
	conn := &HTTPRemoteSourceConnector{Endpoint: feishuSrv.URL}

	// Sync 1: both emp-1 and emp-2 can search and read
	st1, err := store.SyncRemoteSource(context.Background(), "t1", src.ID, 512, 64, conn)
	if err != nil || st1.Status != "succeeded" || st1.ScannedCount != 1 {
		t.Fatalf("K01 expected succeeded scan count=1, got %+v err=%v", st1, err)
	}
	hits2, err := store.SearchDocuments("t1", "emp-2", "blueprint")
	if err != nil || len(hits2) != 1 {
		t.Fatalf("K02 expected emp-2 to see doc before revoke, got %+v err=%v", hits2, err)
	}

	// Sync 2: emp-2 removed at Feishu -> immediately revoked locally and receives 0 hits & ErrForbidden!
	if _, err := store.SyncRemoteSource(context.Background(), "t1", src.ID, 512, 64, conn); err != nil {
		t.Fatal(err)
	}
	hits2After, err := store.SearchDocuments("t1", "emp-2", "blueprint")
	if err != nil || len(hits2After) != 0 {
		t.Fatalf("K02 expected emp-2 to receive 0 hits after upstream ACL revoke, got %+v", hits2After)
	}
	if _, err := store.GetDocumentForUser("t1", "emp-2", hits2[0].DocumentID); err == nil {
		t.Fatal("K02 expected ErrForbidden when emp-2 reads doc after upstream revoke")
	}
	// emp-1 still has access
	hits1After, err := store.SearchDocuments("t1", "emp-1", "blueprint")
	if err != nil || len(hits1After) != 1 {
		t.Fatalf("K02 expected emp-1 to retain access, got %+v err=%v", hits1After, err)
	}

	// K02 EXACT REPRO: Same source has Doc A (only emp-a) and Doc B (only emp-b).
	// emp-b MUST get 0 hits when searching a word unique to Doc A!
	twoDocSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"documents":[
			{"external_doc_id":"fs-a","title":"Doc A","content":"alpha_only_secret_token","allowed_users":["emp-a"]},
			{"external_doc_id":"fs-b","title":"Doc B","content":"beta_only_public_note","allowed_users":["emp-b"]}
		]}`))
	}))
	defer twoDocSrv.Close()
	if _, err := store.SyncRemoteSource(context.Background(), "t1", src.ID, 512, 64, &HTTPRemoteSourceConnector{Endpoint: twoDocSrv.URL}); err != nil {
		t.Fatal(err)
	}
	leakHits, err := store.SearchDocuments("t1", "emp-b", "alpha_only_secret_token")
	if err != nil || len(leakHits) != 0 {
		t.Fatalf("K02 PRIVILEGE ESCALATION: emp-b saw Doc A! hits=%+v err=%v", leakHits, err)
	}
	okHitsA, err := store.SearchDocuments("t1", "emp-a", "alpha_only_secret_token")
	if err != nil || len(okHitsA) != 1 {
		t.Fatalf("K02 expected emp-a to see Doc A, got %+v err=%v", okHitsA, err)
	}
	if _, err := store.GetDocumentForUser("t1", "emp-b", okHitsA[0].DocumentID); err == nil {
		t.Fatal("K02 PRIVILEGE ESCALATION: emp-b read Doc A directly!")
	}

	// K05 EXACT REPRO: Even if emp-b has source-level write permission, emp-b MUST NOT update or archive Doc A!
	_ = store.GrantSourcePermission("t1", src.ID, "emp-b", PermWrite)
	if _, err := store.UpdateDocumentWithReceipt("t1", "emp-b", "cmd-hijack-1", okHitsA[0].DocumentID, "Hacked", "hacked", 1); err == nil {
		t.Fatal("K05 PRIVILEGE ESCALATION: emp-b updated restricted Doc A!")
	}
	if err := store.ArchiveDocument("t1", "emp-b", okHitsA[0].DocumentID); err == nil {
		t.Fatal("K05 PRIVILEGE ESCALATION: emp-b archived restricted Doc A!")
	}

	// K02 EXACT REPRO: Full snapshot no longer includes Doc A -> Doc A is deleted so emp-a no longer sees it!
	onlyBSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"documents":[{"external_doc_id":"fs-b","title":"Doc B","content":"beta_only_public_note","allowed_users":["emp-b"]}]}`))
	}))
	defer onlyBSrv.Close()
	if _, err := store.SyncRemoteSource(context.Background(), "t1", src.ID, 512, 64, &HTTPRemoteSourceConnector{Endpoint: onlyBSrv.URL}); err != nil {
		t.Fatal(err)
	}
	goneHits, err := store.SearchDocuments("t1", "emp-a", "alpha_only_secret_token")
	if err != nil || len(goneHits) != 0 {
		t.Fatalf("K02 expected disappeared Doc A to be removed, got hits=%+v err=%v", goneHits, err)
	}

	// K01 EXACT REPRO: Connector returns HTTP 200 {"status":"ok"} WITHOUT documents -> MUST fail and preserve existing Doc B!
	badPayloadSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer badPayloadSrv.Close()
	if stBad, err := store.SyncRemoteSource(context.Background(), "t1", src.ID, 512, 64, &HTTPRemoteSourceConnector{Endpoint: badPayloadSrv.URL}); err == nil || stBad.Status != "failed" {
		t.Fatalf("K01 expected failed sync on missing documents field, got %+v err=%v", stBad, err)
	}
	stillThere, err := store.SearchDocuments("t1", "emp-b", "beta_only_public_note")
	if err != nil || len(stillThere) != 1 {
		t.Fatalf("K01 DATA LOSS: Doc B was wiped by malformed snapshot! hits=%+v err=%v", stillThere, err)
	}

	// K02 EXACT REPRO: AllowedUsers containing only whitespace ["   ", ""] MUST deny access even with source read permission!
	_ = store.GrantSourcePermission("t1", src.ID, "emp-c", PermRead)
	blankACLSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"documents":[{"external_doc_id":"fs-blank","title":"Blank ACL","content":"whitespace_acl_secret","allowed_users":["   ",""]}]}`))
	}))
	defer blankACLSrv.Close()
	if _, err := store.SyncRemoteSource(context.Background(), "t1", src.ID, 512, 64, &HTTPRemoteSourceConnector{Endpoint: blankACLSrv.URL}); err != nil {
		t.Fatal(err)
	}
	if blankHits, _ := store.SearchDocuments("t1", "emp-c", "whitespace_acl_secret"); len(blankHits) != 0 {
		t.Fatalf("K02 PRIVILEGE ESCALATION: whitespace-only ACL allowed emp-c! hits=%+v", blankHits)
	}

	// K03 EXACT REPRO: Personal source MUST reject enterprise remote sync!
	psp, err := store.CreateSpace(KnowledgeSpace{TenantID: "t1", OwnerUserID: "emp-a", Kind: SpaceKindPersonal, Name: "A Personal"})
	if err != nil {
		t.Fatal(err)
	}
	psrc, err := store.CreateSource(KnowledgeSource{TenantID: "t1", SpaceID: psp.ID, OwnerUserID: "emp-a", Kind: SourceKindPersonal, Name: "A Notes"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SyncRemoteSource(context.Background(), "t1", psrc.ID, 512, 64, &HTTPRemoteSourceConnector{Endpoint: onlyBSrv.URL}); err != ErrForbidden {
		t.Fatalf("K03 expected ErrForbidden syncing personal source, got %v", err)
	}

	// K05 EXACT REPRO: Stale suggestion (created on v1) MUST conflict after doc is updated to v2!
	pdoc, err := store.UpsertDocument("t1", psrc.ID, "p-1", "Draft", "v1 content")
	if err != nil {
		t.Fatal(err)
	}
	sug, err := store.CreateSuggestion("t1", "emp-a", pdoc.ID, "v1 suggestion text")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpdateDocumentWithReceipt("t1", "emp-a", "cmd-v2", pdoc.ID, "Draft", "v2 newer content", pdoc.Version); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReviewSuggestion("t1", "emp-a", sug.ID, "accepted"); err != ErrConflict {
		t.Fatalf("K05 expected ErrConflict accepting stale suggestion on newer doc version, got %v", err)
	}
	gotDoc, err := store.GetDocumentForUser("t1", "emp-a", pdoc.ID)
	if err != nil || gotDoc.Content != "v2 newer content" {
		t.Fatalf("K05 expected v2 newer content preserved, got %+v err=%v", gotDoc, err)
	}
}
