package blob

import (
	"context"
	"fmt"
	"io"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// S3BackupStore adds files to the backup bucket and can't list, read or delete them.
type S3BackupStore struct {
	client *s3.Client
	bucket string
}

// NewS3BackupStore returns a store for the bucket in settings, with the same credentials rules as NewS3Store.
func NewS3BackupStore(ctx context.Context, settings S3Settings) (*S3BackupStore, error) {
	credentialsProvider, err := newCredentialsProvider(ctx, settings)
	if err != nil {
		return nil, err
	}
	return &S3BackupStore{
		client: newS3Client(settings, settings.Endpoint, credentialsProvider),
		bucket: settings.Bucket,
	}, nil
}

// AddBackup uploads the file in one request, so the bucket gets all of it or nothing.
func (store *S3BackupStore) AddBackup(ctx context.Context, name string, file io.ReadSeeker, sizeBytes int64) error {
	_, err := store.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:            aws.String(store.bucket),
		Key:               aws.String(name),
		Body:              file,
		ContentLength:     aws.Int64(sizeBytes),
		ChecksumAlgorithm: types.ChecksumAlgorithmCrc32,
	})
	if err != nil {
		return fmt.Errorf("upload backup: %w", err)
	}
	return nil
}
