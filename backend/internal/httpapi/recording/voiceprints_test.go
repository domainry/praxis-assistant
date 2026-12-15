package recording

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	identity "github.com/domainry/domainry-identity-sdk"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	querypage "github.com/domainry/domainry-runtime/runtime/domain/querypage/model"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type voiceprintLibraryProbe struct {
	runtimeengine.Engine
	key     string
	request runtimeengine.ReadQueryRequest
}

func (p *voiceprintLibraryProbe) Get(_ context.Context, object, id string) (runtimeengine.Record, error) {
	if object != recording.ContactObject || id != "person-a" {
		return runtimeengine.Record{}, recording.ErrInvalidSpeaker
	}
	return runtimeengine.Record{ID: id, Fields: map[string]any{
		recording.FieldVoiceAuthorizedAt: "2026-12-01T00:00:00Z", recording.FieldVoiceConsentEpoch: int64(4),
	}}, nil
}

func (p *voiceprintLibraryProbe) ExecuteReadQuery(_ context.Context, key string, request runtimeengine.ReadQueryRequest) (runtimeengine.ReadQueryResult, error) {
	p.key, p.request = key, request
	return runtimeengine.ReadQueryResult{
		Rows: []map[string]any{{
			recording.FieldID: "sample-a", recording.RecordingID: "recording-a", recording.FieldRecordingTitle: "Test recording",
			recording.FieldRecordingSource: recording.SourceMicrophone,
			recording.FieldSceneName:       "客户拜访", recording.FieldOccasionTitle: "首次拜访", recording.FieldContact: "person-a",
			recording.FieldContactName: "同名联系人", recording.FieldStatus: recording.VoiceRegistered,
			recording.FieldRecordedAt: "1796942400123", recording.FieldOccasionStartsAt: "1796856000000",
			recording.FieldOccasionLocation: "北楼会议室",
			recording.FieldStartMS:          int64(3200), recording.FieldVoiceVector: "sensitive probe must never be returned",
		}},
		PageInfo: runtimeengine.PageInfo{Offset: &querypage.OffsetPageInfo{
			Page: request.Pagination.Number(), PageSize: request.Pagination.PageSize(), HasNext: true,
		}},
	}, nil
}

func TestVoiceprintLibraryUsesAuthorizedFiltersAndRuntimePagination(t *testing.T) {
	engine := &voiceprintLibraryProbe{}
	router := http.NewServeMux()
	mountVoiceprints(router, engine)

	request := func(path string, allowed bool) *http.Request {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		principal := identity.Principal{Known: true, TenantID: "tenant-a", UserID: "owner-a"}
		if allowed {
			principal.AccessBundle = &identity.AccessBundle{
				ContractVersion: identity.CurrentPolicyBundleVersion,
				FunctionGrants:  []identity.FunctionGrant{{Resource: recording.ContactObject, Action: "read", Effect: identity.EffectAllow}},
				DataPolicies: []identity.DataPolicy{{Key: recording.ContactRead, Resource: recording.ContactObject, Action: "read",
					Effect: identity.EffectAllow, DataScopes: []identity.DataScope{identity.DataScopeOwner}}},
			}
		}
		return req.WithContext(identity.WithRequestIdentity(req.Context(), identity.RequestIdentity{Principal: principal}))
	}

	for _, tc := range []struct {
		name, path string
		allowed    bool
		status     int
	}{
		{"no read permission", "/api/voiceprints", false, http.StatusForbidden},
		{"no consent read permission", "/api/contacts/person-a/voiceprints?consent_only=true", false, http.StatusForbidden},
		{"invalid page", "/api/voiceprints?page=0", true, http.StatusBadRequest},
		{"invalid contact", "/api/voiceprints?contact=contains%20spaces", true, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request(tc.path, tc.allowed))
			if response.Code != tc.status || engine.key != "" {
				t.Fatalf("status %d, query %q", response.Code, engine.key)
			}
		})
	}

	consent := httptest.NewRecorder()
	router.ServeHTTP(consent, request("/api/contacts/person-a/voiceprints?consent_only=true", true))
	var summary contactVoiceprintPage
	if err := json.Unmarshal(consent.Body.Bytes(), &summary); err != nil || consent.Code != http.StatusOK ||
		summary.AuthorizedAt <= 0 || summary.Epoch != 4 || summary.Items == nil || len(summary.Items) != 0 ||
		engine.key != "" || consent.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("consent lookup unexpectedly queried samples or lost authorization: %s, %v", consent.Body.String(), err)
	}

	response := httptest.NewRecorder()
	router.ServeHTTP(response, request("/api/voiceprints?page=420&contact=person-a&scene=scene-b&occasion=occasion-c", true))
	want := map[string]any{
		recording.FieldContact: "person-a", recording.FieldScene: "scene-b", recording.FieldOccasion: "occasion-c",
	}
	if response.Code != http.StatusOK || engine.key != recording.VoiceprintsQuery ||
		engine.request.Pagination.Number() != 420 || engine.request.Pagination.PageSize() != pageSize ||
		!reflect.DeepEqual(engine.request.Parameters, want) {
		t.Fatalf("status %d, query %s %+v", response.Code, engine.key, engine.request)
	}
	if response.Header().Get("Cache-Control") != "private, no-store" || strings.Contains(response.Body.String(), "sensitive probe") {
		t.Fatalf("voiceprint response exposes unrelated fields or permits caching")
	}
	var body directoryPage[voiceprintRow]
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || body.Page != 420 || !body.HasNext || len(body.Items) != 1 {
		t.Fatalf("invalid voiceprint page %+v, %v", body, err)
	}
	if item := body.Items[0]; item.ContactID != "person-a" || item.StartMS != 3200 || item.RecordingSource != recording.SourceMicrophone ||
		item.RecordedAt != 1796942400123 || item.OccasionStartsAt != 1796856000000 || item.OccasionLocation != "北楼会议室" {
		t.Fatalf("invalid voiceprint metadata: %+v", item)
	}
}

func TestVoiceprintFailureUsesCanonicalReason(t *testing.T) {
	for _, test := range []struct {
		stored  string
		code    string
		message string
	}{
		{recording.VoiceNoCandidate, recording.VoiceNoCandidate, "标注所在的场合区间没有足够长的单人发言。"},
		{recording.CodeVoiceRangeChanged, recording.CodeVoiceRangeChanged, "采样期间场合边界已变化，可重新保存说话人标注以自动选段。"},
		{"provider returned a private payload", recording.VoiceExtractionFailed, "声纹提取失败，请重试。"},
	} {
		row := projectVoiceprint(map[string]any{recording.FieldStatus: string(recording.Failed), recording.FieldFailure: test.stored})
		if row.FailureCode != test.code || row.FailureMessage != test.message {
			t.Fatalf("failure projection = (%q, %q), want (%q, %q)", row.FailureCode, row.FailureMessage, test.code, test.message)
		}
	}
}
