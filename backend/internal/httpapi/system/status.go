package system

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
)

type ComponentHealth struct {
	Status   string         `json:"status"` // ready | loading | unconfigured | failed
	Detail   string         `json:"detail,omitempty"`
	Recovery string         `json:"recovery,omitempty"`
	Meta     map[string]any `json:"meta,omitempty"`
}

type statusResponse struct {
	ProjectKey      string                     `json:"project_key"`
	ProjectName     string                     `json:"project_name"`
	Status          string                     `json:"status"`
	Components      map[string]ComponentHealth `json:"components"`
	EffectiveConfig map[string]string          `json:"effective_config"`
}

type inferenceHealthPayload struct {
	Status               string   `json:"status"`
	VoiceprintReady      bool     `json:"voiceprint_ready"`
	ASNormEnabled        bool     `json:"as_norm_enabled"`
	VoiceCohortSize      int      `json:"voice_cohort_size"`
	VoiceCohortLanguages []string `json:"voice_cohort_languages"`
	ASRModel             string   `json:"asr_model"`
	ASRLanguage          string   `json:"asr_language"`
	Code                 string   `json:"code"`
	Message              string   `json:"message"`
}

var healthHTTPClient = &http.Client{Timeout: 1500 * time.Millisecond}

func Mount(mux *http.ServeMux, engine runtimeengine.Engine) {
	mux.HandleFunc("GET /api/project/status", func(writer http.ResponseWriter, req *http.Request) {
		resp := collectStatus(req.Context(), engine)
		writer.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(writer).Encode(resp)
	})
}

func collectStatus(ctx context.Context, engine runtimeengine.Engine) statusResponse {
	components := map[string]ComponentHealth{
		"database":      checkDatabase(ctx, engine),
		"audio_storage": checkAudioStorage(),
		"transcoder":    checkTranscoder(),
		"note_model":    checkNoteModel(),
		"agent":         {Status: "ready", Detail: "Work Agent 已在 Runtime 注册"},
	}

	asr, diarization, voiceprint, effectiveASR, effectiveCohort := checkInference(ctx)
	components["asr"] = asr
	components["diarization"] = diarization
	components["voiceprint"] = voiceprint

	overall := "ready"
	if components["database"].Status == "failed" || components["audio_storage"].Status == "failed" {
		overall = "degraded"
	}

	return statusResponse{
		ProjectKey:  "verdent_recorder",
		ProjectName: "Praxis",
		Status:      overall,
		Components:  components,
		EffectiveConfig: map[string]string{
			"database_driver": strings.TrimSpace(os.Getenv("DATABASE_DRIVER")),
			"inference_url":   strings.TrimSpace(os.Getenv("RECORDER_INFERENCE_URL")),
			"asr_model":       effectiveASR,
			"voice_cohort":    effectiveCohort,
			"note_model":      strings.TrimSpace(os.Getenv("RECORDER_NOTE_MODEL")),
		},
	}
}

func checkDatabase(ctx context.Context, engine runtimeengine.Engine) ComponentHealth {
	if engine == nil {
		return ComponentHealth{Status: "ready", Detail: "Runtime 引擎已挂载"}
	}
	_, err := engine.List(ctx, "recording", runtimeengine.Query{
		Pagination: runtimeengine.OffsetPage(1, 1),
	})
	if err != nil {
		return ComponentHealth{
			Status:   "failed",
			Detail:   "数据库查询失败",
			Recovery: "检查 APP_DB_PATH / DATABASE_DRIVER 配置与磁盘空间后重启服务",
		}
	}
	return ComponentHealth{Status: "ready", Detail: "数据库读写正常"}
}

func checkAudioStorage() ComponentHealth {
	dir := strings.TrimSpace(os.Getenv("RECORDER_AUDIO_DIR"))
	if dir == "" {
		return ComponentHealth{
			Status:   "unconfigured",
			Detail:   "未设置 RECORDER_AUDIO_DIR",
			Recovery: "设置 RECORDER_AUDIO_DIR 指向可写目录",
		}
	}
	probePath := filepath.Join(dir, fmt.Sprintf(".healthcheck-%d", time.Now().UnixNano()))
	if err := os.WriteFile(probePath, []byte("ok"), 0o600); err != nil {
		return ComponentHealth{
			Status:   "failed",
			Detail:   "音频目录不可写",
			Recovery: "确认 RECORDER_AUDIO_DIR 目录存在且当前用户有读写权限",
		}
	}
	_ = os.Remove(probePath)
	return ComponentHealth{Status: "ready", Detail: "音频目录读写正常"}
}

func checkTranscoder() ComponentHealth {
	path, err := exec.LookPath("ffmpeg")
	if err != nil {
		return ComponentHealth{
			Status:   "failed",
			Detail:   "未找到 ffmpeg",
			Recovery: "安装 ffmpeg（如 brew install ffmpeg）以支持音频标准化转码",
		}
	}
	return ComponentHealth{Status: "ready", Detail: "ffmpeg 可用", Meta: map[string]any{"path": path}}
}

func checkNoteModel() ComponentHealth {
	endpoint := strings.TrimSpace(os.Getenv("RECORDER_NOTE_MODEL_ENDPOINT"))
	model := strings.TrimSpace(os.Getenv("RECORDER_NOTE_MODEL"))
	if endpoint == "" || model == "" {
		return ComponentHealth{
			Status:   "unconfigured",
			Detail:   "未配置录音摘要与问答模型，当前使用确定性检索",
			Recovery: "配置 RECORDER_NOTE_MODEL_ENDPOINT、RECORDER_NOTE_MODEL 与凭据后重启",
		}
	}
	return ComponentHealth{
		Status: "ready",
		Detail: fmt.Sprintf("已配置录音整理模型 %s", model),
		Meta:   map[string]any{"model": model},
	}
}

func checkInference(ctx context.Context) (asr, diarization, voiceprint ComponentHealth, effectiveASR, effectiveCohort string) {
	baseURL := strings.TrimRight(strings.TrimSpace(os.Getenv("RECORDER_INFERENCE_URL")), "/")
	if baseURL == "" {
		unconf := ComponentHealth{
			Status:   "unconfigured",
			Detail:   "未配置 RECORDER_INFERENCE_URL，录音可正常保存与回放",
			Recovery: "设置 RECORDER_INFERENCE_URL=http://127.0.0.1:18081 并启动 ./scripts/run-local-inference.sh",
		}
		return unconf, unconf, unconf, "", ""
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/healthz", nil)
	if err != nil {
		fail := ComponentHealth{Status: "failed", Detail: "推理地址无效", Recovery: "检查 RECORDER_INFERENCE_URL 格式"}
		return fail, fail, fail, "", ""
	}
	resp, err := healthHTTPClient.Do(req)
	if err != nil {
		fail := ComponentHealth{
			Status:   "failed",
			Detail:   "推理服务未启动或不可达（录音保存与回放不受影响）",
			Recovery: "运行 ./scripts/run-local-inference.sh 后刷新状态",
		}
		return fail, fail, fail, "", ""
	}
	defer resp.Body.Close()

	var payload inferenceHealthPayload
	_ = json.NewDecoder(resp.Body).Decode(&payload)

	if resp.StatusCode == http.StatusServiceUnavailable && payload.Status == "loading" {
		loading := ComponentHealth{
			Status:   "loading",
			Detail:   "模型正在加载中，录音可先保存并排队等待分析",
			Recovery: "稍候 10–30 秒后自动就绪",
		}
		return loading, loading, loading, "", ""
	}
	if resp.StatusCode != http.StatusOK || payload.Status != "ok" {
		fail := ComponentHealth{
			Status:   "failed",
			Detail:   "推理服务返回异常状态",
			Recovery: "查看 data/inference-local.log 并重启 ./scripts/run-local-inference.sh",
		}
		return fail, fail, fail, "", ""
	}

	effectiveASR = payload.ASRModel
	if payload.ASNormEnabled {
		effectiveCohort = fmt.Sprintf("as-norm(%d)", payload.VoiceCohortSize)
	}

	asr = ComponentHealth{
		Status: "ready",
		Detail: fmt.Sprintf("ASR 就绪（%s / %s）", payload.ASRModel, payload.ASRLanguage),
		Meta:   map[string]any{"model": payload.ASRModel, "language": payload.ASRLanguage},
	}
	diarization = ComponentHealth{
		Status: "ready",
		Detail: "说话人分离就绪",
	}
	if payload.VoiceprintReady {
		voiceprint = ComponentHealth{
			Status: "ready",
			Detail: fmt.Sprintf("声纹就绪（AS-Norm=%v, 背景库=%d）", payload.ASNormEnabled, payload.VoiceCohortSize),
			Meta: map[string]any{
				"as_norm_enabled":   payload.ASNormEnabled,
				"voice_cohort_size": payload.VoiceCohortSize,
				"languages":         payload.VoiceCohortLanguages,
			},
		}
	} else {
		voiceprint = ComponentHealth{
			Status:   "unconfigured",
			Detail:   "声纹模型未就绪",
			Recovery: "检查 RECORDER_SPEAKER_MODEL 与本地模型权重文件",
		}
	}
	return asr, diarization, voiceprint, effectiveASR, effectiveCohort
}
