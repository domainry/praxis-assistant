package recording

import (
	"encoding/json"
	"os"
	"testing"
)

func TestTrimVoiceProbesRecordedTimelines(t *testing.T) {
	input := os.Getenv("RECORDER_TRIM_TIMELINE_INPUT")
	if input == "" {
		t.Skip("set RECORDER_TRIM_TIMELINE_INPUT for the local voice trim evaluation")
	}
	output := os.Getenv("RECORDER_TRIM_TIMELINE_OUTPUT")
	if output == "" {
		t.Fatal("RECORDER_TRIM_TIMELINE_OUTPUT is required")
	}
	type span struct {
		ID      string `json:"id"`
		Speaker string `json:"speaker"`
		StartMS int64  `json:"start_ms"`
		EndMS   int64  `json:"end_ms"`
	}
	type snapshot struct {
		Duration   int64                   `json:"duration_ms"`
		Transcript []span                  `json:"transcript"`
		Activity   []span                  `json:"activity"`
		Probes     map[string][]VoiceProbe `json:"probes"`
	}
	file, err := os.Open(input)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var cases map[string]snapshot
	if err := json.NewDecoder(file).Decode(&cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("no recorded timelines")
	}
	convert := func(input []span) []VoiceprintSegment {
		result := make([]VoiceprintSegment, 0, len(input))
		for _, item := range input {
			result = append(result, VoiceprintSegment(item))
		}
		return result
	}
	result := make(map[string]map[string][]VoiceProbe, len(cases))
	for id, data := range cases {
		if data.Duration <= 0 {
			t.Fatalf("invalid duration: %s", id)
		}
		transcript, activity := convert(data.Transcript), convert(data.Activity)
		result[id] = make(map[string][]VoiceProbe, len(data.Probes))
		for speaker, probes := range data.Probes {
			result[id][speaker] = TrimVoiceProbes(transcript, activity, speaker, probes, data.Duration)
		}
	}
	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(output, append(encoded, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
}
