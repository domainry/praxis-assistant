package recording

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
	"time"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

const voiceReferenceBatch = 128

func loadMatchProfile(path string) (*recording.VoiceMatchProfile, error) {
	if path == "" {
		return nil, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open configured voice match calibration: %w", err)
	}
	defer file.Close()
	decoder := json.NewDecoder(io.LimitReader(file, 16<<10))
	decoder.DisallowUnknownFields()
	var profile recording.VoiceMatchProfile
	if err := decoder.Decode(&profile); err != nil || !profile.Valid() || decoder.Decode(new(json.RawMessage)) != io.EOF {
		return nil, fmt.Errorf("invalid voice match calibration profile")
	}
	return &profile, nil
}

func (s *Store) MatchVoice(ctx context.Context, inference *Inference, tenant, jobID string, input recording.VoiceMatchInput) (recording.VoiceMatchResult, error) {
	ctx = withInferenceRecording(ctx, input.RecordingID)
	if len(input.References) == 0 {
		return recording.VoiceMatchResult{Status: recording.VoiceUnknown, FailureCode: recording.VoiceGalleryEmpty}, nil
	}
	track, err := s.measureVoiceprintTrack(ctx, inference, tenant, jobID, input.VoiceprintInput, true)
	if err != nil {
		return recording.VoiceMatchResult{}, err
	}
	defer track.Clear()
	probe := track.Best
	scores := make([]recording.VoiceReferenceScore, 0, len(input.References))
	for offset := 0; offset < len(input.References); offset += voiceReferenceBatch {
		refs := input.References[offset:min(offset+voiceReferenceBatch, len(input.References))]
		matched, err := s.compareVoiceBatch(ctx, inference, tenant, jobID, probe.Measurement, track.Probes, refs, len(input.References) <= voiceReferenceBatch && inference.matchProfile == nil)
		if err != nil {
			return recording.VoiceMatchResult{}, err
		}
		scores = append(scores, matched...)
	}
	if len(scores) == 0 {
		return recording.VoiceMatchResult{Status: recording.VoiceUnknown, FailureCode: recording.VoiceMatchModelMismatch, Probe: probe.Probe}, nil
	}
	ranked := recording.RankVoiceScores(scores, probe.Probe, probe.Measurement.QualityRevision, inference.matchProfile)
	ranked.CheckReference = ranked.CanCheckReference(probe.Measurement, inference.matchProfile)
	return ranked, nil
}

func (s *Store) compareVoiceBatch(ctx context.Context, inference *Inference, tenant, job string, probe recording.VoiceMeasurement, probes [][]float64, refs []recording.VoiceMatchReference, review bool) ([]recording.VoiceReferenceScore, error) {
	vectors := make([][]float64, 0, len(refs))
	compatible := make([]recording.VoiceMatchReference, 0, len(refs))
	defer func() {
		for _, vector := range vectors {
			clear(vector)
		}
	}()
	for _, reference := range refs {
		if reference.Model != probe.Model {
			continue
		}
		value, err := s.openVoiceVector(tenant, reference)
		if err != nil {
			return nil, inferenceFailure(recording.VoiceVaultUnavailable, "无法读取授权声纹。")
		}
		vectors = append(vectors, value)
		compatible = append(compatible, reference)
	}
	if len(vectors) == 0 {
		return nil, nil
	}
	var groups []int
	if review {
		groups = reviewGroups(compatible, probe.QualityRevision)
	}
	probeBatch := probes
	if len(probeBatch) == 0 {
		probeBatch = [][]float64{probe.Coefficients}
	}
	contacts := make([]string, len(compatible))
	for i, ref := range compatible {
		contacts[i] = ref.ContactID
	}
	output, err := inference.compareVoiceProbes(ctx, job, probeBatch, vectors, groups, contacts)
	if err != nil {
		return nil, err
	}
	scores := make([]recording.VoiceReferenceScore, len(output.Scores))
	for i, score := range output.Scores {
		reference := compatible[i]
		reference.SealedVector = ""
		scores[i] = recording.VoiceReferenceScore{Reference: reference, Score: score}
		if output.ReviewScores != nil {
			scores[i].ReviewScore = &output.ReviewScores[i]
		}
		if output.ASNormScores != nil {
			scores[i].ASNormScore = &output.ASNormScores[i]
		}
	}
	return scores, nil
}

func (s *Store) openVoiceVector(tenant string, reference recording.VoiceMatchReference) ([]float64, error) {
	box, err := s.voiceVectorCipher()
	if err != nil {
		return nil, err
	}
	protected, err := base64.StdEncoding.Strict().DecodeString(reference.SealedVector)
	if err != nil {
		return nil, err
	}
	plain, err := box.Open(nil, nil, protected, voiceVectorScope(tenant, reference.EnrollmentID))
	defer clear(plain)
	if err != nil || len(plain)%4 != 0 || !recording.ValidVoiceprintDimensions(len(plain)/4) {
		return nil, fmt.Errorf("invalid protected voice vector")
	}
	value := make([]float64, len(plain)/4)
	for i := range value {
		value[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(plain[i*4:])))
	}
	return value, nil
}

// Only a complete gallery can be reviewed together. Give the inference service
// ephemeral group numbers and keep recording/contact identifiers local.
func reviewGroups(refs []recording.VoiceMatchReference, quality string) []int {
	type source struct{ contact, recording string }
	seen := make(map[source]bool)
	ids := make(map[string]int)
	counts := make(map[string]int)
	groups := make([]int, len(refs))
	repeated := 0
	for i, ref := range refs {
		key := source{ref.ContactID, ref.RecordingID}
		if key.contact == "" || key.recording == "" || seen[key] || quality == "" || ref.QualityRevision != quality {
			return nil
		}
		seen[key] = true
		if counts[key.contact] == 0 {
			ids[key.contact] = len(ids)
		}
		counts[key.contact]++
		if counts[key.contact] == 2 {
			repeated++
		}
		groups[i] = ids[key.contact]
	}
	if repeated < 2 {
		return nil
	}
	return groups
}

type voiceComparison struct {
	Version      int       `json:"version"`
	Scores       []float64 `json:"scores"`
	ReviewScores []float64 `json:"review_scores"`
	ASNormScores []float64 `json:"as_norm_scores"`
}

func (i *Inference) compareVoice(ctx context.Context, jobID string, probe []float64, vectors [][]float64, groups []int) (*voiceComparison, error) {
	return i.compareVoiceProbes(ctx, jobID, [][]float64{probe}, vectors, groups, nil)
}

func (i *Inference) compareVoiceProbes(ctx context.Context, jobID string, probes [][]float64, vectors [][]float64, groups []int, contacts []string) (_ *voiceComparison, err error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var reqBody any
	if len(probes) > 1 {
		reqBody = struct {
			Version           int         `json:"version"`
			Probes            [][]float64 `json:"probes"`
			References        [][]float64 `json:"references"`
			Groups            []int       `json:"reference_groups,omitempty"`
			ReferenceContacts []string    `json:"reference_contacts,omitempty"`
		}{Version: 1, Probes: probes, References: vectors, Groups: groups, ReferenceContacts: contacts}
	} else {
		var single []float64
		if len(probes) == 1 {
			single = probes[0]
		}
		reqBody = struct {
			Version           int         `json:"version"`
			Probe             []float64   `json:"probe"`
			References        [][]float64 `json:"references"`
			Groups            []int       `json:"reference_groups,omitempty"`
			ReferenceContacts []string    `json:"reference_contacts,omitempty"`
		}{Version: 1, Probe: single, References: vectors, Groups: groups, ReferenceContacts: contacts}
	}
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}
	defer clear(payload)
	address := strings.TrimSuffix(i.endpoint, "/v1/transcribe") + "/v1/voice-match"
	request, err := i.newRequest(ctx, voiceMatchOperation, address, jobID, "application/json", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	started := time.Now()
	defer func() { inferenceCallFinished(request, voiceMatchOperation, jobID, started, err) }()
	response, err := i.client.Do(request)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			failure := recording.PublicFailure(recording.CodeInferenceTimeout)
			return nil, &failure
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, inferenceFailure(recording.VoiceMatchUnavailable, "声纹比对服务暂不可用。")
	}
	defer response.Body.Close()
	if err := inferenceAuthFailure(response.StatusCode); err != nil {
		return nil, err
	}
	if response.StatusCode == http.StatusGatewayTimeout {
		failure := recording.PublicFailure(recording.CodeInferenceTimeout)
		return nil, &failure
	}
	if response.StatusCode != http.StatusOK {
		return nil, inferenceFailure(recording.VoiceMatchUnavailable, "声纹比对服务拒绝了请求。")
	}
	var output voiceComparison
	decoder := json.NewDecoder(io.LimitReader(response.Body, 16<<10))
	if err := decoder.Decode(&output); err != nil || output.Version != 1 || len(output.Scores) != len(vectors) ||
		(output.ReviewScores != nil && (groups == nil || len(output.ReviewScores) != len(vectors))) ||
		(output.ASNormScores != nil && len(output.ASNormScores) != len(vectors)) {
		return nil, inferenceFailure(recording.VoiceMatchUnavailable, "声纹比对结果无效。")
	}
	for _, values := range [][]float64{output.Scores, output.ReviewScores} {
		for _, score := range values {
			if math.IsNaN(score) || score < -1 || score > 1 {
				return nil, inferenceFailure(recording.VoiceMatchUnavailable, "声纹比对分数无效。")
			}
		}
	}
	for _, score := range output.ASNormScores {
		if math.IsNaN(score) || math.IsInf(score, 0) {
			return nil, inferenceFailure(recording.VoiceMatchUnavailable, "声纹比对分数无效。")
		}
	}
	return &output, nil
}
