package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/domainry/domainry-foundation/httpresponse"
	"github.com/domainry/domainry-foundation/requestcontext"
	"github.com/domainry/domainry-foundation/telemetry"
)

func TestGatewayStripsCredentialTokenFromProxiedRequests(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if request.Header.Get("X-Domainry-Initial-Credential-Token") != "" {
			t.Error("credential token reached Runtime")
		}
		response.WriteHeader(http.StatusNoContent)
	}))
	defer upstream.Close()
	target, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	handler := newGatewayHandler(httputil.NewSingleHostReverseProxy(target), slog.New(slog.DiscardHandler))
	request := httptest.NewRequest(http.MethodGet, "/api/business", nil)
	request.Header.Set("X-Domainry-Initial-Credential-Token", "private")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("proxy status = %d", response.Code)
	}
}

func TestGatewayProxyFailureHasSafeCorrelatedResponse(t *testing.T) {
	const marker = "synthetic-private-protocol"
	proxy := httputil.NewSingleHostReverseProxy(&url.URL{Scheme: "http", Host: privateRuntimeAddr})
	proxy.Transport = gatewayRoundTripper(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusSwitchingProtocols,
			Header:     http.Header{"Connection": {"Upgrade"}, "Upgrade": {marker}},
			Body:       http.NoBody,
		}, nil
	})
	var logs bytes.Buffer
	handler := newGatewayHandler(proxy, slog.New(slog.NewJSONHandler(&logs, nil)))
	request := httptest.NewRequest(http.MethodGet, "/api/project/"+marker+"?q="+marker, nil)
	request.Header.Set("Connection", "Upgrade")
	request.Header.Set("Upgrade", "websocket")
	request.Header.Set("Authorization", "Bearer "+marker)
	request.Header.Set(telemetry.RequestIDHeader, marker)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	var failure httpresponse.ErrorResponse
	if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusBadGateway || failure.Code != runtimeUnavailable || failure.Message != http.StatusText(http.StatusBadGateway) {
		t.Fatalf("unexpected proxy failure: status=%d code=%s", response.Code, failure.Code)
	}
	if requestcontext.NormalizeTraceID(failure.RequestID) != failure.RequestID || failure.RequestID == "" ||
		response.Header().Get(telemetry.RequestIDHeader) != failure.RequestID || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("response should identify and avoid caching the failed request")
	}
	var event map[string]any
	if err := json.Unmarshal(logs.Bytes(), &event); err != nil {
		t.Fatal(err)
	}
	if event["error_code"] != failure.Code || event["request_id"] != failure.RequestID ||
		event["error_message"] != "暂时无法连接录音服务，请稍后重试。" ||
		strings.Contains(logs.String(), marker) || strings.Contains(response.Body.String(), marker) {
		t.Fatal("response and log must share the safe error code and request ID, without raw request data")
	}
	t.Log("HTTP 502 and JSON log share a generated request ID and error code; synthetic header and request values are absent")
}

func TestGatewayStreamReadFailureKeepsCommittedResponse(t *testing.T) {
	const requestID = "4bf92f3577b34da6a3ce929d0e0e4736"
	const marker = "synthetic-private-read-error"
	body := io.MultiReader(strings.NewReader("accepted part"), iotest.ErrReader(errors.New(marker)))
	proxy := httputil.NewSingleHostReverseProxy(&url.URL{Scheme: "http", Host: privateRuntimeAddr})
	proxy.Transport = gatewayRoundTripper(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusPartialContent,
			Header:     http.Header{telemetry.RequestIDHeader: {requestID}, "Content-Range": {"bytes 0-19/20"}},
			Body:       io.NopCloser(body),
		}, nil
	})
	var logs bytes.Buffer
	handler := newGatewayHandler(proxy, slog.New(slog.NewJSONHandler(&logs, nil)))
	request := httptest.NewRequest(http.MethodGet, "/api/project/recordings/example/audio", nil)
	request = request.WithContext(context.WithValue(request.Context(), http.ServerContextKey, &http.Server{}))
	response := httptest.NewRecorder()
	func() {
		defer func() {
			if recovered := recover(); recovered != http.ErrAbortHandler {
				t.Fatalf("stream failure must preserve the HTTP server abort, got %v", recovered)
			}
		}()
		handler.ServeHTTP(response, request)
	}()

	var event map[string]any
	if err := json.Unmarshal(logs.Bytes(), &event); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusPartialContent || response.Body.String() != "accepted part" ||
		event["error_code"] != streamInterrupted || event["request_id"] != requestID ||
		event["error_message"] != "录音服务的响应传输中断。" ||
		strings.Contains(logs.String(), marker) {
		t.Fatal("stream failure should only log a safe event for the existing partial response")
	}
	t.Log("interrupted audio response retained status 206 and its Runtime request ID, and emitted one safe event")
}

type gatewayRoundTripper func(*http.Request) (*http.Response, error)

func (transport gatewayRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}
