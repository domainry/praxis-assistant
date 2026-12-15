package composition

import (
	"context"

	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"github.com/domainry/domainry-runtime/pkg/runtimehost"
	workagents "verdent.ai/verdent-recorder/backend/backend/internal/agents/work"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	media "verdent.ai/verdent-recorder/backend/backend/internal/integrations/recording"
	todonotifications "verdent.ai/verdent-recorder/backend/backend/internal/notifications/todo"
	reports "verdent.ai/verdent-recorder/backend/backend/internal/reports/recording"
	todoreports "verdent.ai/verdent-recorder/backend/backend/internal/reports/todo"
	ctxbindings "verdent.ai/verdent-recorder/backend/backend/internal/runtimebindings/contextsync"
	ctxreadqueries "verdent.ai/verdent-recorder/backend/backend/internal/runtimebindings/contextsync/readqueries"
	bindings "verdent.ai/verdent-recorder/backend/backend/internal/runtimebindings/recording"
	todobindings "verdent.ai/verdent-recorder/backend/backend/internal/runtimebindings/todo"
	todoschedules "verdent.ai/verdent-recorder/backend/backend/internal/schedules/todo"
)

func projectExtensions(audio *media.Store, inference *media.Inference, noteModel *media.NoteModel, worker string) runtimehost.ProjectExtensionFactory {
	return func(runtimehost.ConnectorGateway) (runtimeext.ProjectExtensions, error) {
		save, err := bindings.SaveHandler(worker, audio.CheckClipUpload)
		if err != nil {
			return runtimeext.ProjectExtensions{}, err
		}
		deletions, err := bindings.DeletionHandlers(audio.DeleteStoredAudio)
		if err != nil {
			return runtimeext.ProjectExtensions{}, err
		}
		contactDeletions, err := bindings.ContactDeletionHandlers()
		if err != nil {
			return runtimeext.ProjectExtensions{}, err
		}
		analyze, err := bindings.AnalyzeHandler(func(ctx context.Context, tenant string, request recording.AnalysisRequest, input recording.AnalysisInput) (recording.AnalysisStep, error) {
			return audio.AnalyzeWindow(ctx, inference, tenant, request, input)
		}, worker)
		if err != nil {
			return runtimeext.ProjectExtensions{}, err
		}
		retry, err := bindings.RetryAnalysisHandler(worker)
		if err != nil {
			return runtimeext.ProjectExtensions{}, err
		}
		occasions, err := bindings.OccasionHandlers(audio.CaptureTimeline)
		if err != nil {
			return runtimeext.ProjectExtensions{}, err
		}
		memories, err := bindings.PersonMemoryHandlers()
		if err != nil {
			return runtimeext.ProjectExtensions{}, err
		}
		notes, err := bindings.NoteHandlers()
		if err != nil {
			return runtimeext.ProjectExtensions{}, err
		}
		noteGeneration, err := bindings.NoteGenerationHandlers(noteModel != nil, noteModel.GenerateBatch, worker)
		if err != nil {
			return runtimeext.ProjectExtensions{}, err
		}
		labelSpeaker, err := bindings.LabelSpeakerHandler()
		if err != nil {
			return runtimeext.ProjectExtensions{}, err
		}
		editTranscriptText, err := bindings.EditTranscriptTextHandler()
		if err != nil {
			return runtimeext.ProjectExtensions{}, err
		}
		reassignSpeaker, err := bindings.ReassignSegmentSpeakerHandler()
		if err != nil {
			return runtimeext.ProjectExtensions{}, err
		}
		editLayout, err := bindings.EditTranscriptLayoutHandler()
		if err != nil {
			return runtimeext.ProjectExtensions{}, err
		}
		voiceprint, err := bindings.VoiceprintHandler(func(ctx context.Context, tenant, job string, input recording.VoiceprintInput) (recording.VoiceprintSample, error) {
			return audio.ExtractVoiceprint(ctx, inference, tenant, job, input)
		}, audio.CaptureTimeline)
		if err != nil {
			return runtimeext.ProjectExtensions{}, err
		}
		revokeVoice, err := bindings.RevokeVoiceConsentHandler()
		if err != nil {
			return runtimeext.ProjectExtensions{}, err
		}
		purgeVoice, err := bindings.PurgeVoiceprintHandler()
		if err != nil {
			return runtimeext.ProjectExtensions{}, err
		}
		purgeVoiceJob, err := bindings.VoiceprintPurgeJobHandler()
		if err != nil {
			return runtimeext.ProjectExtensions{}, err
		}
		voiceMatch, err := bindings.VoiceMatchHandler(func(ctx context.Context, tenant, job string, input recording.VoiceMatchInput) (recording.VoiceMatchResult, error) {
			return audio.MatchVoice(ctx, inference, tenant, job, input)
		}, func(ctx context.Context, tenant, job string, input recording.VoiceprintInput, ranked recording.VoiceMatchResult, source recording.VoiceReferenceAudio) (bool, error) {
			return audio.ReviewVoiceReference(ctx, inference, tenant, job, input, ranked, source)
		}, audio.CaptureTimeline)
		if err != nil {
			return runtimeext.ProjectExtensions{}, err
		}
		ctxHandlers, err := ctxbindings.Handlers()
		if err != nil {
			return runtimeext.ProjectExtensions{}, err
		}
		todoHandlers, err := todobindings.Handlers()
		if err != nil {
			return runtimeext.ProjectExtensions{}, err
		}
		handlers := []runtimeext.BusinessHandler{save, analyze, retry, labelSpeaker, editTranscriptText, reassignSpeaker, editLayout, voiceprint, revokeVoice, purgeVoice, purgeVoiceJob, voiceMatch}
		handlers = append(handlers, occasions...)
		handlers = append(handlers, memories...)
		handlers = append(handlers, notes...)
		handlers = append(handlers, noteGeneration...)
		handlers = append(handlers, deletions...)
		handlers = append(handlers, contactDeletions...)
		handlers = append(handlers, ctxHandlers...)
		handlers = append(handlers, todoHandlers...)

		readQueries := append([]runtimeext.ReadQueryDefinition{}, bindings.SpeakerReadQueries()...)
		readQueries = append(readQueries, ctxreadqueries.All()...)

		allReports := []runtimeext.ReportDefinition{reports.AnalysisStatus()}
		allReports = append(allReports, todoreports.All()...)

		return runtimeext.ProjectExtensions{
			BusinessHandlers: handlers,
			Definitions: runtimeext.ProjectDefinitions{
				ReadQueries:            readQueries,
				Reports:                allReports,
				Schedules:              todoschedules.All(),
				NotificationTemplates:  todonotifications.Templates(),
				NotificationEventTypes: todonotifications.EventTypes(),
				NotificationRules:      todonotifications.Rules(),
				AgentSkills:            workagents.Skills(),
				Agents:                 workagents.All(),
				AgentEntrypoints:       workagents.Entrypoints(),
			},
		}, nil
	}
}
