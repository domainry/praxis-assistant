package recording

import (
	"context"
	"errors"
)

const (
	CodeInferenceCancelled       = "recorder.inference_cancelled"
	CodeInferenceAuth            = "recorder.inference_auth"
	CodeInferenceLoading         = "recorder.inference_loading"
	CodeSpeakerDiarizationFailed = "recorder.speaker_diarization_failed"
	CodeVoiceOverlapUnavailable  = "recorder.voice_overlap_unavailable"
)

// PublicFailure projects only recognized codes and product-owned text into
// the browser and diagnostics. Provider errors and payloads stay internal.
func PublicFailure(code string) InferenceFailure {
	message, known := publicFailureMessages[code]
	if !known {
		code = CodeInferenceFailed
		message = publicFailureMessages[code]
	}
	return InferenceFailure{Code: code, Message: message}
}

func InferenceFailureNotice(cause error) InferenceFailure {
	if errors.Is(cause, context.Canceled) {
		return PublicFailure(CodeInferenceCancelled)
	}
	var failure *InferenceFailure
	if errors.As(cause, &failure) && failure != nil {
		return PublicFailure(failure.Code)
	}
	return PublicFailure(CodeInferenceFailed)
}

var publicFailureMessages = map[string]string{
	CodeInferenceFailed:              "语音分析失败，请重试。",
	CodeInferenceCancelled:           "推理请求已取消。",
	CodeInferenceAuth:                "语音推理服务鉴权失败，请联系管理员核对推理服务配置。",
	CodeInferenceLoading:             "语音模型尚未完成启动，请稍后重试。",
	CodeSpeakerDiarizationFailed:     "说话人分离失败，请核对推理服务配置后继续转录。",
	CodeInferenceUnavailable:         "暂时无法连接语音推理服务，请稍后重试。",
	CodeInferenceBusy:                "推理服务正在处理其他录音，请稍后重试。",
	CodeInferenceTimeout:             "语音推理超时，请重试。",
	CodeNoSpeech:                     "这条录音中没有检测到可转录的语音。",
	CodeInvalidTranscript:            "模型返回的转录或时间戳无效，请重试。",
	CodeAnalysisConfigurationChanged: "语音分析配置在处理期间发生变化。继续转录将按当前配置重新分析整条录音。",
	CodeInvalidAudio:                 "无法读取有效音轨，请检查录音格式或完整性。",
	CodeAudioTooLong:                 "音频时长超出上限。",
	CodeAudioTimeout:                 "音频转码超时，请尝试更短的音频。",
	CodeAudioStorage:                 "暂时无法读取或保存录音音频，请重试。",
	VoiceNoCandidate:                 "没有足够长的单人发言。",
	VoiceSampleQuality:               "片段的有效语音或录音质量未通过检查。",
	VoiceSampleOverlap:               "候选片段中检测到多人同时讲话，未找到合格的单人发言。",
	VoiceSampleTurn:                  "候选片段中检测到多人先后讲话，未找到合格的单人发言。",
	VoiceSampleOverlapAndTurn:        "候选片段中检测到多人同时讲话和先后讲话，声纹需要清晰的单人发言。",
	CodeVoiceOverlapUnavailable:      "声纹质检模型未就绪，请联系管理员检查推理配置。",
	CodeOverlapReviewUnavailable:     "同时讲话检测暂不可用。",
	CodeOverlapReviewInvalid:         "此播放位置缺少可检查的音频。",
	VoiceConfirmationChanged:         "标注时确认的发言已变更，请重新保存说话人标注。",
	VoiceConfirmationConflict:        "自动选中的声音与标注发言可能来自不同的人。人物标注已保留。",
	CodeSpeakerEvidenceChanged:       "采样的说话人区间已变更，请重新保存说话人标注。",
	CodeVoiceRangeChanged:            "采样期间场合边界已变化，可重新保存说话人标注以自动选段。",
	CodeVoiceConfigurationChanged:    "声纹模型或质量规则在选段时发生变化，可重新保存说话人标注后重试。",
	VoiceExtractionFailed:            "声纹提取失败，请重试。",
	VoiceVaultUnavailable:            "暂时无法安全读取或保存声纹。",
	VoiceGalleryEmpty:                "暂无可比对的已授权声纹。",
	VoiceGallerySingle:               "当前只有一位可比对的联系人，请通过回放确认身份。",
	VoiceSingleSourceLead:            "这位联系人的多条登记录音中，只有一条比其他联系人更相似。请先回听，再确认身份。",
	VoiceReviewDisagreement:          "初次比对和复核指向不同的人。复核时这位联系人有两条录音领先，请回听后再确认。",
	VoiceReferenceConflict:           "原音复核有分歧，可能是不同的人。请回听后手动标注。",
	VoiceMatchModelMismatch:          "已授权声纹与当前模型版本不同，请重新登记后再比对。",
	VoiceMatchStale:                  "来源声纹已失效，可手动标注。",
	VoiceMatchUnavailable:            "声纹比对暂不可用，可手动标注。",
}

func VoiceprintFailureNotice(code string) InferenceFailure {
	if code == VoiceNoCandidate {
		return InferenceFailure{Code: code, Message: "标注所在的场合区间没有足够长的单人发言。"}
	}
	if _, known := publicFailureMessages[code]; !known {
		code = VoiceExtractionFailed
	}
	return PublicFailure(code)
}

func VoiceMatchFailureNotice(code string) InferenceFailure {
	switch code {
	case CodeSpeakerEvidenceChanged:
		return InferenceFailure{Code: code, Message: "说话人曾被调整，请通过回放确认身份。"}
	case VoiceNoCandidate, VoiceSampleQuality:
		return InferenceFailure{Code: code, Message: "可用的单人发言不足，待人工标注。"}
	case CodeInferenceTimeout:
		return InferenceFailure{Code: code, Message: "声纹比对超时，可手动标注。"}
	case CodeVoiceOverlapUnavailable:
		return InferenceFailure{Code: code, Message: "声纹质检模型未就绪，可手动标注。"}
	case CodeVoiceConfigurationChanged:
		return InferenceFailure{Code: code, Message: "声纹配置在选段时发生变化，请通过回放确认身份。"}
	}
	if _, known := publicFailureMessages[code]; !known {
		code = VoiceMatchUnavailable
	}
	return PublicFailure(code)
}

func VoiceProbeRejected(code string) bool {
	switch code {
	case VoiceNoCandidate, VoiceSampleQuality, VoiceSampleOverlap, VoiceSampleTurn, VoiceSampleOverlapAndTurn:
		return true
	default:
		return false
	}
}
