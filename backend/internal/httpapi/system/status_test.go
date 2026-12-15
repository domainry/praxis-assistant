package system

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStatusReportsComponentHealthAndInferenceDegradation(t *testing.T) {
	t.Setenv("RECORDER_AUDIO_DIR", t.TempDir())
	t.Setenv("RECORDER_INFERENCE_URL", "http://127.0.0.1:1")
	t.Setenv("RECORDER_NOTE_MODEL_ENDPOINT", "")
	t.Setenv("RECORDER_NOTE_MODEL", "")

	mux := http.NewServeMux()
	Mount(mux, nil)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/project/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var body statusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if body.Components["audio_storage"].Status != "ready" {
		t.Fatalf("expected audio_storage ready, got %+v", body.Components["audio_storage"])
	}
	if body.Components["asr"].Status != "failed" {
		t.Fatalf("expected asr failed when inference unreachable, got %+v", body.Components["asr"])
	}
	if body.Components["note_model"].Status != "unconfigured" {
		t.Fatalf("expected note_model unconfigured, got %+v", body.Components["note_model"])
	}
	if body.Status != "ready" {
		t.Fatalf("expected overall status ready so recording save/playback stays usable, got %q", body.Status)
	}
}

func TestStatusReportsInferenceReadyWhenHealthzReturnsOK(t *testing.T) {
	inferenceServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":                 "ok",
			"voiceprint_ready":       true,
			"as_norm_enabled":        true,
			"voice_cohort_size":      385,
			"voice_cohort_languages": []string{"zh", "en", "ja"},
			"asr_model":              "sensevoice-small",
			"asr_language":           "auto",
		})
	}))
	defer inferenceServer.Close()

	t.Setenv("RECORDER_AUDIO_DIR", t.TempDir())
	t.Setenv("RECORDER_INFERENCE_URL", inferenceServer.URL)
	t.Setenv("RECORDER_NOTE_MODEL_ENDPOINT", "https://api.example.com/v1/chat/completions")
	t.Setenv("RECORDER_NOTE_MODEL", "gpt-4o-mini")

	mux := http.NewServeMux()
	Mount(mux, nil)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/project/status", nil))
	var body statusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if body.Components["asr"].Status != "ready" || body.Components["voiceprint"].Status != "ready" {
		t.Fatalf("expected asr and voiceprint ready, got %+v", body.Components)
	}
	if body.Components["note_model"].Status != "ready" {
		t.Fatalf("expected note_model ready, got %+v", body.Components["note_model"])
	}
	if body.EffectiveConfig["asr_model"] != "sensevoice-small" {
		t.Fatalf("expected effective asr_model sensevoice-small, got %+v", body.EffectiveConfig)
	}
}
