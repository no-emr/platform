package vault

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"hash/crc32"
	"strings"
	"sync"

	gcpkms "cloud.google.com/go/kms/apiv1"
	"cloud.google.com/go/kms/apiv1/kmspb"
	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	awskms "github.com/aws/aws-sdk-go-v2/service/kms"
	"google.golang.org/api/option"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

// KEK URI schemes of the key services
const (
	// SchemeAWSKMS: awskms://<key ARN or alias ARN>, e.g.
	// awskms://arn:aws:kms:eu-west-1:111122223333:key/1234abcd-...
	SchemeAWSKMS = "awskms://"
	// SchemeGCPKMS: gcpkms://projects/<p>/locations/<l>/keyRings/<r>/cryptoKeys/<k>
	SchemeGCPKMS = "gcpkms://"
)

// aadContextKey is the AWS KMS encryption context entry that carries the
// binding data (tenant, purpose, version); KMS refuses to decrypt without it
const aadContextKey = "noemr_aad"

// ---------------------------------------------------------------- router

// Router sends each KEK URI to the wrapper of its scheme, so tenants can
// move between the local key and a key service, and keys wrapped before a
// move still unwrap. Key service clients are made on first use.
type Router struct {
	local *LocalWrapper
	aws   lazyWrapper
	gcp   lazyWrapper
}

type lazyWrapper struct {
	once sync.Once
	make func() (KeyWrapper, error)
	w    KeyWrapper
	err  error
}

func (l *lazyWrapper) get() (KeyWrapper, error) {
	l.once.Do(func() { l.w, l.err = l.make() })
	return l.w, l.err
}

// RouterOptions configure the key services a Router can reach
type RouterOptions struct {
	// Local is the local KEK, when one is configured
	Local *LocalWrapper
	// AWSEndpoint overrides the AWS KMS endpoint (LocalStack in tests)
	AWSEndpoint string
	// GCPEndpoint overrides the Cloud KMS endpoint
	GCPEndpoint string
}

// NewRouter creates a router
func NewRouter(o RouterOptions) *Router {
	r := &Router{local: o.Local}
	r.aws.make = func() (KeyWrapper, error) { return NewAWSKMSWrapper(context.Background(), o.AWSEndpoint) }
	r.gcp.make = func() (KeyWrapper, error) { return NewGCPKMSWrapper(context.Background(), o.GCPEndpoint) }
	return r
}

func (r *Router) route(kekURI string) (KeyWrapper, error) {
	switch {
	case strings.HasPrefix(kekURI, SchemeLocal):
		if r.local == nil {
			return nil, fmt.Errorf("%w: %s needs VAULT_LOCAL_KEK", ErrKeyUnavailable, kekURI)
		}
		return r.local, nil
	case strings.HasPrefix(kekURI, SchemeAWSKMS):
		return r.aws.get()
	case strings.HasPrefix(kekURI, SchemeGCPKMS):
		return r.gcp.get()
	}
	return nil, fmt.Errorf("%w: unknown key URI scheme in %q (local://, awskms://, gcpkms://)", ErrKeyUnavailable, kekURI)
}

// Wrap seals key under the KEK kekURI names
func (r *Router) Wrap(ctx context.Context, kekURI string, key, aad []byte) ([]byte, error) {
	w, err := r.route(kekURI)
	if err != nil {
		return nil, err
	}
	return w.Wrap(ctx, kekURI, key, aad)
}

// Unwrap opens a key sealed under kekURI
func (r *Router) Unwrap(ctx context.Context, kekURI string, wrapped, aad []byte) ([]byte, error) {
	w, err := r.route(kekURI)
	if err != nil {
		return nil, err
	}
	return w.Unwrap(ctx, kekURI, wrapped, aad)
}

// Close releases the key service clients that were made
func (r *Router) Close() error {
	var errs []error
	for _, l := range []*lazyWrapper{&r.aws, &r.gcp} {
		if l.w != nil {
			errs = append(errs, l.w.Close())
		}
	}
	return errors.Join(errs...)
}

// ---------------------------------------------------------------- AWS KMS

// awsKMS is the part of the AWS KMS client the wrapper uses
type awsKMS interface {
	Encrypt(ctx context.Context, in *awskms.EncryptInput, opts ...func(*awskms.Options)) (*awskms.EncryptOutput, error)
	Decrypt(ctx context.Context, in *awskms.DecryptInput, opts ...func(*awskms.Options)) (*awskms.DecryptOutput, error)
}

// AWSKMSWrapper wraps tenant keys with an AWS KMS key. The binding data goes
// in the encryption context, which KMS logs in CloudTrail and requires again
// to decrypt. Credentials come from the AWS default chain (an ECS task
// role, an instance profile, environment); the region from the key ARN.
type AWSKMSWrapper struct {
	endpoint string
	mu       sync.Mutex
	clients  map[string]awsKMS // by region
	newFor   func(ctx context.Context, region string) (awsKMS, error)
}

// NewAWSKMSWrapper creates the wrapper; endpoint overrides the KMS endpoint (tests)
func NewAWSKMSWrapper(_ context.Context, endpoint string) (*AWSKMSWrapper, error) {
	w := &AWSKMSWrapper{endpoint: endpoint, clients: map[string]awsKMS{}}
	w.newFor = func(ctx context.Context, region string) (awsKMS, error) {
		cfg, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion(region))
		if err != nil {
			return nil, err
		}
		return awskms.NewFromConfig(cfg, func(o *awskms.Options) {
			if w.endpoint != "" {
				o.BaseEndpoint = aws.String(w.endpoint)
			}
		}), nil
	}
	return w, nil
}

// awsKeyID reads the key ARN and its region from an awskms:// URI
func awsKeyID(kekURI string) (keyID, region string, err error) {
	keyID = strings.TrimPrefix(kekURI, SchemeAWSKMS)
	parts := strings.Split(keyID, ":")
	if !strings.HasPrefix(kekURI, SchemeAWSKMS) || len(parts) < 6 || parts[0] != "arn" || parts[2] != "kms" || parts[3] == "" {
		return "", "", fmt.Errorf("%w: %q is not awskms://<key or alias ARN>", ErrKeyUnavailable, kekURI)
	}
	return keyID, parts[3], nil
}

func (w *AWSKMSWrapper) client(ctx context.Context, region string) (awsKMS, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if c := w.clients[region]; c != nil {
		return c, nil
	}
	c, err := w.newFor(ctx, region)
	if err != nil {
		return nil, fmt.Errorf("%w: AWS KMS client: %v", ErrKeyUnavailable, err)
	}
	w.clients[region] = c
	return c, nil
}

func encryptionContext(aad []byte) map[string]string {
	return map[string]string{aadContextKey: base64.StdEncoding.EncodeToString(aad)}
}

// Wrap encrypts key under the KMS key
func (w *AWSKMSWrapper) Wrap(ctx context.Context, kekURI string, key, aad []byte) ([]byte, error) {
	keyID, region, err := awsKeyID(kekURI)
	if err != nil {
		return nil, err
	}
	c, err := w.client(ctx, region)
	if err != nil {
		return nil, err
	}
	out, err := c.Encrypt(ctx, &awskms.EncryptInput{KeyId: aws.String(keyID), Plaintext: key, EncryptionContext: encryptionContext(aad)})
	if err != nil {
		return nil, fmt.Errorf("%w: AWS KMS encrypt: %v", ErrKeyUnavailable, err)
	}
	return out.CiphertextBlob, nil
}

// Unwrap decrypts a key wrapped by Wrap. The key ID is given, so a blob made
// under another key is refused rather than decrypted with it.
func (w *AWSKMSWrapper) Unwrap(ctx context.Context, kekURI string, wrapped, aad []byte) ([]byte, error) {
	keyID, region, err := awsKeyID(kekURI)
	if err != nil {
		return nil, err
	}
	c, err := w.client(ctx, region)
	if err != nil {
		return nil, err
	}
	out, err := c.Decrypt(ctx, &awskms.DecryptInput{KeyId: aws.String(keyID), CiphertextBlob: wrapped, EncryptionContext: encryptionContext(aad)})
	if err != nil {
		return nil, fmt.Errorf("%w: AWS KMS decrypt: %v", ErrKeyUnavailable, err)
	}
	return out.Plaintext, nil
}

// Close is a no-op
func (w *AWSKMSWrapper) Close() error { return nil }

// ---------------------------------------------------------------- Cloud KMS

// gcpKMS is the part of the Cloud KMS client the wrapper uses
type gcpKMS interface {
	Encrypt(ctx context.Context, req *kmspb.EncryptRequest) (*kmspb.EncryptResponse, error)
	Decrypt(ctx context.Context, req *kmspb.DecryptRequest) (*kmspb.DecryptResponse, error)
	Close() error
}

type gcpClient struct{ c *gcpkms.KeyManagementClient }

func (g gcpClient) Encrypt(ctx context.Context, req *kmspb.EncryptRequest) (*kmspb.EncryptResponse, error) {
	return g.c.Encrypt(ctx, req)
}
func (g gcpClient) Decrypt(ctx context.Context, req *kmspb.DecryptRequest) (*kmspb.DecryptResponse, error) {
	return g.c.Decrypt(ctx, req)
}
func (g gcpClient) Close() error { return g.c.Close() }

// GCPKMSWrapper wraps tenant keys with a Cloud KMS symmetric key. The
// binding data is the additional authenticated data. Both directions check
// CRC32C, as Google recommends. Credentials are Application Default
// Credentials (the Cloud Run service account, a VM's service account, or
// GOOGLE_APPLICATION_CREDENTIALS).
type GCPKMSWrapper struct {
	c gcpKMS
}

// NewGCPKMSWrapper creates the wrapper; endpoint overrides the Cloud KMS endpoint
func NewGCPKMSWrapper(ctx context.Context, endpoint string) (*GCPKMSWrapper, error) {
	var opts []option.ClientOption
	if endpoint != "" {
		opts = append(opts, option.WithEndpoint(endpoint))
	}
	c, err := gcpkms.NewKeyManagementClient(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("%w: Cloud KMS client: %v", ErrKeyUnavailable, err)
	}
	return &GCPKMSWrapper{c: gcpClient{c}}, nil
}

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

func crc(b []byte) *wrapperspb.Int64Value {
	return wrapperspb.Int64(int64(crc32.Checksum(b, castagnoli)))
}

func gcpKeyName(kekURI string) (string, error) {
	name := strings.TrimPrefix(kekURI, SchemeGCPKMS)
	parts := strings.Split(name, "/")
	if !strings.HasPrefix(kekURI, SchemeGCPKMS) || len(parts) != 8 || parts[0] != "projects" || parts[2] != "locations" ||
		parts[4] != "keyRings" || parts[6] != "cryptoKeys" {
		return "", fmt.Errorf("%w: %q is not gcpkms://projects/<p>/locations/<l>/keyRings/<r>/cryptoKeys/<k>", ErrKeyUnavailable, kekURI)
	}
	return name, nil
}

// Wrap encrypts key under the Cloud KMS key (its primary version)
func (w *GCPKMSWrapper) Wrap(ctx context.Context, kekURI string, key, aad []byte) ([]byte, error) {
	name, err := gcpKeyName(kekURI)
	if err != nil {
		return nil, err
	}
	out, err := w.c.Encrypt(ctx, &kmspb.EncryptRequest{Name: name, Plaintext: key, AdditionalAuthenticatedData: aad,
		PlaintextCrc32C: crc(key), AdditionalAuthenticatedDataCrc32C: crc(aad)})
	if err != nil {
		return nil, fmt.Errorf("%w: Cloud KMS encrypt: %v", ErrKeyUnavailable, err)
	}
	if !out.VerifiedPlaintextCrc32C || !out.VerifiedAdditionalAuthenticatedDataCrc32C ||
		out.CiphertextCrc32C == nil || out.CiphertextCrc32C.Value != crc(out.Ciphertext).Value {
		return nil, fmt.Errorf("%w: Cloud KMS encrypt: integrity check failed", ErrKeyUnavailable)
	}
	return out.Ciphertext, nil
}

// Unwrap decrypts a key wrapped by Wrap
func (w *GCPKMSWrapper) Unwrap(ctx context.Context, kekURI string, wrapped, aad []byte) ([]byte, error) {
	name, err := gcpKeyName(kekURI)
	if err != nil {
		return nil, err
	}
	out, err := w.c.Decrypt(ctx, &kmspb.DecryptRequest{Name: name, Ciphertext: wrapped, AdditionalAuthenticatedData: aad,
		CiphertextCrc32C: crc(wrapped), AdditionalAuthenticatedDataCrc32C: crc(aad)})
	if err != nil {
		return nil, fmt.Errorf("%w: Cloud KMS decrypt: %v", ErrKeyUnavailable, err)
	}
	if out.PlaintextCrc32C == nil || out.PlaintextCrc32C.Value != crc(out.Plaintext).Value {
		return nil, fmt.Errorf("%w: Cloud KMS decrypt: integrity check failed", ErrKeyUnavailable)
	}
	return out.Plaintext, nil
}

// Close releases the client
func (w *GCPKMSWrapper) Close() error { return w.c.Close() }
