package assistant

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
)

func TestS3ObjectStoreRoundTrip(t *testing.T) {
	var mu sync.Mutex
	objects := map[string][]byte{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		// Path style: /<bucket>/<key> or /<bucket>?list-type=2&prefix=...
		trimmed := strings.TrimPrefix(r.URL.Path, "/")
		parts := strings.SplitN(trimmed, "/", 2)
		if len(parts) == 0 || parts[0] != "test-bucket" {
			http.NotFound(w, r)
			return
		}
		key := ""
		if len(parts) == 2 {
			key = parts[1]
		}

		switch {
		case r.Method == http.MethodPut && key != "":
			body, _ := io.ReadAll(r.Body)
			objects[key] = body
			w.WriteHeader(http.StatusOK)

		case r.Method == http.MethodGet && key != "":
			data, ok := objects[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`<Error><Code>NoSuchKey</Code></Error>`))
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)

		case r.Method == http.MethodGet && r.URL.Query().Get("list-type") == "2":
			prefix := r.URL.Query().Get("prefix")
			var contents strings.Builder
			for k := range objects {
				if strings.HasPrefix(k, prefix) {
					contents.WriteString("<Contents><Key>")
					_ = xml.EscapeText(&contents, []byte(k))
					contents.WriteString("</Key></Contents>")
				}
			}
			w.Header().Set("Content-Type", "application/xml")
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><ListBucketResult><IsTruncated>false</IsTruncated>` + contents.String() + `</ListBucketResult>`))

		case r.Method == http.MethodPost && r.URL.RawQuery == "delete=":
			var req struct {
				Objects []struct {
					Key string `xml:"Key"`
				} `xml:"Object"`
			}
			_ = xml.NewDecoder(r.Body).Decode(&req)
			for _, obj := range req.Objects {
				delete(objects, obj.Key)
			}
			w.Header().Set("Content-Type", "application/xml")
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><DeleteResult></DeleteResult>`))

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	t.Setenv("PRAXIS_S3_BUCKET", "test-bucket")
	t.Setenv("PRAXIS_S3_ENDPOINT", srv.URL)
	t.Setenv("PRAXIS_S3_REGION", "us-east-1")
	t.Setenv("PRAXIS_S3_ACCESS_KEY_ID", "test-ak")
	t.Setenv("PRAXIS_S3_SECRET_ACCESS_KEY", "test-sk")
	t.Setenv("PRAXIS_S3_PREFIX", "praxis-test")

	store, err := S3ObjectStoreFromEnvironment(context.Background())
	if err != nil || store == nil {
		t.Fatalf("S3ObjectStoreFromEnvironment failed: store=%v err=%v", store, err)
	}
	if store.BackendName() != "s3" {
		t.Fatalf("expected s3 backend name, got %s", store.BackendName())
	}

	ctx := context.Background()
	if err := store.PutObject(ctx, "docs/t1/u1/doc_1.json", []byte(`{"ok":true}`), "application/json"); err != nil {
		t.Fatalf("PutObject failed: %v", err)
	}
	got, err := store.GetObject(ctx, "docs/t1/u1/doc_1.json")
	if err != nil || string(got) != `{"ok":true}` {
		t.Fatalf("GetObject mismatch: got=%q err=%v", string(got), err)
	}
	keys, err := store.ListObjects(ctx, "docs/t1/u1/")
	if err != nil || len(keys) != 1 || keys[0] != "docs/t1/u1/doc_1.json" {
		t.Fatalf("ListObjects mismatch: keys=%v err=%v", keys, err)
	}
	if err := store.DeletePrefix(ctx, "docs/t1/u1/"); err != nil {
		t.Fatalf("DeletePrefix failed: %v", err)
	}
	if _, err := store.GetObject(ctx, "docs/t1/u1/doc_1.json"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist after delete, got %v", err)
	}
}
