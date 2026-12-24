package minio

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	miniolib "github.com/minio/minio-go/v7"
)

const (
	BucketVoices = "voices"

	defaultUploadTTL = 15 * time.Minute
)

type UploadService struct {
	client     *miniolib.Client
	bucketName string
	ttl        time.Duration
}

func NewUploadService(client *miniolib.Client, bucketName string) *UploadService {
	return &UploadService{
		client:     client,
		bucketName: bucketName,
		ttl:        defaultUploadTTL,
	}
}

func (s *UploadService) PresignedPut(
	ctx context.Context,
	objectKey, contentType string,
	sizeBytes int64,
) (string, time.Time, error) {
	signedHeaders := http.Header{}
	signedHeaders.Set("Content-Type", contentType)
	signedHeaders.Set("Content-Length", strconv.FormatInt(sizeBytes, 10))

	uploadURL, err := s.client.PresignHeader(
		ctx,
		http.MethodPut,
		s.bucketName,
		objectKey,
		s.ttl,
		nil,
		signedHeaders,
	)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("generate presigned put url: %w", err)
	}

	return uploadURL.String(), time.Now().Add(s.ttl), nil
}
