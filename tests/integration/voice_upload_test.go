//go:build integration

package integration_test

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/google/uuid"
	miniolib "github.com/minio/minio-go/v7"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	domainMessage "github.com/D1sordxr/arcane-chat-backend/internal/domain/message"
	minioCfg "github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/minio"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/minio"
)

const (
	minioImage = "bitnamilegacy/minio@sha256:953d489a81cc4de7975f90e07202189c4325da39b0b92470b6a13c7ea99e36cd"
	minioPort  = "9000/tcp"

	minioAccessKey = "integration-access-key"
	minioSecretKey = "integration-secret-key"
)

func startMinIO(t *testing.T) (*minio.Connection, *minio.UploadService) {
	t.Helper()

	ctx := t.Context()

	ctr, err := testcontainers.Run(
		ctx,
		minioImage,
		testcontainers.WithEnv(map[string]string{
			"MINIO_ROOT_USER":     minioAccessKey,
			"MINIO_ROOT_PASSWORD": minioSecretKey,
		}),
		testcontainers.WithCmd("minio", "server", "/bitnami/minio/data"),
		testcontainers.WithExposedPorts(minioPort),
		testcontainers.WithWaitStrategy(wait.ForHTTP("/minio/health/ready").WithPort(minioPort)),
	)
	testcontainers.CleanupContainer(t, ctr)
	if err != nil {
		t.Fatalf("start minio container: %v", err)
	}

	endpoint, err := ctr.PortEndpoint(ctx, minioPort, "")
	if err != nil {
		t.Fatalf("minio endpoint: %v", err)
	}

	config := minioCfg.Config{
		Endpoint:  endpoint,
		AccessKey: minioAccessKey,
		SecretKey: minioSecretKey,
	}

	conn, err := minio.NewConnection(config, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("NewConnection() err = %v", err)
	}

	if err = conn.MakeBucket(ctx, minio.BucketVoices, miniolib.MakeBucketOptions{}); err != nil {
		t.Fatalf("make bucket: %v", err)
	}

	signer, err := minio.NewSigner(config)
	if err != nil {
		t.Fatalf("NewSigner() err = %v", err)
	}

	return conn, minio.NewUploadService(signer, minio.BucketVoices)
}

func putObject(t *testing.T, uploadURL, contentType string, body io.Reader) (int, string) {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, uploadURL, body)
	if err != nil {
		t.Fatalf("build put: %v", err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("put object: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read put response: %v", err)
	}

	return resp.StatusCode, string(raw)
}

func TestVoiceUploadEnforcesDeclaredTypeAndSize(t *testing.T) {
	const (
		declaredType = "audio/webm"
		declaredSize = 2048
	)

	conn, uploads := startMinIO(t)

	cases := map[string]struct {
		contentType string
		body        io.Reader
		wantStatus  int
	}{
		"matching": {
			contentType: declaredType,
			body:        bytes.NewReader(make([]byte, declaredSize)),
			wantStatus:  http.StatusOK,
		},
		"another_type": {
			contentType: "text/html",
			body:        bytes.NewReader(make([]byte, declaredSize)),
			wantStatus:  http.StatusForbidden,
		},
		"codecs_suffix": {
			contentType: declaredType + ";codecs=opus",
			body:        bytes.NewReader(make([]byte, declaredSize)),
			wantStatus:  http.StatusForbidden,
		},
		"missing_type": {
			body:       bytes.NewReader(make([]byte, declaredSize)),
			wantStatus: http.StatusBadRequest,
		},
		"larger_body": {
			contentType: declaredType,
			body:        bytes.NewReader(make([]byte, declaredSize+1)),
			wantStatus:  http.StatusForbidden,
		},
		"smaller_body": {
			contentType: declaredType,
			body:        bytes.NewReader(make([]byte, declaredSize-1)),
			wantStatus:  http.StatusForbidden,
		},
		"unknown_length": {
			contentType: declaredType,
			body:        io.MultiReader(bytes.NewReader(make([]byte, declaredSize))),
			wantStatus:  http.StatusLengthRequired,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			objectKey := domainMessage.NewVoiceObjectKey(uuid.New())

			uploadURL, _, err := uploads.PresignedPut(t.Context(), objectKey, declaredType, declaredSize)
			if err != nil {
				t.Fatalf("PresignedPut() err = %v", err)
			}

			status, body := putObject(t, uploadURL, tc.contentType, tc.body)
			if status != tc.wantStatus {
				t.Fatalf("put status = %d, want %d, body = %s", status, tc.wantStatus, body)
			}

			info, err := conn.StatObject(t.Context(), minio.BucketVoices, objectKey, miniolib.StatObjectOptions{})

			if tc.wantStatus != http.StatusOK {
				if code := miniolib.ToErrorResponse(err).Code; code != miniolib.NoSuchKey {
					t.Fatalf("stat rejected object: err = %v, want %s", err, miniolib.NoSuchKey)
				}

				return
			}

			if err != nil {
				t.Fatalf("stat uploaded object: %v", err)
			}
			if info.ContentType != declaredType {
				t.Errorf("stored content type = %q, want %q", info.ContentType, declaredType)
			}
			if info.Size != declaredSize {
				t.Errorf("stored size = %d, want %d", info.Size, declaredSize)
			}
		})
	}
}
