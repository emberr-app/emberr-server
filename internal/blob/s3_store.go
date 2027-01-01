package blob

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials/ec2rolecreds"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

const roleCredentialsTimeout = 10 * time.Second

// S3Settings says how to reach the bucket; with both keys empty the EC2 machine's IAM role is used.
type S3Settings struct {
	Endpoint       string
	PublicEndpoint string
	Region         string
	Bucket         string
	AccessKey      string
	SecretKey      string
	UsePathStyle   bool
}

type S3Store struct {
	client    *s3.Client
	presigner *s3.PresignClient
	bucket    string
}

// NewS3Store returns a store for the bucket, or an error when no keys are set and the machine has no usable IAM role.
func NewS3Store(ctx context.Context, settings S3Settings) (*S3Store, error) {
	credentialsProvider, err := newCredentialsProvider(ctx, settings)
	if err != nil {
		return nil, err
	}

	publicEndpoint := settings.PublicEndpoint
	if publicEndpoint == "" {
		publicEndpoint = settings.Endpoint
	}
	return &S3Store{
		client:    newS3Client(settings, settings.Endpoint, credentialsProvider),
		presigner: s3.NewPresignClient(newS3Client(settings, publicEndpoint, credentialsProvider)),
		bucket:    settings.Bucket,
	}, nil
}

func newS3Client(settings S3Settings, endpoint string, credentialsProvider aws.CredentialsProvider) *s3.Client {
	return s3.New(s3.Options{
		Region:       settings.Region,
		BaseEndpoint: aws.String(endpoint),
		UsePathStyle: settings.UsePathStyle,
		Credentials:  credentialsProvider,
	})
}

func newCredentialsProvider(ctx context.Context, settings S3Settings) (aws.CredentialsProvider, error) {
	if settings.AccessKey != "" {
		return aws.CredentialsProviderFunc(func(ctx context.Context) (aws.Credentials, error) {
			return aws.Credentials{AccessKeyID: settings.AccessKey, SecretAccessKey: settings.SecretKey}, nil
		}), nil
	}

	roleCredentials := aws.NewCredentialsCache(ec2rolecreds.New())
	fetchContext, cancelFetch := context.WithTimeout(ctx, roleCredentialsTimeout)
	defer cancelFetch()
	if _, err := roleCredentials.Retrieve(fetchContext); err != nil {
		return nil, fmt.Errorf("EMBERR_S3_ACCESS_KEY and EMBERR_S3_SECRET_KEY are empty, and this machine gave no IAM role credentials: %w", err)
	}
	return roleCredentials, nil
}

func (store *S3Store) SignedUploadURL(ctx context.Context, objectKey string, sizeBytes int64) (string, error) {
	request, err := store.presigner.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(store.bucket),
		Key:           aws.String(objectKey),
		ContentLength: aws.Int64(sizeBytes),
	}, s3.WithPresignExpires(SignedURLLifetime))
	if err != nil {
		return "", fmt.Errorf("sign upload url: %w", err)
	}
	return request.URL, nil
}

func (store *S3Store) SignedDownloadURL(ctx context.Context, objectKey string) (string, error) {
	request, err := store.presigner.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(store.bucket),
		Key:    aws.String(objectKey),
	}, s3.WithPresignExpires(SignedURLLifetime))
	if err != nil {
		return "", fmt.Errorf("sign download url: %w", err)
	}
	return request.URL, nil
}

func (store *S3Store) ObjectSize(ctx context.Context, objectKey string) (int64, error) {
	head, err := store.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(store.bucket),
		Key:    aws.String(objectKey),
	})
	var notFound *types.NotFound
	if errors.As(err, &notFound) {
		return 0, ErrObjectNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("read object size: %w", err)
	}
	return aws.ToInt64(head.ContentLength), nil
}

func (store *S3Store) ObjectSizesUnder(ctx context.Context, prefix string) (map[string]int64, error) {
	objectSizes := make(map[string]int64)
	pages := s3.NewListObjectsV2Paginator(store.client, &s3.ListObjectsV2Input{
		Bucket: aws.String(store.bucket),
		Prefix: aws.String(prefix),
	}, func(options *s3.ListObjectsV2PaginatorOptions) {
		options.StopOnDuplicateToken = true
	})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("list objects: %w", err)
		}
		for _, object := range page.Contents {
			objectSizes[aws.ToString(object.Key)] = aws.ToInt64(object.Size)
		}
	}
	return objectSizes, nil
}

func (store *S3Store) DeleteObject(ctx context.Context, objectKey string) error {
	_, err := store.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(store.bucket),
		Key:    aws.String(objectKey),
	})
	if err != nil {
		return fmt.Errorf("delete object: %w", err)
	}
	return nil
}
