package minio_test

import (
	"net/url"
	"testing"

	cfg "github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/minio"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/minio"
)

func TestUploadServicePresignedPutUsesPublicEndpointOffline(t *testing.T) {
	t.Parallel()

	signer, err := minio.NewSigner(cfg.Config{
		Endpoint:       "minio:9000",
		PublicEndpoint: "worker.example.invalid:8443",
		AccessKey:      "test-access-key",
		SecretKey:      "test-secret-key",
		UseSSL:         false,
		PublicUseSSL:   true,
	})
	if err != nil {
		t.Fatalf("NewSigner() error = %v", err)
	}

	svc := minio.NewUploadService(signer, minio.BucketVoices)

	rawURL, expiresAt, err := svc.PresignedPut(t.Context(), "chat-1/voice-1", "audio/webm", 2048)
	if err != nil {
		t.Fatalf("PresignedPut() error = %v", err)
	}

	if expiresAt.IsZero() {
		t.Fatal("expiresAt is zero")
	}

	parsed, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("url.Parse(%q) error = %v", rawURL, err)
	}

	if parsed.Scheme != "https" {
		t.Errorf("scheme = %q, want https", parsed.Scheme)
	}

	if parsed.Host != "worker.example.invalid:8443" {
		t.Errorf("host = %q, want worker.example.invalid:8443", parsed.Host)
	}

	if parsed.Path != "/voices/chat-1/voice-1" {
		t.Errorf("path = %q, want /voices/chat-1/voice-1", parsed.Path)
	}

	query := parsed.Query()
	if query.Get("X-Amz-SignedHeaders") != "content-length;content-type;host" {
		t.Errorf("X-Amz-SignedHeaders = %q, want content-length;content-type;host", query.Get("X-Amz-SignedHeaders"))
	}

	if query.Get("X-Amz-Signature") == "" {
		t.Error("X-Amz-Signature is empty")
	}
}

func TestNewSignerFallsBackToInternalEndpoint(t *testing.T) {
	t.Parallel()

	signer, err := minio.NewSigner(cfg.Config{
		Endpoint:     "minio:9000",
		AccessKey:    "test-access-key",
		SecretKey:    "test-secret-key",
		UseSSL:       false,
		PublicUseSSL: false,
	})
	if err != nil {
		t.Fatalf("NewSigner() error = %v", err)
	}

	svc := minio.NewUploadService(signer, minio.BucketVoices)

	rawURL, _, err := svc.PresignedPut(t.Context(), "chat-1/voice-2", "audio/webm", 2048)
	if err != nil {
		t.Fatalf("PresignedPut() error = %v", err)
	}

	parsed, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("url.Parse(%q) error = %v", rawURL, err)
	}

	if parsed.Scheme != "http" {
		t.Errorf("scheme = %q, want http", parsed.Scheme)
	}

	if parsed.Host != "minio:9000" {
		t.Errorf("host = %q, want minio:9000", parsed.Host)
	}
}
