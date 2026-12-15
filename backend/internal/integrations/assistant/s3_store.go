// Package assistant provides external storage integrations for Praxis Ask AI attachments.
package assistant

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
)

// S3ObjectStore stores Ask AI attachment blobs, resumable upload chunks, and
// full-text document indexes in any S3-compatible object store (AWS S3, R2, OSS, MinIO).
type S3ObjectStore struct {
	client *s3.Client
	bucket string
	prefix string
}

// S3ObjectStoreFromEnvironment initializes an S3ObjectStore when PRAXIS_S3_BUCKET is set.
// Returns (nil, nil) when S3 is not configured so callers can fall back to local disk.
func S3ObjectStoreFromEnvironment(ctx context.Context) (*S3ObjectStore, error) {
	bucket := strings.TrimSpace(os.Getenv("PRAXIS_S3_BUCKET"))
	if bucket == "" {
		return nil, nil
	}
	region := strings.TrimSpace(os.Getenv("PRAXIS_S3_REGION"))
	if region == "" {
		region = "us-east-1"
	}
	endpoint := strings.TrimSpace(os.Getenv("PRAXIS_S3_ENDPOINT"))
	prefix := strings.Trim(strings.TrimSpace(os.Getenv("PRAXIS_S3_PREFIX")), "/")
	if prefix == "" {
		prefix = "praxis-assistant"
	}
	accessKey := strings.TrimSpace(os.Getenv("PRAXIS_S3_ACCESS_KEY_ID"))
	secretKey := strings.TrimSpace(os.Getenv("PRAXIS_S3_SECRET_ACCESS_KEY"))
	sessionToken := strings.TrimSpace(os.Getenv("PRAXIS_S3_SESSION_TOKEN"))

	loadOpts := []func(*awsconfig.LoadOptions) error{
		awsconfig.WithRegion(region),
	}
	if accessKey != "" || secretKey != "" {
		loadOpts = append(loadOpts, awsconfig.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(accessKey, secretKey, sessionToken),
		))
	}
	cfg, err := awsconfig.LoadDefaultConfig(ctx, loadOpts...)
	if err != nil {
		return nil, fmt.Errorf("load s3 config: %w", err)
	}

	forcePath := strings.EqualFold(strings.TrimSpace(os.Getenv("PRAXIS_S3_FORCE_PATH_STYLE")), "true")
	if os.Getenv("PRAXIS_S3_FORCE_PATH_STYLE") == "" && endpoint != "" {
		forcePath = true
	}

	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		if endpoint != "" {
			o.BaseEndpoint = aws.String(endpoint)
		}
		o.UsePathStyle = forcePath
	})

	store := &S3ObjectStore{
		client: client,
		bucket: bucket,
		prefix: prefix,
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("PRAXIS_S3_AUTO_CREATE_BUCKET")), "true") {
		if _, err := client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(bucket)}); err != nil {
			_, _ = client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)})
		}
	}
	return store, nil
}

func (s *S3ObjectStore) fullKey(key string) string {
	cleaned := strings.TrimPrefix(path.Clean("/"+key), "/")
	if s.prefix == "" {
		return cleaned
	}
	return s.prefix + "/" + cleaned
}

func (s *S3ObjectStore) stripPrefix(full string) string {
	if s.prefix == "" {
		return full
	}
	return strings.TrimPrefix(full, s.prefix+"/")
}

func (s *S3ObjectStore) BackendName() string { return "s3" }

func (s *S3ObjectStore) PutObject(ctx context.Context, key string, data []byte, contentType string) error {
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(s.bucket),
		Key:         aws.String(s.fullKey(key)),
		Body:        bytes.NewReader(data),
		ContentType: aws.String(contentType),
	})
	return err
}

func (s *S3ObjectStore) GetObject(ctx context.Context, key string) ([]byte, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(s.fullKey(key)),
	})
	if err != nil {
		if isS3NotFound(err) {
			return nil, os.ErrNotExist
		}
		return nil, err
	}
	defer out.Body.Close()
	return io.ReadAll(out.Body)
}

func (s *S3ObjectStore) ListObjects(ctx context.Context, prefix string) ([]string, error) {
	fullPrefix := s.fullKey(prefix)
	if strings.HasSuffix(prefix, "/") && !strings.HasSuffix(fullPrefix, "/") {
		fullPrefix += "/"
	}
	var keys []string
	paginator := s3.NewListObjectsV2Paginator(s.client, &s3.ListObjectsV2Input{
		Bucket: aws.String(s.bucket),
		Prefix: aws.String(fullPrefix),
	})
	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		for _, obj := range page.Contents {
			if obj.Key != nil {
				keys = append(keys, s.stripPrefix(*obj.Key))
			}
		}
	}
	return keys, nil
}

func (s *S3ObjectStore) DeletePrefix(ctx context.Context, prefix string) error {
	keys, err := s.ListObjects(ctx, prefix)
	if err != nil || len(keys) == 0 {
		return err
	}
	// S3 DeleteObjects supports up to 1000 keys per batch.
	for start := 0; start < len(keys); start += 1000 {
		end := start + 1000
		if end > len(keys) {
			end = len(keys)
		}
		objs := make([]types.ObjectIdentifier, 0, end-start)
		for _, k := range keys[start:end] {
			objs = append(objs, types.ObjectIdentifier{Key: aws.String(s.fullKey(k))})
		}
		if _, err := s.client.DeleteObjects(ctx, &s3.DeleteObjectsInput{
			Bucket: aws.String(s.bucket),
			Delete: &types.Delete{Objects: objs, Quiet: aws.Bool(true)},
		}); err != nil {
			return err
		}
	}
	return nil
}

func isS3NotFound(err error) bool {
	var noSuchKey *types.NoSuchKey
	if errors.As(err, &noSuchKey) {
		return true
	}
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		code := apiErr.ErrorCode()
		return code == "NoSuchKey" || code == "NotFound" || code == "404"
	}
	return false
}
