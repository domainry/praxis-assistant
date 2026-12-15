package recording

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

func TestReviewVoiceReferenceRequiresAgreementInBothOrders(t *testing.T) {
	const tenant, owner = "tenant", "owner"
	store := &Store{root: t.TempDir()}
	audio := func(id string, value byte) recording.AnalysisInput {
		t.Helper()
		key := digest(id)
		dir := filepath.Join(store.ownerDirectory(tenant, owner), key)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		const samples = 8 * recording.PCMSampleRate
		wav := append(captureWAVHeader(samples), bytes.Repeat([]byte{value, 0}, samples)...)
		if err := os.WriteFile(filepath.Join(dir, "normalized.wav"), wav, 0600); err != nil {
			t.Fatal(err)
		}
		return recording.AnalysisInput{RecordingID: id, AudioOwner: owner, StorageKey: key, WAVBytes: int64(len(wav)), DurationMS: 8000}
	}
	source := recording.VoiceReferenceAudio{AnalysisInput: audio("enrolled", 1), Probe: recording.VoiceProbe{SegmentID: "a", EndMS: 7000}}
	input := recording.VoiceprintInput{AnalysisInput: audio("current", 2), SpeakerClustering: "fixture"}
	ref := recording.VoiceMatchReference{RecordingID: source.RecordingID, Model: recording.ModelSnapshot{ID: "cam++", Revision: "v1"},
		QualityRevision: voiceSelectionRevision("v1", input.SpeakerClustering)}
	ranked := recording.VoiceMatchResult{CheckReference: true, Best: recording.VoiceReferenceScore{Reference: ref}, Probe: recording.VoiceProbe{SegmentID: "b", StartMS: 1000, EndMS: 4000}}

	for _, tc := range []struct {
		name      string
		conflicts []bool
		want      bool
	}{
		{"no conflict", []bool{false}, false},
		{"one direction only", []bool{true, false}, false},
		{"both directions", []bool{true, true}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := int(calls.Add(1)) - 1
				if n >= len(tc.conflicts) {
					t.Error("unexpected extra request")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				a, b := bytes.Repeat([]byte{1, 0}, 5*recording.PCMSampleRate), bytes.Repeat([]byte{2, 0}, 3*recording.PCMSampleRate)
				split := "80000"
				if n > 0 {
					a, b = b, a
					split = "48000"
				}
				body, err := io.ReadAll(r.Body)
				if err != nil || r.URL.Path != "/v1/voice-confirmation" || r.Header.Get("X-Voice-Confirmation-Samples") != split ||
					len(body) < recording.WAVHeaderBytes || !bytes.Equal(body[recording.WAVHeaderBytes:], append(a, b...)) {
					t.Error("expected two bounded audio excerpts in the requested order")
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"version": 1, "confirmation_revision": 2, "model": "cam++", "model_revision": "v1", "quality_version": "v1", "conflict": tc.conflicts[n]})
			}))
			defer server.Close()
			inference, err := newInference(server.URL, "")
			if err != nil {
				t.Fatal(err)
			}
			got, err := store.ReviewVoiceReference(t.Context(), inference, tenant, "job", input, ranked, source)
			if err != nil || got != tc.want || int(calls.Load()) != len(tc.conflicts) {
				t.Fatalf("conflict=%v calls=%d err=%v", got, calls.Load(), err)
			}
		})
	}
}
