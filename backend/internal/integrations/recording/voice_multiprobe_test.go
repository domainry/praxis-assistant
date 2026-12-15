package recording

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCompareVoiceSendsMultiProbeArrayAndSingleProbeBackwardsCompat(t *testing.T) {
	var seen map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		seen = map[string]any{}
		if err := json.NewDecoder(r.Body).Decode(&seen); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		_ = json.NewEncoder(w).Encode(voiceComparison{
			Version:      1,
			Scores:       []float64{0.91},
			ASNormScores: []float64{4.2},
		})
	}))
	defer server.Close()

	inf := &Inference{
		endpoint: server.URL + "/v1/transcribe",
		client:   server.Client(),
	}

	// 1. Multi-segment probes (>1) must send "probes" array
	v1 := make([]float64, 384)
	v2 := make([]float64, 384)
	v1[0], v2[0] = 1, 1
	ref := make([]float64, 384)
	ref[0] = 1

	out, err := inf.compareVoiceProbes(t.Context(), "job-multi", [][]float64{v1, v2}, [][]float64{ref}, nil, []string{"contact-1"})
	if err != nil {
		t.Fatalf("multi-probe compareVoice: %v", err)
	}
	if len(out.Scores) != 1 || out.Scores[0] != 0.91 {
		t.Fatalf("unexpected scores: %+v", out)
	}
	probesField, ok := seen["probes"].([]any)
	if !ok || len(probesField) != 2 {
		t.Fatalf("expected 'probes' array of length 2, got %+v", seen)
	}
	if _, hasSingle := seen["probe"]; hasSingle {
		t.Fatalf("must not send single 'probe' when sending 'probes': %+v", seen)
	}

	// 2. Single probe (==1) must remain backwards-compatible and send "probe"
	if _, err := inf.compareVoiceProbes(t.Context(), "job-single", [][]float64{v1}, [][]float64{ref}, nil, []string{"contact-1"}); err != nil {
		t.Fatalf("single-probe compareVoice: %v", err)
	}
	if _, hasSingle := seen["probe"]; !hasSingle {
		t.Fatalf("expected single 'probe' field for 1 vector, got %+v", seen)
	}
}
