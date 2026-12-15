package recording

import (
	_ "embed"
	"strings"

	querymodel "github.com/domainry/domainry-query-sdk/model"
	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

//go:embed transcript_segments.sql
var transcriptSegmentsSQL string

//go:embed transcript_position.sql
var transcriptPositionSQL string

//go:embed transcript_source.sql
var transcriptSourceSQL string

//go:embed transcript_successor.sql
var transcriptSuccessorSQL string

//go:embed transcript_speakers.sql
var transcriptSpeakersSQL string

//go:embed transcript_origins.sql
var transcriptOriginsSQL string

//go:embed occasion_speakers.sql
var occasionSpeakersTemplate string

//go:embed occasion_participants.sql
var occasionParticipantsSQL string

//go:embed contact_occasions.sql
var contactOccasionsTemplate string

//go:embed speech_overlaps_occasion.sql
var speechOverlapsOccasionSQL string

var (
	occasionSpeakersSQL = withSpeechOccasion(occasionSpeakersTemplate, ":occasion")
	contactOccasionsSQL = withSpeechOccasion(contactOccasionsTemplate, "o.record_id")
)

// Both directions use the same speech boundaries. The occasion expression
// comes from the query definition, and request values remain bound parameters.
func withSpeechOccasion(query, occasion string) string {
	predicate := strings.ReplaceAll(speechOverlapsOccasionSQL, "{{occasion}}", occasion)
	return strings.Replace(query, "{{speech_overlaps_occasion}}", predicate, 1)
}

//go:embed contact_speech.sql
var contactSpeechSQL string

//go:embed contact_voiceprints.sql
var contactVoiceprintsSQL string

//go:embed recording_speakers.sql
var recordingSpeakersSQL string

//go:embed speaker_voice_matches.sql
var speakerVoiceMatchesSQL string

//go:embed occasion_ranges.sql
var occasionRangesSQL string

//go:embed occasion_recordings.sql
var occasionRecordingsSQL string

//go:embed person_memories.sql
var personMemoriesSQL string

//go:embed note_summaries.sql
var noteSummariesSQL string

//go:embed note_actions.sql
var noteActionsSQL string

//go:embed note_citation.sql
var noteCitationSQL string

//go:embed note_assignees.sql
var noteAssigneesSQL string

// Optional text filters use COALESCE(parameter, NULL) for their null check.
// Runtime binds each occurrence separately, and PostgreSQL cannot infer the
// type of a placeholder appearing only as a bare IS NULL operand.
func SpeakerReadQueries() []runtimeext.ReadQueryDefinition {
	current := querymodel.Parameter{Key: recording.FieldSuperseded, Type: "boolean", Default: false}
	active := querymodel.Parameter{Key: recording.FieldActive, Type: "boolean", Default: true}
	deleting := querymodel.Parameter{Key: recording.ParamDeletingRecording, Type: "text", Default: string(recording.Deleting)}
	deletingContact := querymodel.Parameter{Key: recording.ParamDeletingContact, Type: "text", Default: string(recording.Deleting)}
	authorizationStart := querymodel.Parameter{Key: recording.ParamAuthorizationStart, Type: "datetime", Default: "1970-01-01T00:00:00Z"}
	sourceCoordinates := []querymodel.Parameter{
		{Key: recording.FieldRecording, Type: "text", Required: true},
		{Key: recording.FieldSegment, Type: "text"}, {Key: recording.FieldStartMS, Type: "integer", Required: true},
	}
	sourcePosition := append(sourceCoordinates, current)
	note := []querymodel.Parameter{
		{Key: recording.FieldRecording, Type: "text", Required: true}, current,
		{Key: recording.NoteRemoved, Type: "text", Default: recording.NoteRemoved},
	}
	return []runtimeext.ReadQueryDefinition{
		{Key: recording.NoteSummariesQuery, Query: querymodel.Schema{SQL: noteSummariesSQL, Parameters: note}},
		{Key: recording.NoteActionsQuery, Query: querymodel.Schema{SQL: noteActionsSQL, Parameters: append(note, deletingContact)}},
		{Key: recording.NoteCitationQuery, Query: querymodel.Schema{
			SQL: noteCitationSQL,
			Parameters: []querymodel.Parameter{
				{Key: recording.FieldRecording, Type: "text", Required: true}, current,
				{Key: "segments", Type: "text", Required: true, List: true},
			},
		}},
		{Key: recording.NoteAssigneesQuery, Query: querymodel.Schema{
			SQL: noteAssigneesSQL,
			Parameters: []querymodel.Parameter{
				{Key: recording.FieldRecording, Type: "text", Required: true}, current,
				{Key: recording.FieldContactStatus, Type: "text", Default: recording.ContactActive},
				{Key: recording.ParamDirectoryKeyword, Type: "text"},
			},
		}},
		{Key: recording.PersonMemoryQuery, Query: querymodel.Schema{
			SQL: personMemoriesSQL,
			Parameters: []querymodel.Parameter{
				{Key: recording.FieldContact, Type: "text", Required: true}, current, active, deleting, deletingContact,
				{Key: recording.MemoryRemoved, Type: "text", Default: recording.MemoryRemoved},
				{Key: recording.ParamDirectoryKeyword, Type: "text"},
			},
		}},
		{Key: recording.TranscriptReadQuery, Query: querymodel.Schema{
			SQL: transcriptSegmentsSQL,
			Parameters: []querymodel.Parameter{
				{Key: recording.FieldRecording, Type: "text", Required: true}, current, active, deletingContact, authorizationStart,
				{Key: recording.ParamDirectoryKeyword, Type: "text"},
				{Key: recording.ParamShowVoiceEnrollment, Type: "boolean", Default: false},
				{Key: recording.FieldContactStatus, Type: "text", Default: recording.ContactActive},
				{Key: recording.VoiceConsentMissing, Type: "text", Default: recording.VoiceConsentMissing},
				{Key: recording.VoiceRegistered, Type: "text", Default: recording.VoiceRegistered},
			},
		}},
		{Key: recording.TranscriptSourceQuery, Query: querymodel.Schema{SQL: transcriptSourceSQL, Parameters: sourcePosition}},
		{Key: recording.TranscriptSuccessorQuery, Query: querymodel.Schema{SQL: transcriptSuccessorSQL, Parameters: sourceCoordinates}},
		{Key: recording.TranscriptPositionQuery, Query: querymodel.Schema{SQL: transcriptPositionSQL, Parameters: sourcePosition}},
		{Key: recording.TranscriptSpeakersQuery, Query: querymodel.Schema{
			SQL:        transcriptSpeakersSQL,
			Parameters: []querymodel.Parameter{{Key: recording.FieldRecording, Type: "text", Required: true}, current, deletingContact},
		}},
		{Key: recording.TranscriptOriginsQuery, Query: querymodel.Schema{
			SQL:        transcriptOriginsSQL,
			Parameters: []querymodel.Parameter{{Key: recording.FieldRecording, Type: "text", Required: true}, {Key: recording.FieldSegment, Type: "text", Required: true}},
		}},
		{Key: recording.OccasionSpeakersQuery, Query: querymodel.Schema{
			SQL:        occasionSpeakersSQL,
			Parameters: []querymodel.Parameter{{Key: recording.FieldOccasion, Type: "text", Required: true}, current, active, deleting, deletingContact},
		}},
		{Key: recording.OccasionParticipantsQuery, Query: querymodel.Schema{
			SQL:        occasionParticipantsSQL,
			Parameters: []querymodel.Parameter{{Key: recording.FieldOccasion, Type: "text", Required: true}, active, deletingContact},
		}},
		{Key: recording.ContactOccasionsQuery, Query: querymodel.Schema{
			SQL:        contactOccasionsSQL,
			Parameters: []querymodel.Parameter{{Key: recording.FieldContact, Type: "text", Required: true}, current, active, deleting, deletingContact},
		}},
		{Key: recording.OccasionRangesQuery, Query: querymodel.Schema{
			SQL:        occasionRangesSQL,
			Parameters: []querymodel.Parameter{{Key: recording.FieldRecording, Type: "text", Required: true}, active},
		}},
		{Key: recording.OccasionRecordingsQuery, Query: querymodel.Schema{
			SQL:        occasionRecordingsSQL,
			Parameters: []querymodel.Parameter{{Key: recording.FieldOccasion, Type: "text", Required: true}, active},
		}},
		{Key: recording.ContactSpeechQuery, Query: querymodel.Schema{
			SQL:        contactSpeechSQL,
			Parameters: []querymodel.Parameter{{Key: recording.FieldContact, Type: "text", Required: true}, current, active, deleting, deletingContact},
		}},
		{Key: recording.VoiceprintsQuery, Query: querymodel.Schema{
			SQL: contactVoiceprintsSQL,
			Parameters: []querymodel.Parameter{
				{Key: recording.FieldContact, Type: "text"},
				{Key: recording.FieldEnrollment, Type: "text"},
				{Key: recording.FieldStatus, Type: "text", Default: recording.ContactActive},
				{Key: recording.ParamEnrollmentStatus, Type: "text"},
				{Key: recording.ParamRegistered, Type: "text", Default: recording.VoiceRegistered},
				{Key: recording.FieldScene, Type: "text"}, {Key: recording.FieldOccasion, Type: "text"},
				active, deleting, authorizationStart,
			},
		}},
		{Key: recording.RecordingSpeakersQuery, Query: querymodel.Schema{
			SQL: recordingSpeakersSQL,
			Parameters: []querymodel.Parameter{
				{Key: recording.FieldRecording, Type: "text", Required: true},
				{Key: recording.FieldEnrollment, Type: "text", Required: true},
				{Key: recording.ParamRegistered, Type: "text", Default: recording.VoiceRegistered},
				{Key: recording.FieldContactStatus, Type: "text", Default: recording.ContactActive},
				current, active, authorizationStart, deletingContact,
			},
		}},
		{Key: recording.VoiceMatchReadQuery, Query: querymodel.Schema{
			SQL: speakerVoiceMatchesSQL,
			Parameters: []querymodel.Parameter{
				{Key: recording.FieldRecording, Type: "text", Required: true},
				{Key: recording.FieldSpeakerLabels, Type: "text", Required: true, List: true},
				{Key: recording.ParamRegistered, Type: "text", Default: recording.VoiceRegistered},
				{Key: recording.ParamActive, Type: "text", Default: recording.ContactActive},
				current, deleting, authorizationStart,
			},
		}},
	}
}
