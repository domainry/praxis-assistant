package recording

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

// Freeze the enrollment and match windows from the workbench. Re-clustering a
// short excerpt would change the probe and obscure the reference check.
func TestReferenceReviewWithAISHELL4(t *testing.T) {
	root := os.Getenv("RECORDER_TEST_AISHELL4_REFERENCE_DIR")
	if root == "" {
		t.Skip("set RECORDER_TEST_AISHELL4_REFERENCE_DIR to the three public workbench WAV files")
	}
	t.Setenv("APP_ENV", "development")
	t.Setenv("RECORDER_VOICEPRINT_KEY", "")
	t.Setenv("RECORDER_VOICEPRINT_KEY_FILE", "")
	const tenant, owner, clustering = "tenant", "owner", "aishell4-workbench"
	store := &Store{root: filepath.Join(t.TempDir(), "audio")}
	inference, err := InferenceFromEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	if inference.matchProfile != nil {
		t.Fatal("this fixture requires uncalibrated reference ranking")
	}
	audio := func(id, checksum string, duration int64) recording.AnalysisInput {
		t.Helper()
		wav, err := os.ReadFile(filepath.Join(root, id+".wav"))
		if err != nil {
			t.Fatal(err)
		}
		if fmt.Sprintf("%x", sha256.Sum256(wav)) != checksum {
			t.Fatalf("unexpected fixture %s", id)
		}
		dir := filepath.Join(store.ownerDirectory(tenant, owner), checksum)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "normalized.wav"), wav, 0600); err != nil {
			t.Fatal(err)
		}
		return recording.AnalysisInput{RecordingID: id, AudioOwner: owner, StorageKey: checksum, WAVBytes: int64(len(wav)), DurationMS: duration}
	}
	var refs []recording.VoiceMatchReference
	sources := map[string]recording.VoiceReferenceAudio{}
	for _, item := range []struct {
		id, sha              string
		duration, start, end int64
	}{
		{"005-F", "8c65a8cd336147ef39ce3e1e6e16b08a6b2410c14a6c55012ac4d7ddbfedf755", 4800, 110, 4705},
		{"004-F", "d6eae87c767d24c446a26ef4a5d6c54dc79ceebebc9c4778b62fffdd3c8acc82", 11585, 3850, 11455},
	} {
		probe := recording.VoiceProbe{SegmentID: item.id, StartMS: item.start, EndMS: item.end}
		input := recording.VoiceprintInput{AnalysisInput: audio(item.id, item.sha, item.duration), Probes: []recording.VoiceProbe{probe}, SpeakerClustering: clustering}
		sample, err := store.ExtractVoiceprint(t.Context(), inference, tenant, item.id, input)
		if err != nil {
			t.Fatal(err)
		}
		refs = append(refs, recording.VoiceMatchReference{EnrollmentID: item.id, RecordingID: item.id, EmbeddingID: "vector-" + item.id, ContactID: item.id,
			Model: sample.Measurement.Model, QualityRevision: sample.Measurement.QualityRevision, SealedVector: sample.Vector})
		sources[item.id] = recording.VoiceReferenceAudio{AnalysisInput: input.AnalysisInput, Probe: sample.Probe}
	}
	scene := audio("scene", "312200ebf5c9ea71299479cb85f87e6c00d2741a00deb9411357984bf2d60804", 345000)
	for _, item := range []struct {
		speaker, leader string
		start, end      int64
		conflict        bool
	}{
		{"005-F", "005-F", 76850, 79310, false},
		{"004-F", "004-F", 93880, 100100, false},
		{"006-F", "004-F", 159430, 166270, true},
	} {
		t.Run(item.speaker, func(t *testing.T) {
			probe := recording.VoiceProbe{SegmentID: "probe-" + item.speaker, StartMS: item.start, EndMS: item.end}
			input := recording.VoiceprintInput{AnalysisInput: scene, SpeakerClustering: clustering, Probes: []recording.VoiceProbe{probe}}
			ranked, err := store.MatchVoice(t.Context(), inference, tenant, item.speaker, recording.VoiceMatchInput{VoiceprintInput: input, References: refs})
			if err != nil {
				t.Fatal(err)
			}
			leader := ranked.Best.Reference.ContactID
			if !ranked.CheckReference || ranked.Status != recording.VoiceReference || leader != item.leader {
				t.Fatalf("leader=%q status=%s review=%v", leader, ranked.Status, ranked.CheckReference)
			}
			conflict, err := store.ReviewVoiceReference(t.Context(), inference, tenant, item.speaker, input, ranked, sources[leader])
			if err != nil || conflict != item.conflict {
				t.Fatalf("conflict=%v err=%v", conflict, err)
			}
			t.Logf("reference=%s score=%.5f conflict=%v", leader, ranked.Best.Score, conflict)
		})
	}
}
