// Package httpapi assembles project-owned HTTP business slices.
package httpapi

import (
	"context"
	"net/http"

	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	httpassistant "verdent.ai/verdent-recorder/backend/backend/internal/httpapi/assistant"
	httpcontextsync "verdent.ai/verdent-recorder/backend/backend/internal/httpapi/contextsync"
	projectmiddleware "verdent.ai/verdent-recorder/backend/backend/internal/httpapi/middleware"
	"verdent.ai/verdent-recorder/backend/backend/internal/httpapi/recording"
	"verdent.ai/verdent-recorder/backend/backend/internal/httpapi/system"
	httptodo "verdent.ai/verdent-recorder/backend/backend/internal/httpapi/todo"
)

func NewRouter(engine runtimeengine.Engine, media recording.AudioBoundary, overlap recording.OverlapReviewFunc, preview recording.PreviewChunkFunc, worker string, noteModelConfigured bool, tickets *projectmiddleware.CaptureTickets, answerFn httpassistant.AnswerFunc, chatFnOpt ...any) http.Handler {
	mux := http.NewServeMux()
	system.Mount(mux, engine)
	var activeChatFn httpassistant.ChatTurnFunc
	var activeStreamFn httpassistant.StreamChatTurnFunc
	var activeTranscribeFn httpassistant.TranscribeAudioFunc
	var activeBlobStore httpassistant.ObjectBlobStore
	var activeCatalogFn httpcontextsync.ConnectorCatalogFunc
	for _, opt := range chatFnOpt {
		switch fn := opt.(type) {
		case httpassistant.ChatTurnFunc:
			activeChatFn = fn
		case httpassistant.StreamChatTurnFunc:
			activeStreamFn = fn
		case httpassistant.TranscribeAudioFunc:
			activeTranscribeFn = fn
		case httpassistant.ObjectBlobStore:
			activeBlobStore = fn
		case httpcontextsync.ConnectorCatalogFunc:
			activeCatalogFn = fn
		}
	}
	httpcontextsync.Mount(mux, engine, activeCatalogFn)
	httptodo.Mount(mux, engine, activeBlobStore)
	httpassistant.Mount(mux, engine, answerFn, activeChatFn, activeStreamFn, activeTranscribeFn, activeBlobStore)
	history, _ := media.(recording.PreviewHistoryBoundary)
	recording.Mount(mux, engine, worker, noteModelConfigured, history, func(ctx context.Context, recordingID string) {
		httpassistant.AutoExtractRecordingMemories(ctx, engine, recordingID)
	})
	if media != nil {
		recording.MountAudio(mux, engine, media)
	}
	if overlap != nil {
		recording.MountOverlapReview(mux, engine, overlap)
	}
	if captures, ok := media.(recording.CaptureBoundary); ok {
		recording.MountCapture(mux, engine, captures, tickets, preview)
	}
	if uploads, ok := media.(recording.FileUploadBoundary); ok {
		recording.MountFileUpload(mux, engine, uploads)
	}
	return projectRouter{projectmiddleware.RequireAuthenticated(projectmiddleware.RecordMatchedRoute(mux))}
}

type projectRouter struct{ http.Handler }

func (projectRouter) IsLongLivedRequest(r *http.Request) bool {
	return projectmiddleware.IsCaptureStream(r) ||
		r.URL.Path == "/api/assistant/ask/stream" ||
		r.URL.Path == "/api/contexts/stream"
}

var _ runtimeengine.LongLivedHTTPHandler = projectRouter{}
