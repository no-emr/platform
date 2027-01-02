package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
)

// S3Options configure an S3Store
type S3Options struct {
	Bucket string
	// Prefix is prepended to every key ("noemr" stores source/1 as noemr/source/1)
	Prefix string
	Region string
	// Endpoint is set for S3-compatible stores (MinIO, Cloudflare R2, Ceph,
	// GCS interoperability); empty uses AWS
	Endpoint string
	// PathStyle addresses buckets as endpoint/bucket, which most
	// S3-compatible stores need
	PathStyle bool
	// SSE asks the store to encrypt at rest as well: "AES256" or "aws:kms"
	// (with SSEKMSKeyID). Objects are already sealed by the vault.
	SSE         string
	SSEKMSKeyID string
}

// S3Store stores objects in an S3 or S3-compatible bucket. Credentials come
// from the AWS default chain: environment, shared config, or the role of the
// pod or instance (IRSA, EKS Pod Identity, an instance profile).
type S3Store struct {
	client *s3.Client
	o      S3Options
}

// NewS3Store creates an S3Store
func NewS3Store(ctx context.Context, o S3Options) (*S3Store, error) {
	if o.Bucket == "" {
		return nil, errors.New("storage: STORAGE_BUCKET is required for the s3 backend")
	}
	var loadOpts []func(*awsconfig.LoadOptions) error
	if o.Region != "" {
		loadOpts = append(loadOpts, awsconfig.WithRegion(o.Region))
	}
	cfg, err := awsconfig.LoadDefaultConfig(ctx, loadOpts...)
	if err != nil {
		return nil, fmt.Errorf("storage: load AWS config: %w", err)
	}
	client := s3.NewFromConfig(cfg, func(so *s3.Options) {
		if o.Endpoint != "" {
			so.BaseEndpoint = aws.String(o.Endpoint)
		}
		so.UsePathStyle = o.PathStyle
	})
	return &S3Store{client: client, o: o}, nil
}

func (s *S3Store) key(key string) string {
	if s.o.Prefix == "" {
		return key
	}
	return strings.TrimSuffix(s.o.Prefix, "/") + "/" + key
}

// Put writes data under key
func (s *S3Store) Put(ctx context.Context, key string, data []byte, contentType string) (string, error) {
	if err := ValidateKey(key); err != nil {
		return "", err
	}
	in := &s3.PutObjectInput{Bucket: aws.String(s.o.Bucket), Key: aws.String(s.key(key)), Body: bytes.NewReader(data),
		ContentLength: aws.Int64(int64(len(data)))}
	if contentType != "" {
		in.ContentType = aws.String(contentType)
	}
	switch s.o.SSE {
	case "":
	case string(types.ServerSideEncryptionAwsKms):
		in.ServerSideEncryption = types.ServerSideEncryptionAwsKms
		if s.o.SSEKMSKeyID != "" {
			in.SSEKMSKeyId = aws.String(s.o.SSEKMSKeyID)
		}
	default:
		in.ServerSideEncryption = types.ServerSideEncryption(s.o.SSE)
	}
	if _, err := s.client.PutObject(ctx, in); err != nil {
		return "", fmt.Errorf("storage: put %s: %w", key, err)
	}
	return "s3://" + s.o.Bucket + "/" + s.key(key), nil
}

// Get reads the object under key
func (s *S3Store) Get(ctx context.Context, key string) ([]byte, error) {
	if err := ValidateKey(key); err != nil {
		return nil, err
	}
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.o.Bucket), Key: aws.String(s.key(key))})
	if notFound(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("storage: get %s: %w", key, err)
	}
	defer out.Body.Close()
	data, err := io.ReadAll(out.Body)
	if err != nil {
		return nil, fmt.Errorf("storage: read %s: %w", key, err)
	}
	return data, nil
}

func notFound(err error) bool {
	if err == nil {
		return false
	}
	var nsk *types.NoSuchKey
	var nf *types.NotFound
	if errors.As(err, &nsk) || errors.As(err, &nf) {
		return true
	}
	var api smithy.APIError
	return errors.As(err, &api) && (api.ErrorCode() == "NoSuchKey" || api.ErrorCode() == "NotFound")
}

// Delete removes the object under key
func (s *S3Store) Delete(ctx context.Context, key string) error {
	if err := ValidateKey(key); err != nil {
		return err
	}
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(s.o.Bucket), Key: aws.String(s.key(key))})
	if err != nil && !notFound(err) {
		return fmt.Errorf("storage: delete %s: %w", key, err)
	}
	return nil
}

// DeleteAll removes every object under prefix + "/", a thousand at a time
func (s *S3Store) DeleteAll(ctx context.Context, prefix string) error {
	if err := ValidateKey(prefix); err != nil {
		return err
	}
	pages := s3.NewListObjectsV2Paginator(s.client, &s3.ListObjectsV2Input{Bucket: aws.String(s.o.Bucket), Prefix: aws.String(s.key(prefix) + "/")})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return fmt.Errorf("storage: list %s: %w", prefix, err)
		}
		if len(page.Contents) == 0 {
			continue
		}
		ids := make([]types.ObjectIdentifier, 0, len(page.Contents))
		for _, o := range page.Contents {
			ids = append(ids, types.ObjectIdentifier{Key: o.Key})
		}
		out, err := s.client.DeleteObjects(ctx, &s3.DeleteObjectsInput{Bucket: aws.String(s.o.Bucket),
			Delete: &types.Delete{Objects: ids, Quiet: aws.Bool(true)}})
		if err != nil {
			return fmt.Errorf("storage: delete all under %s: %w", prefix, err)
		}
		if len(out.Errors) > 0 {
			return fmt.Errorf("storage: delete all under %s: %d objects not deleted (%s)", prefix, len(out.Errors), aws.ToString(out.Errors[0].Code))
		}
	}
	return nil
}

// Close is a no-op
func (s *S3Store) Close() error { return nil }
