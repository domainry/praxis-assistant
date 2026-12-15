package recording

import (
	"bytes"
	"encoding/json"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type noteChunkRequest struct {
	body     []byte
	lines    []noteModelLine
	sections []noteEvidenceSection
}

func (m *NoteModel) prepareNoteRequest(chunk []recording.NoteSourceLine, participants []noteModelParticipant, refs map[string]int, retryEvidence bool, template ...string) (noteChunkRequest, error) {
	var prepared noteChunkRequest
	prompt, outputBudget := noteProviderPrompt, 2800
	var format noteModelResponseFormat
	if retryEvidence {
		prepared.lines = extractiveNoteLines(chunk, refs)
		if len(prepared.lines) == 0 {
			return prepared, nil
		}
		prepared.sections = noteEvidenceSections(prepared.lines)
		prompt, outputBudget = noteEvidenceRetryPrompt, 240
		format = extractiveNoteFormat(prepared.sections)
	} else {
		prepared.lines = noteModelLines(chunk, refs)
		format = noteResultFormat(len(prepared.lines), len(participants))
	}
	formatID := "general"
	if len(template) > 0 {
		formatID = template[0]
	}
	prompt += "\n\n【整理要求】\n" + recording.NoteTemplateGuidance(formatID)
	payload, err := encodeNoteJSON(struct {
		Lines        []noteModelLine        `json:"transcript"`
		Participants []noteModelParticipant `json:"participants"`
		Sections     []noteEvidenceSection  `json:"sections,omitempty"`
	}{prepared.lines, participants, prepared.sections})
	if err != nil {
		return noteChunkRequest{}, noteModelFailure(recording.CodeNoteGenerationInvalid)
	}
	prepared.body, err = encodeNoteJSON(noteModelRequest{
		Model: m.model, MaxCompletionTokens: outputBudget, ResponseFormat: format,
		Messages: []noteModelMessage{{Role: "system", Content: prompt}, {Role: "user", Content: string(payload)}},
	})
	if err != nil {
		return noteChunkRequest{}, noteModelFailure(recording.CodeNoteGenerationInvalid)
	}
	return prepared, nil
}

func encodeNoteJSON(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte{'\n'}), nil
}

func (m *NoteModel) fitNoteRequests(chunks [][]recording.NoteSourceLine, participants []noteModelParticipant, refs map[string]int, template ...string) ([][]recording.NoteSourceLine, error) {
	fitted := make([][]recording.NoteSourceLine, 0, len(chunks))
	var addChunk func([]recording.NoteSourceLine) error
	addChunk = func(chunk []recording.NoteSourceLine) error {
		if len(fitted) == maxNoteChunks {
			return noteModelFailure(recording.CodeNoteGenerationBudget)
		}
		regular, err := m.prepareNoteRequest(chunk, participants, refs, false, template...)
		if err != nil {
			return err
		}
		if len(regular.body) <= maxNoteRequest {
			// A single original fragment cannot be split without changing its evidence.
			if len(chunk) == 1 {
				fitted = append(fitted, chunk)
				return nil
			}
			retry, err := m.prepareNoteRequest(chunk, participants, refs, true, template...)
			if err != nil {
				return err
			}
			if len(retry.body) <= maxNoteRequest {
				fitted = append(fitted, chunk)
				return nil
			}
		}
		if len(chunk) == 1 {
			return noteModelFailure(recording.CodeNoteGenerationBudget)
		}
		middle := noteRequestSplitPoint(chunk)
		if err := addChunk(chunk[:middle]); err != nil {
			return err
		}
		return addChunk(chunk[middle:])
	}
	for _, chunk := range chunks {
		if err := addChunk(chunk); err != nil {
			return nil, err
		}
	}
	return fitted, nil
}

func noteRequestSplitPoint(chunk []recording.NoteSourceLine) int {
	middle := len(chunk) / 2
	for start := 0; start < len(chunk); {
		end, _ := noteSourceGroup(chunk, start)
		if end >= middle {
			if start > 0 && (end == len(chunk) || middle-start <= end-middle) {
				return start
			}
			if end < len(chunk) {
				return end
			}
			break
		}
		start = end
	}
	return middle
}
