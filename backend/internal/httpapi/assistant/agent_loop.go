package assistant

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	domainctx "verdent.ai/verdent-recorder/backend/backend/internal/domain/contextsync"
	domainrec "verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	domaintodo "verdent.ai/verdent-recorder/backend/backend/internal/domain/todo"
)

type ToolCall struct {
	ID        string
	Name      string
	Arguments string
}

type ChatTurnResult struct {
	Content   string
	ToolCalls []ToolCall
}

type ChatTurnFunc func(ctx context.Context, messages []map[string]any, tools []map[string]any) (ChatTurnResult, error)

type StreamChatTurnFunc func(ctx context.Context, model string, messages []map[string]any, tools []map[string]any, onDelta func(string)) (ChatTurnResult, error)

var toolDisplayLabels = map[string]string{
	"list_todos":            "正在查询个人推进…",
	"search_people":         "正在查询人物档案与记忆…",
	"search_recordings":     "正在检索录音原声与摘要…",
	"search_commitments":    "正在查询结构化承诺与履约台账…",
	"list_external_signals": "正在查询外部动态信号…",
	"create_todo":           "正在创建个人推进…",
	"search_attachment":     "正在全文检索附件文档…",
	"read_attachment_chunk": "正在精读附件章节…",
	"discover_plugin_tools": "正在检索已安装插件能力…",
	"call_plugin_tool":      "正在调用外部插件工具…",
}

func runAgenticAskStream(
	ctx context.Context,
	engine runtimeengine.Engine,
	streamFn StreamChatTurnFunc,
	docStore *assistantDocStore,
	mcpStore *mcpPluginStore,
	req askRequest,
	emit func(event map[string]any),
) error {
	if streamFn == nil {
		return fmt.Errorf("stream model not configured")
	}
	sysPrompt := "你是 Praxis 个人记忆与工作助手。先准确理解用户意图：\n" +
		"1. 如果用户是在闲聊、打招呼、输入测试字符（如“1”“你好”）或问通用知识，请直接自然回复，不要调用工作区查询工具。\n" +
		"2. 如果用户询问自己的待办、阻塞、逾期、人物、录音原声、承诺或外部动态，再调用对应工具获取真实数据后作答。\n" +
		"3. 回答严格基于工具返回的真实数据：区分「联系人备注」与「已确认录音记忆」，区分「待确认草稿」与「已确认结论」，绝不编造数字或承诺；引用录音原声时保留 [录音名 · MM:SS]。"
	if mcpStore != nil {
		if tenant, user, ok := callerScope(ctx); ok {
			if dir := mcpStore.BuildCompactDirectory(ctx, tenant, user); dir != "" {
				sysPrompt += "\n4. 用户已安装外部插件（按需使用，先调 discover_plugin_tools 查精确参数 schema，再调 call_plugin_tool 执行）：\n" + dir
			}
		}
	}
	messages := []map[string]any{
		{"role": "system", "content": sysPrompt},
	}
	for _, h := range req.History {
		role := strings.TrimSpace(h.Role)
		content := strings.TrimSpace(h.Content)
		if (role == "user" || role == "assistant") && content != "" {
			messages = append(messages, map[string]any{"role": role, "content": content})
		}
	}
	var textSB strings.Builder
	textSB.WriteString(req.Question)
	if strings.TrimSpace(req.RecordingID) != "" {
		textSB.WriteString(fmt.Sprintf("\n\n【当前指定录音上下文】recording_id=%s（请优先检索该录音的转写与摘要）", strings.TrimSpace(req.RecordingID)))
	}
	if strings.TrimSpace(req.ContactID) != "" {
		textSB.WriteString(fmt.Sprintf("\n\n【当前指定人物上下文】contact_id=%s（请优先查询该联系人的档案、记忆与相关待办）", strings.TrimSpace(req.ContactID)))
	}

	var imageAtts []attachmentInput
	var textAtts []attachmentInput
	var indexedAtts []attachmentInput
	for _, att := range req.Attachments {
		if att.Kind == "image" && strings.HasPrefix(att.ImageDataURL, "data:image/") {
			if len(imageAtts) < 3 {
				imageAtts = append(imageAtts, att)
			}
			continue
		}
		if att.Indexed && strings.TrimSpace(att.DocumentID) != "" {
			indexedAtts = append(indexedAtts, att)
			continue
		}
		if strings.TrimSpace(att.Content) != "" {
			textAtts = append(textAtts, att)
		}
	}

	if len(indexedAtts) > 0 {
		textSB.WriteString("\n\n【用户附带了已建立全文索引的大文档（零截断）】\n请先根据用户问题调用 search_attachment(document_id, query) 精准检索相关段落，如需逐页通读可调用 read_attachment_chunk(document_id, start_chunk, count)：\n")
		for _, att := range indexedAtts {
			textSB.WriteString(fmt.Sprintf("- document_id=%s | 文件名=%s | 总字数=%d | 分块数=%d\n", att.DocumentID, att.Name, att.TotalChars, att.ChunkCount))
			if strings.TrimSpace(att.Outline) != "" {
				textSB.WriteString("  " + strings.ReplaceAll(strings.TrimSpace(att.Outline), "\n", "\n  ") + "\n")
			}
		}
	}

	if len(textAtts) > 0 {
		perFileBudget := maxTotalAttachmentsPromptChars / len(textAtts)
		if perFileBudget > maxSingleAttachmentPromptChars {
			perFileBudget = maxSingleAttachmentPromptChars
		}
		if perFileBudget < 800 {
			perFileBudget = 800
		}
		textSB.WriteString("\n\n【用户随消息附带的办公附件内容】\n")
		remaining := maxTotalAttachmentsPromptChars
		for _, att := range textAtts {
			if remaining < 400 {
				textSB.WriteString(fmt.Sprintf("--- %s ---\n(因附件总长度超出模型预算，已省略)\n", strings.TrimSpace(att.Name)))
				continue
			}
			budget := perFileBudget
			if budget > remaining {
				budget = remaining
			}
			condensed, _ := condenseAttachmentForPrompt(req.Question, att.Content, budget)
			remaining -= len([]rune(condensed))
			label := strings.TrimSpace(att.Name)
			if att.Kind == "audio" {
				label += "（语音转写）"
			}
			textSB.WriteString(fmt.Sprintf("--- %s ---\n%s\n", label, condensed))
		}
	}

	userTextFallback := textSB.String()
	if len(imageAtts) > 0 {
		parts := []map[string]any{
			{"type": "text", "text": userTextFallback},
		}
		for _, img := range imageAtts {
			parts = append(parts, map[string]any{
				"type": "image_url",
				"image_url": map[string]any{
					"url": img.ImageDataURL,
				},
			})
		}
		messages = append(messages, map[string]any{"role": "user", "content": parts})
	} else {
		messages = append(messages, map[string]any{"role": "user", "content": userTextFallback})
	}

	tools := workspaceTools()
	citations := make([]citationDTO, 0, 16)
	seen := map[string]bool{}
	var counts matchedCounts
	toolsUsed := make([]string, 0, 4)
	sourceStatuses := map[string]string{}
	degradedSources := make([]string, 0)
	recordingTitles := map[string]string{}

	appendCitation := func(c citationDTO) bool {
		key := c.Kind + ":" + c.ID
		if seen[key] {
			return false
		}
		seen[key] = true
		citations = append(citations, c)
		return true
	}

	resolveRecordingTitle := func(recordingID string) string {
		if recordingID == "" {
			return "未命名录音"
		}
		if title, ok := recordingTitles[recordingID]; ok {
			return title
		}
		if rec, err := engine.Get(ctx, domainrec.ObjectKey, recordingID); err == nil {
			if title := asString(rec.Fields["title"]); title != "" {
				recordingTitles[recordingID] = title
				return title
			}
		}
		recordingTitles[recordingID] = "录音记录"
		return "录音记录"
	}

	const maxTurns = 4
	for turnIdx := 0; turnIdx < maxTurns; turnIdx++ {
		turn, err := streamFn(ctx, req.Model, messages, tools, func(delta string) {
			emit(map[string]any{"type": "delta", "text": delta})
		})
		if err != nil && turnIdx == 0 && len(imageAtts) > 0 {
			// Selected model may not support vision image_url blocks; retry gracefully with text-only context.
			var imgNames []string
			for _, img := range imageAtts {
				imgNames = append(imgNames, img.Name)
			}
			messages[len(messages)-1] = map[string]any{
				"role":    "user",
				"content": userTextFallback + fmt.Sprintf("\n\n[注意：用户附带了图片 %s，但当前所选模型不支持直接识别图片，请友好提示用户切换到支持视觉的模型或描述图片内容]", strings.Join(imgNames, "、")),
			}
			turn, err = streamFn(ctx, req.Model, messages, tools, func(delta string) {
				emit(map[string]any{"type": "delta", "text": delta})
			})
		}
		if err != nil {
			return err
		}
		if len(turn.ToolCalls) == 0 {
			if allQueriedSourcesFailed(sourceStatuses) {
				emit(map[string]any{
					"type":             "error",
					"message":          "工作区数据源查询失败，请稍后重试。",
					"source_statuses":  sourceStatuses,
					"degraded_sources": degradedSources,
				})
				return nil
			}
			emit(map[string]any{
				"type":             "done",
				"answer_source":    "llm",
				"citations":        citations,
				"matched_counts":   counts,
				"tools_used":       toolsUsed,
				"source_statuses":  sourceStatuses,
				"degraded_sources": degradedSources,
				"model":            req.Model,
			})
			return nil
		}

		tcPayloads := make([]map[string]any, 0, len(turn.ToolCalls))
		for _, tc := range turn.ToolCalls {
			tcPayloads = append(tcPayloads, map[string]any{
				"id":   tc.ID,
				"type": "function",
				"function": map[string]any{
					"name":      tc.Name,
					"arguments": tc.Arguments,
				},
			})
		}
		messages = append(messages, map[string]any{
			"role":       "assistant",
			"content":    turn.Content,
			"tool_calls": tcPayloads,
		})

		for _, tc := range turn.ToolCalls {
			toolsUsed = append(toolsUsed, tc.Name)
			label := toolDisplayLabels[tc.Name]
			if label == "" {
				label = "正在调用工具 " + tc.Name + "…"
			}
			emit(map[string]any{"type": "tool", "name": tc.Name, "label": label})
			toolOut := executeWorkspaceTool(
				ctx, engine, docStore, mcpStore, tc.Name, tc.Arguments, req,
				appendCitation, resolveRecordingTitle, &counts, sourceStatuses, &degradedSources,
			)
			messages = append(messages, map[string]any{
				"role":         "tool",
				"tool_call_id": tc.ID,
				"content":      toolOut,
			})
		}
	}

	if allQueriedSourcesFailed(sourceStatuses) {
		emit(map[string]any{
			"type":             "error",
			"message":          "工作区数据源查询失败，请稍后重试。",
			"source_statuses":  sourceStatuses,
			"degraded_sources": degradedSources,
		})
		return nil
	}
	_, err := streamFn(ctx, req.Model, messages, nil, func(delta string) {
		emit(map[string]any{"type": "delta", "text": delta})
	})
	if err != nil {
		return err
	}
	emit(map[string]any{
		"type":             "done",
		"answer_source":    "llm",
		"citations":        citations,
		"matched_counts":   counts,
		"tools_used":       toolsUsed,
		"source_statuses":  sourceStatuses,
		"degraded_sources": degradedSources,
		"model":            req.Model,
	})
	return nil
}

type historyMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func workspaceTools() []map[string]any {
	return []map[string]any{
		{
			"type": "function",
			"function": map[string]any{
				"name":        "list_todos",
				"description": "查询用户的个人推进待办事项。可按状态（inbox/planned/in_progress/blocked/done/cancelled）或关键词筛选，或查全部待办/逾期项。",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"status":       map[string]any{"type": "string", "enum": []string{"inbox", "planned", "in_progress", "blocked", "done", "cancelled"}},
						"search":       map[string]any{"type": "string"},
						"only_overdue": map[string]any{"type": "boolean"},
					},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "search_people",
				"description": "查询联系人档案（姓名与手填备注）以及已确认的人物记忆（含录音原声时间戳）。注意区分联系人备注与已确认录音记忆。",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"query":      map[string]any{"type": "string", "description": "人名或关键词"},
						"contact_id": map[string]any{"type": "string"},
					},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "search_recordings",
				"description": "检索录音转录原文、录音摘要与录音待办，返回带时间戳的原话证据。",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"query":        map[string]any{"type": "string", "description": "议题、关键词或人名"},
						"recording_id": map[string]any{"type": "string"},
					},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "search_commitments",
				"description": "查询结构化承诺与履约台账（我答应过谁什么事、对方答应了我什么、是否已履约或逾期），返回原声时间戳证据。",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"status":     map[string]any{"type": "string", "enum": []string{"open", "fulfilled", "overdue", "cancelled"}},
						"contact_id": map[string]any{"type": "string"},
						"query":      map[string]any{"type": "string"},
					},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "list_external_signals",
				"description": "查询外部 Agent、邮件或自动化系统上报的实时动态信号。",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"query":  map[string]any{"type": "string"},
						"status": map[string]any{"type": "string", "enum": []string{"active", "processed", "archived"}},
					},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "create_todo",
				"description": "仅当用户明确要求创建、记录或新增一条个人待办/推进事项时调用。",
				"parameters": map[string]any{
					"type":     "object",
					"required": []string{"title"},
					"properties": map[string]any{
						"title":     map[string]any{"type": "string"},
						"objective": map[string]any{"type": "string"},
						"priority":  map[string]any{"type": "string", "enum": []string{"urgent", "high", "normal", "low"}},
					},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "search_attachment",
				"description": "在用户上传的大文档全文索引中按关键词精准检索最相关的段落（覆盖全文所有页/所有行，零截断）。回答涉及大文档内容时优先调用。",
				"parameters": map[string]any{
					"type":     "object",
					"required": []string{"document_id", "query"},
					"properties": map[string]any{
						"document_id": map[string]any{"type": "string", "description": "文档 manifest 中提供的 document_id"},
						"query":       map[string]any{"type": "string", "description": "要查找的关键词、条款、数据项或概念"},
						"limit":       map[string]any{"type": "integer", "description": "返回段落数量（1-8，默认 4）"},
					},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "read_attachment_chunk",
				"description": "按编号顺序精读大文档的指定分块（用于逐章总结或查看上下文相邻段落）。",
				"parameters": map[string]any{
					"type":     "object",
					"required": []string{"document_id", "start_chunk"},
					"properties": map[string]any{
						"document_id": map[string]any{"type": "string"},
						"start_chunk": map[string]any{"type": "integer", "description": "起始分块编号（从 0 开始）"},
						"count":       map[string]any{"type": "integer", "description": "连续读取分块数（1-4，默认 2）"},
					},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "discover_plugin_tools",
				"description": "渐进式工具发现：在用户已安装的外部 MCP 插件中按意图检索最相关的 Top 5 工具及精确参数 Schema，避免一次性加载过多工具。",
				"parameters": map[string]any{
					"type":     "object",
					"required": []string{"query"},
					"properties": map[string]any{
						"query": map[string]any{"type": "string", "description": "想完成的外部操作关键词（如 github pull request、notion search、jira issue）"},
						"limit": map[string]any{"type": "integer", "description": "返回工具数量（1-8，默认 5）"},
					},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "call_plugin_tool",
				"description": "调用通过 discover_plugin_tools 发现的外部 MCP 插件工具。",
				"parameters": map[string]any{
					"type":     "object",
					"required": []string{"plugin_id", "tool_name"},
					"properties": map[string]any{
						"plugin_id": map[string]any{"type": "string", "description": "插件 ID（来自插件名录或 discover_plugin_tools）"},
						"tool_name": map[string]any{"type": "string", "description": "具体工具名称"},
						"arguments": map[string]any{"type": "object", "description": "符合工具 input_schema 的调用参数对象"},
					},
				},
			},
		},
	}
}

func runAgenticAsk(ctx context.Context, engine runtimeengine.Engine, chatFn ChatTurnFunc, docStore *assistantDocStore, mcpStore *mcpPluginStore, req askRequest) (askResponse, bool, error) {
	if chatFn == nil {
		return askResponse{}, false, nil
	}
	messages := []map[string]any{
		{
			"role": "system",
			"content": "你是 Praxis 个人记忆与工作助手。先准确理解用户意图：\n" +
				"1. 如果用户是在闲聊、打招呼、输入测试字符（如“1”“你好”）或问通用知识，请直接自然回复，不要调用工作区查询工具。\n" +
				"2. 如果用户询问自己的待办、阻塞、逾期、人物、录音原声、承诺或外部动态，再调用对应工具获取真实数据后作答。\n" +
				"3. 回答严格基于工具返回的真实数据：区分「联系人备注」与「已确认录音记忆」，区分「待确认草稿」与「已确认结论」，绝不编造数字或承诺；引用录音原声时保留 [录音名 · MM:SS]。",
		},
	}
	for _, h := range req.History {
		role := strings.TrimSpace(h.Role)
		content := strings.TrimSpace(h.Content)
		if (role == "user" || role == "assistant") && content != "" {
			messages = append(messages, map[string]any{"role": role, "content": content})
		}
	}
	var textSB strings.Builder
	textSB.WriteString(req.Question)
	if strings.TrimSpace(req.RecordingID) != "" {
		textSB.WriteString(fmt.Sprintf("\n\n【当前指定录音上下文】recording_id=%s（请优先检索该录音的转写与摘要）", strings.TrimSpace(req.RecordingID)))
	}
	if strings.TrimSpace(req.ContactID) != "" {
		textSB.WriteString(fmt.Sprintf("\n\n【当前指定人物上下文】contact_id=%s（请优先查询该联系人的档案、记忆与相关待办）", strings.TrimSpace(req.ContactID)))
	}

	var imageAtts []attachmentInput
	var textAtts []attachmentInput
	var indexedAtts []attachmentInput
	for _, att := range req.Attachments {
		if att.Kind == "image" && strings.HasPrefix(att.ImageDataURL, "data:image/") {
			if len(imageAtts) < 3 {
				imageAtts = append(imageAtts, att)
			}
			continue
		}
		if att.Indexed && strings.TrimSpace(att.DocumentID) != "" {
			indexedAtts = append(indexedAtts, att)
			continue
		}
		if strings.TrimSpace(att.Content) != "" {
			textAtts = append(textAtts, att)
		}
	}

	if len(indexedAtts) > 0 {
		textSB.WriteString("\n\n【用户附带了已建立全文索引的大文档（零截断）】\n请先根据用户问题调用 search_attachment(document_id, query) 精准检索相关段落，如需逐页通读可调用 read_attachment_chunk(document_id, start_chunk, count)：\n")
		for _, att := range indexedAtts {
			textSB.WriteString(fmt.Sprintf("- document_id=%s | 文件名=%s | 总字数=%d | 分块数=%d\n", att.DocumentID, att.Name, att.TotalChars, att.ChunkCount))
			if strings.TrimSpace(att.Outline) != "" {
				textSB.WriteString("  " + strings.ReplaceAll(strings.TrimSpace(att.Outline), "\n", "\n  ") + "\n")
			}
		}
	}

	if len(textAtts) > 0 {
		perFileBudget := maxTotalAttachmentsPromptChars / len(textAtts)
		if perFileBudget > maxSingleAttachmentPromptChars {
			perFileBudget = maxSingleAttachmentPromptChars
		}
		if perFileBudget < 800 {
			perFileBudget = 800
		}
		textSB.WriteString("\n\n【用户随消息附带的办公附件内容】\n")
		remaining := maxTotalAttachmentsPromptChars
		for _, att := range textAtts {
			if remaining < 400 {
				textSB.WriteString(fmt.Sprintf("--- %s ---\n(因附件总长度超出模型预算，已省略)\n", strings.TrimSpace(att.Name)))
				continue
			}
			budget := perFileBudget
			if budget > remaining {
				budget = remaining
			}
			condensed, _ := condenseAttachmentForPrompt(req.Question, att.Content, budget)
			remaining -= len([]rune(condensed))
			label := strings.TrimSpace(att.Name)
			if att.Kind == "audio" {
				label += "（语音转写）"
			}
			textSB.WriteString(fmt.Sprintf("--- %s ---\n%s\n", label, condensed))
		}
	}

	userTextFallback := textSB.String()
	if len(imageAtts) > 0 {
		parts := []map[string]any{
			{"type": "text", "text": userTextFallback},
		}
		for _, img := range imageAtts {
			parts = append(parts, map[string]any{
				"type": "image_url",
				"image_url": map[string]any{
					"url": img.ImageDataURL,
				},
			})
		}
		messages = append(messages, map[string]any{"role": "user", "content": parts})
	} else {
		messages = append(messages, map[string]any{"role": "user", "content": userTextFallback})
	}

	tools := workspaceTools()
	citations := make([]citationDTO, 0, 16)
	seen := map[string]bool{}
	var counts matchedCounts
	toolsUsed := make([]string, 0, 4)
	sourceStatuses := map[string]string{}
	degradedSources := make([]string, 0)
	recordingTitles := map[string]string{}

	appendCitation := func(c citationDTO) bool {
		key := c.Kind + ":" + c.ID
		if seen[key] {
			return false
		}
		seen[key] = true
		citations = append(citations, c)
		return true
	}

	resolveRecordingTitle := func(recordingID string) string {
		if recordingID == "" {
			return "未命名录音"
		}
		if title, ok := recordingTitles[recordingID]; ok {
			return title
		}
		if rec, err := engine.Get(ctx, domainrec.ObjectKey, recordingID); err == nil {
			if title := asString(rec.Fields["title"]); title != "" {
				recordingTitles[recordingID] = title
				return title
			}
		}
		recordingTitles[recordingID] = "录音记录"
		return "录音记录"
	}

	const maxTurns = 4
	for turnIdx := 0; turnIdx < maxTurns; turnIdx++ {
		turn, err := chatFn(ctx, messages, tools)
		if err != nil {
			return askResponse{}, false, err
		}
		if len(turn.ToolCalls) == 0 {
			if allQueriedSourcesFailed(sourceStatuses) {
				return askResponse{
					Question:        req.Question,
					SourceStatuses:  sourceStatuses,
					DegradedSources: degradedSources,
					ToolsUsed:       toolsUsed,
				}, true, fmt.Errorf("工作区数据源查询失败，请稍后重试。")
			}
			return askResponse{
				Question:        req.Question,
				Answer:          turn.Content,
				AnswerSource:    "llm",
				Citations:       citations,
				MatchedCounts:   counts,
				SourceStatuses:  sourceStatuses,
				DegradedSources: degradedSources,
				ToolsUsed:       toolsUsed,
			}, true, nil
		}

		// Record assistant tool_calls message
		tcPayloads := make([]map[string]any, 0, len(turn.ToolCalls))
		for _, tc := range turn.ToolCalls {
			tcPayloads = append(tcPayloads, map[string]any{
				"id":   tc.ID,
				"type": "function",
				"function": map[string]any{
					"name":      tc.Name,
					"arguments": tc.Arguments,
				},
			})
		}
		messages = append(messages, map[string]any{
			"role":       "assistant",
			"content":    turn.Content,
			"tool_calls": tcPayloads,
		})

		// Execute each tool against the authorized Runtime engine
		for _, tc := range turn.ToolCalls {
			toolsUsed = append(toolsUsed, tc.Name)
			toolOut := executeWorkspaceTool(
				ctx, engine, docStore, mcpStore, tc.Name, tc.Arguments, req,
				appendCitation, resolveRecordingTitle, &counts, sourceStatuses, &degradedSources,
			)
			messages = append(messages, map[string]any{
				"role":         "tool",
				"tool_call_id": tc.ID,
				"content":      toolOut,
			})
		}
	}

	// Final synthesis turn without tools if maxTurns reached
	if allQueriedSourcesFailed(sourceStatuses) {
		return askResponse{
			Question:        req.Question,
			SourceStatuses:  sourceStatuses,
			DegradedSources: degradedSources,
			ToolsUsed:       toolsUsed,
		}, true, fmt.Errorf("工作区数据源查询失败，请稍后重试。")
	}
	finalTurn, err := chatFn(ctx, messages, nil)
	if err != nil {
		return askResponse{}, false, err
	}
	return askResponse{
		Question:        req.Question,
		Answer:          finalTurn.Content,
		AnswerSource:    "llm",
		Citations:       citations,
		MatchedCounts:   counts,
		SourceStatuses:  sourceStatuses,
		DegradedSources: degradedSources,
		ToolsUsed:       toolsUsed,
	}, true, nil
}

func executeWorkspaceTool(
	ctx context.Context,
	engine runtimeengine.Engine,
	docStore *assistantDocStore,
	mcpStore *mcpPluginStore,
	name string,
	rawArgs string,
	req askRequest,
	appendCitation func(citationDTO) bool,
	resolveRecordingTitle func(string) string,
	counts *matchedCounts,
	sourceStatuses map[string]string,
	degradedSources *[]string,
) string {
	var args map[string]any
	_ = json.Unmarshal([]byte(rawArgs), &args)
	if args == nil {
		args = map[string]any{}
	}

	recordErr := func(src string, err error) {
		st := classifySourceError(err)
		sourceStatuses[src] = st
		if st != "ok" {
			*degradedSources = append(*degradedSources, src+":"+st)
		}
	}

	recordingActiveCache := map[string]bool{}
	isRecordingActive := func(recID string) bool {
		if recID == "" {
			return false
		}
		if v, ok := recordingActiveCache[recID]; ok {
			return v
		}
		active := false
		if rec, err := engine.Get(ctx, domainrec.ObjectKey, recID); err == nil {
			st := asString(rec.Fields["status"])
			active = st != "deleting" && st != "deleted"
		}
		recordingActiveCache[recID] = active
		return active
	}

	contactActiveCache := map[string]bool{}
	isContactActive := func(cid string) bool {
		if cid == "" {
			return false
		}
		if v, ok := contactActiveCache[cid]; ok {
			return v
		}
		active := false
		if rec, err := engine.Get(ctx, domainrec.ContactObject, cid); err == nil {
			st := asString(rec.Fields["status"])
			active = st != "deleting" && st != "deleted"
		}
		contactActiveCache[cid] = active
		return active
	}

	switch name {
	case "list_todos":
		filters := map[string]any{}
		if st := strings.TrimSpace(asString(args["status"])); st != "" {
			filters[domaintodo.FieldStatus] = st
		}
		if req.RecordingID != "" {
			filters[domaintodo.FieldSourceRecording] = req.RecordingID
		}
		search := strings.TrimSpace(asString(args["search"]))
		page, err := engine.List(ctx, domaintodo.ObjectTodo, runtimeengine.Query{
			Pagination:   runtimeengine.OffsetPage(1, 20),
			Search:       search,
			SearchFields: []string{domaintodo.FieldTitle, domaintodo.FieldObjective, domaintodo.FieldBlockerReason},
			Filters:      filters,
			Sorts:        []runtimeengine.Sort{{Field: "updated_at", Direction: "desc"}},
		})
		recordErr("todos", err)
		if err != nil {
			return fmt.Sprintf(`{"error":"todos_%s"}`, classifySourceError(err))
		}
		onlyOverdue, _ := args["only_overdue"].(bool)
		nowMs := time.Now().UTC().UnixMilli()
		rows := make([]map[string]any, 0, len(page.Items))
		for _, item := range page.Items {
			st := asString(item.Fields[domaintodo.FieldStatus])
			dueAt := asInt64(item.Fields[domaintodo.FieldDueAt])
			if onlyOverdue && (st == domaintodo.StatusDone || st == domaintodo.StatusCancelled || dueAt <= 0 || dueAt > nowMs) {
				continue
			}
			title := asString(item.Fields[domaintodo.FieldTitle])
			obj := asString(item.Fields[domaintodo.FieldObjective])
			blocker := asString(item.Fields[domaintodo.FieldBlockerReason])
			srcRecID := asString(item.Fields[domaintodo.FieldSourceRecording])
			sourceInvalidated := srcRecID != "" && !isRecordingActive(srcRecID)
			row := map[string]any{
				"id":             item.ID,
				"title":          title,
				"objective":      obj,
				"status":         st,
				"priority":       asString(item.Fields[domaintodo.FieldPriority]),
				"blocker_reason": blocker,
				"due_at":         dueAt,
			}
			if sourceInvalidated {
				row["source_invalidated"] = true
				row["source_note"] = "原来源录音已删除"
			}
			rows = append(rows, row)
			excerpt := obj
			if blocker != "" {
				excerpt = "阻塞原因：" + blocker
			}
			citeRecID := srcRecID
			if sourceInvalidated {
				citeRecID = ""
			}
			if appendCitation(citationDTO{
				Kind:        "todo",
				ID:          item.ID,
				Title:       title,
				Excerpt:     excerpt,
				RecordingID: citeRecID,
				Status:      st,
				FactState:   "active",
			}) {
				counts.Todos++
			}
		}
		encoded, _ := json.Marshal(map[string]any{"todos": rows})
		return string(encoded)

	case "search_people":
		query := strings.TrimSpace(asString(args["query"]))
		contactID := strings.TrimSpace(asString(args["contact_id"]))
		if contactID == "" {
			contactID = req.ContactID
		}
		contactsPage, errC := engine.List(ctx, domainrec.ContactObject, runtimeengine.Query{
			Pagination:   runtimeengine.OffsetPage(1, 10),
			Search:       query,
			SearchFields: []string{"name", "notes"},
			Sorts:        []runtimeengine.Sort{{Field: "updated_at", Direction: "desc"}},
		})
		recordErr("contacts", errC)
		contactRows := make([]map[string]any, 0)
		if errC == nil {
			for _, item := range contactsPage.Items {
				if contactID != "" && item.ID != contactID {
					continue
				}
				if asString(item.Fields["status"]) == "deleting" {
					continue
				}
				nameVal := asString(item.Fields["name"])
				notesVal := asString(item.Fields["notes"])
				contactRows = append(contactRows, map[string]any{
					"id": item.ID, "name": nameVal, "notes": notesVal, "type": "contact_profile_note",
				})
				if appendCitation(citationDTO{
					Kind: "contact", ID: item.ID, Title: nameVal, Excerpt: notesVal, Status: asString(item.Fields["status"]), FactState: "note",
				}) {
					counts.Contacts++
				}
			}
		}

		memFilters := map[string]any{}
		if contactID != "" {
			memFilters[domainrec.FieldContact] = contactID
		}
		memPage, errM := engine.List(ctx, domainrec.PersonMemoryObject, runtimeengine.Query{
			Pagination:   runtimeengine.OffsetPage(1, 10),
			Search:       query,
			SearchFields: []string{"content"},
			Filters:      memFilters,
			Sorts:        []runtimeengine.Sort{{Field: "updated_at", Direction: "desc"}},
		})
		recordErr("memories", errM)
		memRows := make([]map[string]any, 0)
		if errM == nil {
			for _, item := range memPage.Items {
				if asString(item.Fields["status"]) == "removed" {
					continue
				}
				if memContactID := asString(item.Fields[domainrec.FieldContact]); memContactID != "" && !isContactActive(memContactID) {
					continue
				}
				content := asString(item.Fields["content"])
				recID, segID, startMS, endMS := "", "", int64(0), int64(0)
				if evPage, evErr := engine.List(ctx, domainrec.MemoryEvidenceObject, runtimeengine.Query{
					Pagination: runtimeengine.OffsetPage(1, 1),
					Filters:    map[string]any{"memory": item.ID},
				}); evErr == nil && len(evPage.Items) > 0 {
					ev := evPage.Items[0]
					recID = asString(ev.Fields[domainrec.FieldRecording])
					segID = asString(ev.Fields["segment"])
					startMS = asInt64(ev.Fields["start_ms"])
					endMS = asInt64(ev.Fields["end_ms"])
				}
				if recID != "" && !isRecordingActive(recID) {
					continue
				}
				title := resolveRecordingTitle(recID)
				if recID == "" {
					title = "已确认人物记忆"
				}
				memRows = append(memRows, map[string]any{
					"id": item.ID, "content": content, "recording_title": title, "start_ms": startMS, "type": "confirmed_person_memory",
				})
				if appendCitation(citationDTO{
					Kind: "person_memory", ID: item.ID, Title: title, Excerpt: content,
					RecordingID: recID, SegmentID: segID, StartMS: startMS, EndMS: endMS,
					Status: asString(item.Fields["status"]), FactState: "confirmed",
				}) {
					counts.Memories++
				}
			}
		}
		encoded, _ := json.Marshal(map[string]any{"contacts": contactRows, "confirmed_memories": memRows})
		return string(encoded)

	case "search_recordings":
		query := strings.TrimSpace(asString(args["query"]))
		recIDFilter := strings.TrimSpace(asString(args["recording_id"]))
		if recIDFilter == "" {
			recIDFilter = req.RecordingID
		}
		filters := map[string]any{}
		if recIDFilter != "" {
			filters[domainrec.FieldRecording] = recIDFilter
		}
		segPage, errSeg := engine.List(ctx, domainrec.TranscriptSegmentObject, runtimeengine.Query{
			Pagination:   runtimeengine.OffsetPage(1, 8),
			Search:       query,
			SearchFields: []string{"text"},
			Filters:      filters,
			Sorts:        []runtimeengine.Sort{{Field: "updated_at", Direction: "desc"}},
		})
		recordErr("transcripts", errSeg)
		segRows := make([]map[string]any, 0)
		if errSeg == nil {
			for _, item := range segPage.Items {
				if isSuperseded(item.Fields) {
					continue
				}
				recID := asString(item.Fields[domainrec.FieldRecording])
				if recID != "" && !isRecordingActive(recID) {
					continue
				}
				title := resolveRecordingTitle(recID)
				startMS := asInt64(item.Fields["start_ms"])
				text := asString(item.Fields["text"])
				segRows = append(segRows, map[string]any{
					"recording_title": title, "time": formatMS(startMS), "text": text,
				})
				if appendCitation(citationDTO{
					Kind: "transcript", ID: item.ID, Title: title, Excerpt: text,
					RecordingID: recID, SegmentID: item.ID, StartMS: startMS, EndMS: asInt64(item.Fields["end_ms"]), FactState: "confirmed",
				}) {
					counts.Transcripts++
				}
			}
		}
		sumPage, errSum := engine.List(ctx, domainrec.RecordingSummaryObject, runtimeengine.Query{
			Pagination:   runtimeengine.OffsetPage(1, 6),
			Search:       query,
			SearchFields: []string{"text"},
			Filters:      filters,
			Sorts:        []runtimeengine.Sort{{Field: "updated_at", Direction: "desc"}},
		})
		recordErr("summaries", errSum)
		sumRows := make([]map[string]any, 0)
		if errSum == nil {
			for _, item := range sumPage.Items {
				st := asString(item.Fields["status"])
				if st == "removed" {
					continue
				}
				recID := asString(item.Fields[domainrec.FieldRecording])
				if recID != "" && !isRecordingActive(recID) {
					continue
				}
				title := resolveRecordingTitle(recID)
				startMS := asInt64(item.Fields["start_ms"])
				text := asString(item.Fields["text"])
				sumRows = append(sumRows, map[string]any{
					"recording_title": title, "time": formatMS(startMS), "status": st, "text": text,
				})
				factState := "confirmed"
				if st == "draft" {
					factState = "draft"
				}
				if appendCitation(citationDTO{
					Kind: "summary", ID: item.ID, Title: title, Excerpt: text,
					RecordingID: recID, SegmentID: asString(item.Fields["segment"]), StartMS: startMS, EndMS: asInt64(item.Fields["end_ms"]),
					Status: st, FactState: factState,
				}) {
					counts.Summaries++
				}
			}
		}
		encoded, _ := json.Marshal(map[string]any{"transcripts": segRows, "summaries": sumRows})
		return string(encoded)

	case "search_commitments":
		filters := map[string]any{}
		if cid := strings.TrimSpace(asString(args["contact_id"])); cid != "" {
			filters[domainrec.FieldContact] = cid
		} else if req.ContactID != "" {
			filters[domainrec.FieldContact] = req.ContactID
		}
		if st := strings.TrimSpace(asString(args["status"])); st != "" && st != "overdue" {
			filters["status"] = st
		}
		page, err := engine.List(ctx, domainrec.CommitmentItemObject, runtimeengine.Query{
			Pagination:   runtimeengine.OffsetPage(1, 20),
			Search:       strings.TrimSpace(asString(args["query"])),
			SearchFields: []string{"title", "quote", "speaker_label"},
			Filters:      filters,
			Sorts:        []runtimeengine.Sort{{Field: "updated_at", Direction: "desc"}},
		})
		recordErr("commitments", err)
		if err != nil {
			return fmt.Sprintf(`{"error":"commitments_%s"}`, classifySourceError(err))
		}
		nowMs := time.Now().UTC().UnixMilli()
		onlyOverdue := strings.TrimSpace(asString(args["status"])) == "overdue"
		rows := make([]map[string]any, 0, len(page.Items))
		for _, item := range page.Items {
			recID := asString(item.Fields[domainrec.FieldRecording])
			if recID != "" && !isRecordingActive(recID) {
				continue
			}
			dto := recordToCommitmentDTO(item, resolveRecordingTitle(recID), "", nowMs)
			if onlyOverdue && !dto.IsOverdue {
				continue
			}
			rows = append(rows, map[string]any{
				"id":              dto.ID,
				"title":           dto.Title,
				"direction":       dto.Direction,
				"status":          dto.Status,
				"is_overdue":      dto.IsOverdue,
				"recording_title": dto.RecordingTitle,
				"time":            formatMS(dto.StartMS),
				"quote":           dto.Quote,
			})
			appendCitation(citationDTO{
				Kind:        "commitment",
				ID:          dto.ID,
				Title:       dto.Title,
				Excerpt:     dto.Quote,
				RecordingID: dto.RecordingID,
				SegmentID:   dto.SegmentID,
				StartMS:     dto.StartMS,
				EndMS:       dto.EndMS,
				Status:      dto.Status,
				FactState:   "confirmed",
			})
		}
		encoded, _ := json.Marshal(map[string]any{"commitments": rows})
		return string(encoded)

	case "list_external_signals":
		filters := map[string]any{}
		if st := strings.TrimSpace(asString(args["status"])); st != "" {
			filters[domainctx.FieldItemStatus] = st
		}
		page, err := engine.List(ctx, domainctx.ObjectItem, runtimeengine.Query{
			Pagination:   runtimeengine.OffsetPage(1, 10),
			Search:       strings.TrimSpace(asString(args["query"])),
			SearchFields: []string{domainctx.FieldItemTitle, domainctx.FieldItemSummary, domainctx.FieldItemTopic},
			Filters:      filters,
			Sorts:        []runtimeengine.Sort{{Field: "updated_at", Direction: "desc"}},
		})
		recordErr("contexts", err)
		if err != nil {
			return fmt.Sprintf(`{"error":"contexts_%s"}`, classifySourceError(err))
		}
		rows := make([]map[string]any, 0, len(page.Items))
		for _, item := range page.Items {
			title := asString(item.Fields[domainctx.FieldItemTitle])
			summary := asString(item.Fields[domainctx.FieldItemSummary])
			st := asString(item.Fields[domainctx.FieldItemStatus])
			rows = append(rows, map[string]any{
				"id": item.ID, "title": title, "summary": summary, "kind": asString(item.Fields[domainctx.FieldItemKind]), "status": st,
			})
			if appendCitation(citationDTO{
				Kind: "context", ID: item.ID, Title: title, Excerpt: summary, Status: st, FactState: "active",
			}) {
				counts.Contexts++
			}
		}
		encoded, _ := json.Marshal(map[string]any{"signals": rows})
		return string(encoded)

	case "create_todo":
		title := strings.TrimSpace(asString(args["title"]))
		if title == "" {
			return `{"error":"title is required"}`
		}
		priority := strings.TrimSpace(asString(args["priority"]))
		if priority == "" {
			priority = domaintodo.PriorityNormal
		}
		res, err := engine.InvokeAction(ctx, runtimeengine.ActionRequest{
			ActionKey:      domaintodo.ActionCreateTodo,
			ObjectKey:      domaintodo.ObjectTodo,
			IdempotencyKey: "ask-ai-todo-" + rand.Text(),
			Input: domaintodo.CreateTodoInput{
				Title:     title,
				Objective: strings.TrimSpace(asString(args["objective"])),
				Status:    domaintodo.StatusPlanned,
				Priority:  priority,
				ActorKind: domaintodo.ActorWorkAgent,
			},
		})
		if err != nil {
			return fmt.Sprintf(`{"error":"%s"}`, err.Error())
		}
		todoMap, _ := res.Output["todo"].(map[string]any)
		todoID := asString(todoMap["id"])
		if appendCitation(citationDTO{
			Kind: "todo", ID: todoID, Title: title, Excerpt: strings.TrimSpace(asString(args["objective"])), Status: domaintodo.StatusPlanned, FactState: "confirmed",
		}) {
			counts.Todos++
		}
		encoded, _ := json.Marshal(map[string]any{"created": true, "id": todoID, "title": title})
		return string(encoded)

	case "search_attachment":
		if docStore == nil {
			return `{"error":"document store unavailable"}`
		}
		docID := strings.TrimSpace(asString(args["document_id"]))
		query := strings.TrimSpace(asString(args["query"]))
		limit := 4
		if v, ok := args["limit"].(float64); ok && v > 0 {
			limit = int(v)
		}
		tenant, user, ok := callerScope(ctx)
		if !ok {
			return `{"error":"unauthorized"}`
		}
		chunks, doc, err := docStore.searchDocument(ctx, tenant, user, docID, query, limit)
		if err != nil {
			return fmt.Sprintf(`{"error":"未找到文档索引 %s"}`, docID)
		}
		for _, ch := range chunks {
			appendCitation(citationDTO{
				Kind:      "document",
				ID:        fmt.Sprintf("%s#%d", docID, ch.Index),
				Title:     fmt.Sprintf("%s · %s (#%d)", doc.Name, ch.Section, ch.Index+1),
				Excerpt:   ch.Text,
				FactState: "confirmed",
			})
		}
		encoded, _ := json.Marshal(map[string]any{
			"document_id": doc.DocumentID,
			"name":        doc.Name,
			"total_chars": doc.TotalChars,
			"chunk_count": doc.ChunkCount,
			"matches":     chunks,
		})
		return string(encoded)

	case "read_attachment_chunk":
		if docStore == nil {
			return `{"error":"document store unavailable"}`
		}
		docID := strings.TrimSpace(asString(args["document_id"]))
		startChunk := 0
		if v, ok := args["start_chunk"].(float64); ok && v >= 0 {
			startChunk = int(v)
		}
		count := 2
		if v, ok := args["count"].(float64); ok && v > 0 {
			count = int(v)
		}
		if count > 4 {
			count = 4
		}
		tenant, user, ok := callerScope(ctx)
		if !ok {
			return `{"error":"unauthorized"}`
		}
		doc, err := docStore.loadDocument(ctx, tenant, user, docID)
		if err != nil {
			return fmt.Sprintf(`{"error":"未找到文档索引 %s"}`, docID)
		}
		if startChunk >= len(doc.Chunks) {
			return fmt.Sprintf(`{"document_id":"%s","chunk_count":%d,"chunks":[]}`, docID, len(doc.Chunks))
		}
		end := startChunk + count
		if end > len(doc.Chunks) {
			end = len(doc.Chunks)
		}
		slice := doc.Chunks[startChunk:end]
		for _, ch := range slice {
			appendCitation(citationDTO{
				Kind:      "document",
				ID:        fmt.Sprintf("%s#%d", docID, ch.Index),
				Title:     fmt.Sprintf("%s · %s (#%d)", doc.Name, ch.Section, ch.Index+1),
				Excerpt:   ch.Text,
				FactState: "confirmed",
			})
		}
		encoded, _ := json.Marshal(map[string]any{
			"document_id": doc.DocumentID,
			"name":        doc.Name,
			"total_chars": doc.TotalChars,
			"chunk_count": doc.ChunkCount,
			"chunks":      slice,
		})
		return string(encoded)

	case "discover_plugin_tools":
		if mcpStore == nil {
			return `{"tools":[]}`
		}
		tenant, user, ok := callerScope(ctx)
		if !ok {
			return `{"error":"unauthorized"}`
		}
		query := strings.TrimSpace(asString(args["query"]))
		limit := 5
		if v, ok := args["limit"].(float64); ok && v > 0 {
			limit = int(v)
		}
		tools, err := mcpStore.SearchTools(ctx, tenant, user, query, limit)
		if err != nil {
			return fmt.Sprintf(`{"error":"%s"}`, err.Error())
		}
		encoded, _ := json.Marshal(map[string]any{"tools": tools, "count": len(tools)})
		return string(encoded)

	case "call_plugin_tool":
		if mcpStore == nil {
			return `{"error":"plugin store unavailable"}`
		}
		tenant, user, ok := callerScope(ctx)
		if !ok {
			return `{"error":"unauthorized"}`
		}
		pluginID := strings.TrimSpace(asString(args["plugin_id"]))
		toolName := strings.TrimSpace(asString(args["tool_name"]))
		if _, authErr := mcpStore.ResolveAuthorizedConnection(ctx, tenant, user, pluginID, toolName); authErr != nil {
			return fmt.Sprintf(`{"error":"blocked_by_enterprise_policy","reason":"%s"}`, authErr.Error())
		}
		toolArgs, _ := args["arguments"].(map[string]any)
		if toolArgs == nil {
			toolArgs = map[string]any{}
		}
		result, err := mcpStore.CallTool(ctx, tenant, user, pluginID, toolName, toolArgs)
		if err != nil {
			return fmt.Sprintf(`{"error":"%s"}`, err.Error())
		}
		appendCitation(citationDTO{
			Kind:      "plugin",
			ID:        pluginID + ":" + toolName,
			Title:     fmt.Sprintf("插件 · %s", toolName),
			Excerpt:   result,
			FactState: "confirmed",
		})
		encoded, _ := json.Marshal(map[string]any{"plugin_id": pluginID, "tool_name": toolName, "result": result})
		return string(encoded)

	default:
		return `{"error":"unknown_tool"}`
	}
}

func isSuperseded(fields map[string]any) bool {
	if fields == nil {
		return false
	}
	if v, ok := fields["superseded"].(bool); ok {
		return v
	}
	return false
}

func allQueriedSourcesFailed(statuses map[string]string) bool {
	if len(statuses) == 0 {
		return false
	}
	for _, st := range statuses {
		if st == "ok" {
			return false
		}
	}
	return true
}
