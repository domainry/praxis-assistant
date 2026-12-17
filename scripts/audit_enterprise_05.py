"""Run the fifth Enterprise audit on local fixtures. No service deployment required."""
import json
import os
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory

PROJECTS = Path(__file__).resolve().parents[2]

KNOWLEDGE = r'''
package knowledge

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAudit05Knowledge(t *testing.T) {
	s, err := NewStore(t.TempDir() + "/audit.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	sp, err := s.CreateSpace(KnowledgeSpace{TenantID: "t", Kind: SpaceKindEnterprise, OwnerUserID: "admin", Name: "Wiki"})
	if err != nil {
		t.Fatal(err)
	}
	src, err := s.CreateSource(KnowledgeSource{TenantID: "t", SpaceID: sp.ID, Kind: SourceKindFeishu, Name: "docs"})
	if err != nil {
		t.Fatal(err)
	}
	sync := func(payload string) error {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, payload) }))
		defer srv.Close()
		_, e := s.SyncRemoteSource(context.Background(), "t", src.ID, 512, 64, &HTTPRemoteSourceConnector{Endpoint: srv.URL})
		return e
	}
	good := `{"documents":[{"external_doc_id":"a","title":"A","content":"marker","allowed_users":["reader"]}]}`
	for _, test := range []struct{ name, payload string }{
		{"missing", `{"status":"unavailable"}`}, {"partial", `{"documents":[],"has_more":true}`},
		{"invalidRecord", `{"documents":[{}]}`},
		{"duplicateID", `{"documents":[{"external_doc_id":"a","content":"first","allowed_users":["reader"]},{"external_doc_id":"a","content":"second","allowed_users":["other"]}]}`},
	} {
		t.Run("K01_"+test.name, func(t *testing.T) {
			if e := sync(good); e != nil {
				t.Fatal(e)
			}
			e := sync(test.payload)
			hits, readErr := s.SearchDocuments("t", "reader", "marker")
			if readErr != nil || e == nil || len(hits) != 1 {
				t.Errorf("sync error=%v, prior hits=%d (want 1), read error=%v", e, len(hits), readErr)
			}
		})
	}
	t.Run("K02_inactive_source", func(t *testing.T) {
		if e := sync(good); e != nil {
			t.Fatal(e)
		}
		if _, e := s.db.Exec("UPDATE knowledge_sources SET status='inactive' WHERE id=?", src.ID); e != nil {
			t.Fatal(e)
		}
		hits, e := s.SearchDocuments("t", "reader", "marker")
		if len(hits) > 0 {
			t.Errorf("inactive source still returns %d hits, err=%v", len(hits), e)
		}
	})
	personal, err := s.CreateSource(KnowledgeSource{TenantID: "t", SpaceID: sp.ID, Kind: SourceKindPersonal, OwnerUserID: "alice", Name: "mine"})
	if err == nil {
		t.Run("K03_personal_owner", func(t *testing.T) {
			doc, e := s.UpsertDocument("t", personal.ID, "note", "Draft", "fixture")
			if e != nil {
				t.Fatal(e)
			}
			_, owner := s.GetDocumentForUser("t", "alice", doc.ID)
			_, admin := s.GetDocumentForUser("t", "admin", doc.ID)
			if owner != nil || admin == nil {
				t.Errorf("source owner read=%v, enterprise space owner read=%v", owner, admin)
			}
		})
	} else if err != ErrForbidden && err != ErrInvalid {
		t.Fatal(err)
	}
	t.Run("K05_command_reuse", func(t *testing.T) {
		api, e := s.CreateSource(KnowledgeSource{TenantID: "t", SpaceID: sp.ID, Kind: SourceKindAPIPush, Name: "two docs"})
		if e != nil {
			t.Fatal(e)
		}
		if e = s.GrantSourcePermission("t", api.ID, "author", PermWrite); e != nil {
			t.Fatal(e)
		}
		for _, key := range []string{"one", "two"} {
			doc, e := s.UpsertDocument("t", api.ID, key, key, "old")
			if e != nil {
				t.Fatal(e)
			}
			receipt, e := s.UpdateDocumentWithReceipt("t", "author", "same-command", doc.ID, key, "new", doc.Version)
			if key == "one" && e != nil {
				t.Fatal(e)
			}
			if key == "two" && e == nil {
				got, readErr := s.GetDocumentForUser("t", "author", doc.ID)
				t.Errorf("different document reused command, first receipt=%v replay=%v body=%q err=%v", receipt.DocumentID != doc.ID, receipt.Replayed, got.Content, readErr)
			}
		}
	})
}
'''

PLUGINS = r'''
package governance

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestAudit05Plugins(t *testing.T) {
	s, e := NewStore(t.TempDir() + "/audit.db")
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	t.Run("P01_deleted_after_refresh", func(t *testing.T) {
		entry, e := s.UpsertCatalogEntry("t", "admin", "", "seed", CatalogEntry{PluginKey: "custom_a", Name: "Custom", Kind: KindMCP, Status: StatusApproved, AllowedTools: []string{"list"}})
		if e != nil {
			t.Fatal(e)
		}
		req, e := s.CreateRequest("t", "member", "", "submit", PluginAccessRequest{PluginKey: entry.PluginKey, Name: "Custom", Kind: KindMCP, Justification: "fixture"})
		if e != nil {
			t.Fatal(e)
		}
		if e = s.DeleteCatalogEntry("t", "admin", "", "delete", entry.PluginKey); e != nil {
			t.Fatal(e)
		}
		_, e = s.ReviewRequest("t", "admin", "", "review", req.ID, "approved", "ok", []string{"list"}, 0)
		after, _ := s.GetCatalogEntry("t", entry.PluginKey)
		if e == nil || after != nil {
			t.Errorf("submitted revision 0 after deletion, approval=%v, recreated=%v", e, after != nil)
		}
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		if r.URL.Path != "" {
			raw, _ := json.Marshal(map[string]any{"Path": r.URL.Path, "Header": r.Header, "Body": string(body)})
			if err := os.WriteFile(os.Getenv("AUDIT_FIXTURE")+"/request.json", raw, 0600); err != nil {
				t.Error(err)
			}
		}
		fmt.Fprint(w, `{"id":"fixture","model":"audit","choices":[{"message":{"content":"{\"risk_level\":\"low\",\"purpose\":\"demo\",\"evidence_refs\":[\"SKILL.md\"]}"}}],"usage":{"prompt_tokens":42,"completion_tokens":9}}`)
	}))
	defer srv.Close()
	a := testRuntimeAnalyzer(t, srv.URL, "t")
	t.Run("P03_capture", func(t *testing.T) {
		for _, key := range []string{"", "audit-route"} {
			t.Setenv("PRAXIS_LLM_GATEWAY_ROUTE", key)
			_, err := a.Analyze(context.Background(), "t", PackageManifest{PluginKey: "sample"}, StaticScanReport{Passed: true}, nil, "")
			if err != nil {
				t.Fatal(err)
			}
			dir := os.Getenv("AUDIT_FIXTURE")
			if err = os.Rename(dir+"/request.json", dir+"/"+key+"-capture.json"); err != nil {
				t.Fatal(err)
			}
		}
	})
	t.Run("P04_recreated_catalog", func(t *testing.T) {
		entry := CatalogEntry{PluginKey: "sample", Name: "first", Kind: KindSkill, Status: StatusApproved}
		old, err := s.UpsertCatalogEntry("t", "admin", "", "seed", entry)
		if err != nil {
			t.Fatal(err)
		}
		raw := buildTestZip(t, map[string]string{"SKILL.md": "name: Sample\nplugin_key: sample\nversion: 1.0.0\ndescription: demo"})
		v, err := s.UploadPackageVersion(context.Background(), "t", "author", "", "upload", KindSkill, raw, "notify")
		if err != nil {
			t.Fatal(err)
		}
		v, err = s.AnalyzePackageVersion(context.Background(), "t", "analyzer", "analyze", v.ID, nil, a)
		if err != nil || v.Status != VersionAnalyzed {
			t.Fatal(v.Status, err)
		}
		if err = s.DeleteCatalogEntry("t", "admin", "", "del", entry.PluginKey); err != nil {
			t.Fatal(err)
		}
		entry.Name = "replacement"
		fresh, err := s.UpsertCatalogEntry("t", "admin", "", "new", entry)
		if err != nil {
			t.Fatal(err)
		}
		approved, err := s.ReviewPackageVersion("t", "admin", "", "approve", v.ID, "approved", "fixture", []string{"praxis_tenant_administrator"})
		if err == nil {
			current, lookupErr := s.GetCatalogEntry("t", entry.PluginKey)
			if lookupErr != nil || current == nil {
				t.Fatal("cannot read back catalog", lookupErr)
			}
			t.Errorf("old revision=%d new revision=%d old approval=%s active version=%s", old.Revision, fresh.Revision, approved.Status, current.ActiveVersion)
		}
	})
}
'''
GATEWAY = r'''
package modelgateway

import (
	"context"
	"encoding/json"
	domain "github.com/domainry/praxis-llm-gateway/internal/domain/modelgateway"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestAudit05Gateway(t *testing.T) {
	for name, key := range map[string]string{"default": "", "configured": "audit-route"} {
		t.Run("P03_route_"+name, func(t *testing.T) {
			raw, e := os.ReadFile(os.Getenv("AUDIT_FIXTURE") + "/" + key + "-capture.json")
			if e != nil {
				t.Fatal(e)
			}
			var fixture struct {
				Path   string
				Header http.Header
				Body   string
			}
			if e = json.Unmarshal(raw, &fixture); e != nil {
				t.Fatal(e)
			}
			invoked := false
			h := newTestDataPlane(t, &runtimeAuthenticatorStub{principal: validRuntimePrincipal()}, func(_ context.Context, input InvokeInput) (domain.ProviderResult, error) {
				var body struct {Model string `json:"model"`; Max int `json:"max_tokens"`}
                if err:=json.Unmarshal(input.Body,&body);err!=nil || body.Model!=input.RouteKey || body.Max<=0 || input.RouteRevision!="route-1" || input.WorkspaceID!="workspace-a"{
                    t.Fatalf("unexpected invocation model=%s route=%s revision=%s",body.Model,input.RouteKey,input.RouteRevision)
                }
                invoked = true
				return domain.ProviderResult{ReachedProvider: true, HTTPStatus: 200}, nil
			})
			r := httptest.NewRequest(http.MethodPost, fixture.Path, strings.NewReader(fixture.Body))
			r.Header = fixture.Header
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if !invoked {
				t.Errorf("analyzer path %s returned %d before invocation", fixture.Path, w.Code)
			}
		})
	}
}
'''


def main():
    cases = [
        ("recorder", "internal/knowledge", KNOWLEDGE),
        ("plugins", "internal/governance", PLUGINS),
        ("llm-gateway", "internal/httpapi/modelgateway", GATEWAY),
    ]
    failed = False
    with TemporaryDirectory(prefix="praxis-audit05-") as directory:
        tmp = Path(directory)
        env = {k: v for k, v in os.environ.items() if not k.startswith("PRAXIS_")}
        env.update(AUDIT_FIXTURE=directory, GOWORK="off")
        for service, package, code in cases:
            cwd = PROJECTS / ("praxis-" + service) / "backend"
            overlay = tmp / (service + ".json")
            test = tmp / (service + "_test.go")
            test.write_text(code, encoding="utf-8")
            dest = cwd / package / "audit05_overlay_test.go"
            if dest.exists():
                raise FileExistsError(dest)
            overlay.write_text(json.dumps({"Replace": {str(dest): str(test)}}))
            result = subprocess.run(
                ["go", "test", "-count=1", "-timeout=60s", "-v", "-overlay",
                 str(overlay), "-run", "^TestAudit05", "./" + package],
                cwd=cwd, env=env, check=False,
            )
            failed |= result.returncode != 0
    return int(failed)


if __name__ == "__main__":
    raise SystemExit(main())
