package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
)

// S3Config describes an S3-compatible service.
type S3Config struct {
	// Endpoint is where the backend reaches the service (http://minio:9000).
	Endpoint string
	// PublicEndpoint is the address in presigned URLs, as the browser sees
	// it. Empty = Endpoint.
	PublicEndpoint string
	Region         string
	Bucket         string
	AccessKey      string
	SecretKey      string
	// PathStyle: bucket in the path, not the host (MinIO, SeaweedFS).
	PathStyle bool
}

// S3 is FileStorage on the standard S3 API. Nothing here is specific to one
// vendor, so replacing the service is a change of S3Config.
type S3 struct {
	bucket  string
	api     *s3.Client
	presign *s3.PresignClient
}

const s3HTTPTimeout = 30 * time.Second

// NewS3 builds the client. It makes no network call.
func NewS3(c S3Config) *S3 {
	creds := credentials.NewStaticCredentialsProvider(c.AccessKey, c.SecretKey, "")
	httpClient := &http.Client{Timeout: s3HTTPTimeout}
	if dt, ok := http.DefaultTransport.(*http.Transport); ok {
		httpClient.Transport = dt.Clone()
	}
	client := func(endpoint string) *s3.Client {
		return s3.New(s3.Options{
			Region:       c.Region,
			BaseEndpoint: aws.String(endpoint),
			UsePathStyle: c.PathStyle,
			Credentials:  creds,
			HTTPClient:   httpClient,
			// Only compute checksums when an operation requires one, so a
			// presigned PUT needs no extra headers from the client.
			RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
			ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
		})
	}
	public := c.PublicEndpoint
	if public == "" {
		public = c.Endpoint
	}
	return &S3{bucket: c.Bucket, api: client(c.Endpoint), presign: s3.NewPresignClient(client(public))}
}

// EnsureBucket creates the bucket if it is missing. Development and tests
// only; production buckets are created by whoever provisions the service.
func (s *S3) EnsureBucket(ctx context.Context) error {
	if _, err := s.api.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: &s.bucket}); err == nil {
		return nil
	}
	_, err := s.api.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: &s.bucket})
	var owned *types.BucketAlreadyOwnedByYou
	if err != nil && !errors.As(err, &owned) {
		return fmt.Errorf("storage: create bucket: %w", err)
	}
	return nil
}

func (s *S3) PresignUpload(ctx context.Context, key string, o UploadOptions) (Presigned, error) {
	out, err := s.presign.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:        &s.bucket,
		Key:           &key,
		ContentType:   &o.ContentType,
		ContentLength: aws.Int64(o.Size),
	}, s3.WithPresignExpires(UploadTTL))
	if err != nil {
		return Presigned{}, fmt.Errorf("storage: presign upload: %w", err)
	}
	headers := map[string]string{}
	for k, v := range out.SignedHeader {
		if len(v) > 0 && k != "Host" {
			headers[k] = v[0]
		}
	}
	return Presigned{URL: out.URL, Method: out.Method, Headers: headers, ExpiresAt: time.Now().Add(UploadTTL)}, nil
}

func (s *S3) PresignDownload(ctx context.Context, key string, o DownloadOptions) (Presigned, error) {
	disp := mime.FormatMediaType(o.Disposition, map[string]string{"filename": o.FileName})
	if disp == "" {
		disp = o.Disposition
	}
	out, err := s.presign.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket:                     &s.bucket,
		Key:                        &key,
		ResponseContentType:        &o.ContentType,
		ResponseContentDisposition: &disp,
	}, s3.WithPresignExpires(DownloadTTL))
	if err != nil {
		return Presigned{}, fmt.Errorf("storage: presign download: %w", err)
	}
	return Presigned{URL: out.URL, Method: out.Method, ExpiresAt: time.Now().Add(DownloadTTL)}, nil
}

func (s *S3) Stat(ctx context.Context, key string) (ObjectInfo, error) {
	out, err := s.api.HeadObject(ctx, &s3.HeadObjectInput{Bucket: &s.bucket, Key: &key})
	if err != nil {
		return ObjectInfo{}, mapErr(err, "stat")
	}
	return ObjectInfo{
		Size:        aws.ToInt64(out.ContentLength),
		ContentType: aws.ToString(out.ContentType),
		ETag:        aws.ToString(out.ETag),
	}, nil
}

func (s *S3) Head(ctx context.Context, key string, n int, ifMatchETag string) ([]byte, error) {
	in := &s3.GetObjectInput{
		Bucket: &s.bucket,
		Key:    &key,
		Range:  aws.String(fmt.Sprintf("bytes=0-%d", n-1)),
	}
	if ifMatchETag != "" {
		in.IfMatch = aws.String(ifMatchETag)
	}
	out, err := s.api.GetObject(ctx, in)
	if err != nil {
		return nil, mapErr(err, "read")
	}
	defer func() { _ = out.Body.Close() }()
	return io.ReadAll(io.LimitReader(out.Body, int64(n)))
}

func (s *S3) Copy(ctx context.Context, srcKey, dstKey, ifMatchETag string) error {
	src := (&url.URL{Path: s.bucket + "/" + srcKey}).EscapedPath()
	in := &s3.CopyObjectInput{
		Bucket:     &s.bucket,
		Key:        &dstKey,
		CopySource: aws.String(src),
	}
	if ifMatchETag != "" {
		in.CopySourceIfMatch = aws.String(ifMatchETag)
	}
	if _, err := s.api.CopyObject(ctx, in); err != nil {
		return mapErr(err, "copy")
	}
	return nil
}

func (s *S3) Delete(ctx context.Context, key string) error {
	if _, err := s.api.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &s.bucket, Key: &key}); err != nil {
		return fmt.Errorf("storage: delete: %w", err)
	}
	return nil
}

func mapErr(err error, op string) error {
	var nf *types.NotFound
	var nk *types.NoSuchKey
	var api smithy.APIError
	switch {
	case errors.As(err, &nf), errors.As(err, &nk):
		return ErrNotFound
	case errors.As(err, &api) && (api.ErrorCode() == "NotFound" || api.ErrorCode() == "NoSuchKey"):
		return ErrNotFound
	case errors.As(err, &api) && api.ErrorCode() == "PreconditionFailed":
		return ErrPreconditionFailed
	}
	var he interface{ HTTPStatusCode() int }
	if errors.As(err, &he) {
		switch he.HTTPStatusCode() {
		case http.StatusNotFound:
			return ErrNotFound
		case http.StatusPreconditionFailed:
			return ErrPreconditionFailed
		}
	}
	return fmt.Errorf("storage: %s: %w", op, err)
}

// Read returns the whole object, refusing one larger than max bytes before
// it reads them. For files the server itself processes (imports).
func (s *S3) Read(ctx context.Context, key string, max int64) ([]byte, error) {
	out, err := s.api.GetObject(ctx, &s3.GetObjectInput{Bucket: &s.bucket, Key: &key})
	if err != nil {
		return nil, mapErr(err, "read")
	}
	defer func() { _ = out.Body.Close() }()
	if aws.ToInt64(out.ContentLength) > max {
		return nil, ErrTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(out.Body, max+1))
	if err != nil {
		return nil, fmt.Errorf("storage: read: %w", err)
	}
	if int64(len(data)) > max {
		return nil, ErrTooLarge
	}
	return data, nil
}
