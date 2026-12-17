package minio

import (
	"context"
	"fmt"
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

func (s *UploadService) PresignedPut(ctx context.Context, objectKey string) (string, time.Time, error) {
	uploadURL, err := s.client.PresignedPutObject(ctx, s.bucketName, objectKey, s.ttl)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("generate presigned put url: %w", err)
	}

	return uploadURL.String(), time.Now().Add(s.ttl), nil
}
