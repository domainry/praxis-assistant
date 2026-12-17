package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/domainry/domainry-foundation/httpresponse"
	"github.com/domainry/domainry-foundation/requestcontext"
	"github.com/domainry/domainry-foundation/telemetry"
	"verdent.ai/verdent-recorder/backend/backend/internal/observability"
)

const (
	privateRuntimeAddr = "127.0.0.1:18081"
	runtimeUnavailable = "recorder.gateway_runtime_unavailable"
	streamInterrupted  = "recorder.gateway_response_interrupted"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(logger); err != nil {
		logger.Error("recorder_gateway_stopped",
			"error_code", "recorder.gateway_stopped",
			"error_message", "部署网关已停止，请检查 Runtime 服务和启动配置。")
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	command := exec.CommandContext(ctx, "/app/bin/product-runtime")
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	command.Env = environmentWithPrivateRuntime(os.Environ())
	if err := command.Start(); err != nil {
		return fmt.Errorf("start private Runtime: %w", err)
	}
	childErr := make(chan error, 1)
	go func() { childErr <- command.Wait() }()

	runtimeURL, err := url.Parse("http://" + privateRuntimeAddr)
	if err != nil {
		return err
	}
	proxy := httputil.NewSingleHostReverseProxy(runtimeURL)
	handler := newGatewayHandler(proxy, logger)
	if err := waitForRuntimeReady(ctx, runtimeURL.String()+"/ready", childErr); err != nil {
		return err
	}
	server := &http.Server{
		Addr:              publicAddress(),
		Handler:           observability.WrapHTTP("praxis-recorder", handler),
		ReadHeaderTimeout: 10 * time.Second,
	}
	serverErr := make(chan error, 1)
	go func() { serverErr <- server.ListenAndServe() }()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Shutdown(shutdownCtx)
	case err := <-childErr:
		return fmt.Errorf("private Runtime exited: %w", err)
	case err := <-serverErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func newGatewayHandler(proxy *httputil.ReverseProxy, logger *slog.Logger) http.Handler {
	// Proxy errors may include data from headers or an upstream response.
	proxy.ErrorLog = log.New(io.Discard, "", 0)
	proxy.ErrorHandler = func(response http.ResponseWriter, request *http.Request, _ error) {
		if request.Context().Err() != nil {
			return
		}
		requestID := requestcontext.NewRequestID()
		response.Header().Set(telemetry.RequestIDHeader, requestID)
		response.Header().Set("Cache-Control", "no-store")
		logger.ErrorContext(request.Context(), "recorder_gateway_proxy_failed",
			"request_id", requestID,
			"http_status", http.StatusBadGateway,
			"error_code", runtimeUnavailable,
			"error_message", "暂时无法连接录音服务，请稍后重试。")
		httpresponse.WriteError(response, request, httpresponse.Failure{
			Status: http.StatusBadGateway, Code: runtimeUnavailable,
		})
	}
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		request.Header.Del("X-Domainry-Initial-Credential-Token")
		defer func() {
			if failure := recover(); failure != nil {
				// Once headers have been sent, the only valid response is to abort
				// the stream. Keep its Runtime request ID for diagnosis.
				if failure == http.ErrAbortHandler && request.Context().Err() == nil {
					logger.ErrorContext(request.Context(), "recorder_gateway_stream_failed",
						"request_id", requestcontext.NormalizeTraceID(response.Header().Get(telemetry.RequestIDHeader)),
						"error_code", streamInterrupted,
						"error_message", "录音服务的响应传输中断。")
				}
				panic(failure)
			}
		}()
		proxy.ServeHTTP(response, request)
	})
}

func waitForRuntimeReady(ctx context.Context, endpoint string, childErr <-chan error) error {
	client := &http.Client{Timeout: 2 * time.Second}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		response, err := client.Get(endpoint)
		if err == nil {
			_ = response.Body.Close()
			if response.StatusCode == http.StatusOK {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-childErr:
			return fmt.Errorf("private Runtime exited before readiness: %w", err)
		case <-ticker.C:
		}
	}
}

func environmentWithPrivateRuntime(environment []string) []string {
	filtered := make([]string, 0, len(environment)+1)
	for _, entry := range environment {
		if !strings.HasPrefix(entry, "HTTP_PUBLIC_ADDR=") {
			filtered = append(filtered, entry)
		}
	}
	return append(filtered, "HTTP_PUBLIC_ADDR="+privateRuntimeAddr)
}

func publicAddress() string {
	if configured := strings.TrimSpace(os.Getenv("HTTP_PUBLIC_ADDR")); configured != "" {
		return configured
	}
	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "8080"
	}
	return ":" + port
}
