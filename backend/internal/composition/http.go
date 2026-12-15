package composition

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	connectorscatalog "github.com/domainry/domainry-connectors/catalog"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	domain "verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	"verdent.ai/verdent-recorder/backend/backend/internal/httpapi"
	httpassistant "verdent.ai/verdent-recorder/backend/backend/internal/httpapi/assistant"
	httpcontextsync "verdent.ai/verdent-recorder/backend/backend/internal/httpapi/contextsync"
	"verdent.ai/verdent-recorder/backend/backend/internal/httpapi/middleware"
	"verdent.ai/verdent-recorder/backend/backend/internal/httpapi/recording"
	assistantint "verdent.ai/verdent-recorder/backend/backend/internal/integrations/assistant"
	media "verdent.ai/verdent-recorder/backend/backend/internal/integrations/recording"
)

func projectHTTP(audio *media.Store, inference *media.Inference, noteModel *media.NoteModel, worker string, tickets *middleware.CaptureTickets) runtimeengine.HTTPFactory {
	var overlap recording.OverlapReviewFunc
	var preview recording.PreviewChunkFunc
	var answerFn httpassistant.AnswerFunc
	var chatFn httpassistant.ChatTurnFunc
	var streamFn httpassistant.StreamChatTurnFunc
	var transcribeFn httpassistant.TranscribeAudioFunc
	if audio != nil && inference != nil {
		preview = func(ctx context.Context, tenant, owner, id string, block int64) (domain.PreviewResult, error) {
			return audio.PreviewChunk(ctx, inference, tenant, owner, id, block)
		}
		overlap = func(ctx context.Context, tenant string, input domain.AnalysisInput, atMS int64) (domain.OverlapReview, error) {
			return audio.ReviewOverlap(ctx, inference, tenant, input, atMS)
		}
	}
	if inference != nil {
		transcribeFn = func(ctx context.Context, wav []byte, durationMS int64) (string, error) {
			jobID := fmt.Sprintf("ask_voice_%d", time.Now().UnixNano())
			tr, err := inference.PreviewSpeech(ctx, jobID, bytes.NewReader(wav), int64(len(wav)), durationMS)
			if err != nil {
				return "", err
			}
			var parts []string
			for _, seg := range tr.Segments {
				if t := strings.TrimSpace(seg.Text); t != "" {
					parts = append(parts, t)
				}
			}
			return strings.Join(parts, " "), nil
		}
	}
	if noteModel != nil {
		answerFn = noteModel.AnswerQuestion
		chatFn = func(ctx context.Context, messages []map[string]any, tools []map[string]any) (httpassistant.ChatTurnResult, error) {
			turn, err := noteModel.RunChatTurn(ctx, messages, tools)
			if err != nil {
				return httpassistant.ChatTurnResult{}, err
			}
			res := httpassistant.ChatTurnResult{Content: turn.Content}
			for _, tc := range turn.ToolCalls {
				res.ToolCalls = append(res.ToolCalls, httpassistant.ToolCall{
					ID:        tc.ID,
					Name:      tc.Name,
					Arguments: tc.Arguments,
				})
			}
			return res, nil
		}
		streamFn = func(ctx context.Context, model string, messages []map[string]any, tools []map[string]any, onDelta func(string)) (httpassistant.ChatTurnResult, error) {
			turn, err := noteModel.StreamChatTurn(ctx, model, messages, tools, onDelta)
			if err != nil {
				return httpassistant.ChatTurnResult{}, err
			}
			res := httpassistant.ChatTurnResult{Content: turn.Content}
			for _, tc := range turn.ToolCalls {
				res.ToolCalls = append(res.ToolCalls, httpassistant.ToolCall{
					ID:        tc.ID,
					Name:      tc.Name,
					Arguments: tc.Arguments,
				})
			}
			return res, nil
		}
	}
	var blobStore httpassistant.ObjectBlobStore
	if s3Store, err := assistantint.S3ObjectStoreFromEnvironment(context.Background()); err == nil && s3Store != nil {
		blobStore = s3Store
	}
	catalogFn := func() []httpcontextsync.ConnectorCatalogItem {
		defs, err := connectorscatalog.Definitions()
		if err != nil {
			return nil
		}
		out := make([]httpcontextsync.ConnectorCatalogItem, 0, len(defs))
		for _, d := range defs {
			var meta struct {
				Category    string `json:"category"`
				Description string `json:"description"`
				AuthType    string `json:"auth_type"`
			}
			_ = json.Unmarshal(d.Payload, &meta)
			// Prioritize office, calendar, email, collaboration, delivery, webhook connectors
			cat := strings.ToLower(meta.Category)
			key := strings.ToLower(d.Key)
			if strings.Contains(key, "calendar") || strings.Contains(key, "mail") || strings.Contains(key, "email") ||
				strings.Contains(key, "feishu") || strings.Contains(key, "slack") || strings.Contains(key, "teams") ||
				strings.Contains(key, "linear") || strings.Contains(key, "notion") || strings.Contains(key, "webhook") ||
				strings.Contains(cat, "collaboration") || strings.Contains(cat, "email") || strings.Contains(cat, "calendar") {
				out = append(out, httpcontextsync.ConnectorCatalogItem{
					Key:         d.Key,
					Name:        d.Name,
					Category:    meta.Category,
					Description: meta.Description,
					AuthMode:    meta.AuthType,
				})
			}
		}
		return out
	}
	return func(engine runtimeengine.Engine) http.Handler {
		return httpapi.NewRouter(engine, audio, overlap, preview, worker, noteModel != nil, tickets, answerFn, chatFn, streamFn, transcribeFn, blobStore, catalogFn)
	}
}
