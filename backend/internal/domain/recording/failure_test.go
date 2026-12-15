package recording

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestInferenceFailureNoticeUsesOnlyPublicCodeAndMessage(t *testing.T) {
	cases := []struct {
		name string
		err  error
		code string
	}{
		{"known", fmt.Errorf("dependency output: %w", &InferenceFailure{Code: CodeNoSpeech, Message: "untrusted output"}), CodeNoSpeech},
		{"unknown", &InferenceFailure{Code: "untrusted code", Message: "untrusted output"}, CodeInferenceFailed},
		{"untyped", errors.New("untrusted output"), CodeInferenceFailed},
		{"cancelled", fmt.Errorf("dependency output: %w", context.Canceled), CodeInferenceCancelled},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			notice := InferenceFailureNotice(tc.err)
			if notice.Code != tc.code || notice.Message != publicFailureMessages[tc.code] || notice.Message == "" {
				t.Fatalf("unexpected public failure %#v", notice)
			}
		})
	}
}
