package vault

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"os"
	"strings"
	"testing"

	"cloud.google.com/go/kms/apiv1/kmspb"
	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	awskms "github.com/aws/aws-sdk-go-v2/service/kms"
)

// fakeKMS seals with AES-GCM and checks what the real services check: the
// key named, and the binding data
type fakeKMS struct {
	aead cipher.AEAD
	// gcp: corrupt the checksum in responses
	badCRC bool
}

func newFakeKMS(t *testing.T) *fakeKMS {
	k := make([]byte, 32)
	_, _ = rand.Read(k)
	b, _ := aes.NewCipher(k)
	a, _ := cipher.NewGCM(b)
	return &fakeKMS{aead: a}
}

func (f *fakeKMS) seal(keyID string, plain, aad []byte) []byte {
	nonce := make([]byte, 12)
	_, _ = rand.Read(nonce)
	return f.aead.Seal(nonce, nonce, plain, append([]byte(keyID+"|"), aad...))
}

func (f *fakeKMS) open(keyID string, blob, aad []byte) ([]byte, error) {
	if len(blob) < 12 {
		return nil, errors.New("short")
	}
	return f.aead.Open(nil, blob[:12], blob[12:], append([]byte(keyID+"|"), aad...))
}

func (f *fakeKMS) Encrypt(_ context.Context, in *awskms.EncryptInput, _ ...func(*awskms.Options)) (*awskms.EncryptOutput, error) {
	return &awskms.EncryptOutput{CiphertextBlob: f.seal(*in.KeyId, in.Plaintext, []byte(in.EncryptionContext[aadContextKey]))}, nil
}

func (f *fakeKMS) Decrypt(_ context.Context, in *awskms.DecryptInput, _ ...func(*awskms.Options)) (*awskms.DecryptOutput, error) {
	p, err := f.open(*in.KeyId, in.CiphertextBlob, []byte(in.EncryptionContext[aadContextKey]))
	if err != nil {
		return nil, errors.New("InvalidCiphertextException")
	}
	return &awskms.DecryptOutput{Plaintext: p}, nil
}

type fakeGCP struct{ *fakeKMS }

func (f fakeGCP) Encrypt(_ context.Context, r *kmspb.EncryptRequest) (*kmspb.EncryptResponse, error) {
	ct := f.seal(r.Name, r.Plaintext, r.AdditionalAuthenticatedData)
	sum := crc(ct)
	if f.badCRC {
		sum.Value++
	}
	return &kmspb.EncryptResponse{Ciphertext: ct, CiphertextCrc32C: sum,
		VerifiedPlaintextCrc32C:                   r.PlaintextCrc32C.Value == crc(r.Plaintext).Value,
		VerifiedAdditionalAuthenticatedDataCrc32C: r.AdditionalAuthenticatedDataCrc32C.Value == crc(r.AdditionalAuthenticatedData).Value}, nil
}

func (f fakeGCP) Decrypt(_ context.Context, r *kmspb.DecryptRequest) (*kmspb.DecryptResponse, error) {
	p, err := f.open(r.Name, r.Ciphertext, r.AdditionalAuthenticatedData)
	if err != nil {
		return nil, errors.New("FAILED_PRECONDITION: decryption failed")
	}
	return &kmspb.DecryptResponse{Plaintext: p, PlaintextCrc32C: crc(p)}, nil
}

func (f fakeGCP) Close() error { return nil }

// wrapperContract is what every KeyWrapper must do for the vault
func wrapperContract(t *testing.T, w KeyWrapper, kek, otherKEK string) {
	t.Helper()
	ctx := context.Background()
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	aad := []byte("tenant-a|patient_fact|3")
	wrapped, err := w.Wrap(ctx, kek, key, aad)
	if err != nil {
		t.Fatalf("Wrap: %v", err)
	}
	if bytes.Contains(wrapped, key) {
		t.Fatal("the wrapped key contains the key")
	}
	if got, err := w.Unwrap(ctx, kek, wrapped, aad); err != nil || !bytes.Equal(got, key) {
		t.Fatalf("Unwrap = %x, %v", got, err)
	}
	// Bound to its tenant, purpose and version
	if _, err := w.Unwrap(ctx, kek, wrapped, []byte("tenant-b|patient_fact|3")); !errors.Is(err, ErrKeyUnavailable) {
		t.Errorf("another tenant's binding = %v", err)
	}
	if otherKEK != "" {
		if _, err := w.Unwrap(ctx, otherKEK, wrapped, aad); !errors.Is(err, ErrKeyUnavailable) {
			t.Errorf("another key = %v", err)
		}
	}
	tampered := append([]byte{}, wrapped...)
	tampered[len(tampered)-1] ^= 1
	if _, err := w.Unwrap(ctx, kek, tampered, aad); !errors.Is(err, ErrKeyUnavailable) {
		t.Errorf("tampered = %v", err)
	}
}

const (
	awsKey      = "awskms://arn:aws:kms:eu-west-1:111122223333:key/11111111-2222-3333-4444-555555555555"
	awsOtherKey = "awskms://arn:aws:kms:eu-west-1:111122223333:key/99999999-2222-3333-4444-555555555555"
	gcpKey      = "gcpkms://projects/p/locations/europe-west1/keyRings/noemr/cryptoKeys/platform"
	gcpOtherKey = "gcpkms://projects/p/locations/europe-west1/keyRings/noemr/cryptoKeys/other"
)

func fakeAWSWrapper(t *testing.T) *AWSKMSWrapper {
	w, _ := NewAWSKMSWrapper(context.Background(), "")
	fake := newFakeKMS(t)
	var regions []string
	w.newFor = func(_ context.Context, region string) (awsKMS, error) {
		regions = append(regions, region)
		return fake, nil
	}
	t.Cleanup(func() {
		if len(regions) != 1 || regions[0] != "eu-west-1" {
			t.Errorf("clients made for regions %v, want one for eu-west-1", regions)
		}
	})
	return w
}

func TestAWSKMSWrapper(t *testing.T) {
	wrapperContract(t, fakeAWSWrapper(t), awsKey, awsOtherKey)
	w := fakeAWSWrapper(t)
	wrapperContract(t, w, awsKey, "")
	for _, bad := range []string{"awskms://", "awskms://alias/noemr", "awskms://arn:aws:s3:::bucket", "local://x"} {
		if _, err := w.Wrap(context.Background(), bad, []byte("k"), nil); !errors.Is(err, ErrKeyUnavailable) {
			t.Errorf("%s accepted: %v", bad, err)
		}
	}
}

func TestGCPKMSWrapper(t *testing.T) {
	fake := newFakeKMS(t)
	w := &GCPKMSWrapper{c: fakeGCP{fake}}
	wrapperContract(t, w, gcpKey, gcpOtherKey)
	for _, bad := range []string{"gcpkms://", "gcpkms://projects/p/keyRings/r", "awskms://arn:aws:kms:x:1:key/k"} {
		if _, err := w.Wrap(context.Background(), bad, []byte("k"), nil); !errors.Is(err, ErrKeyUnavailable) {
			t.Errorf("%s accepted: %v", bad, err)
		}
	}
	fake.badCRC = true
	if _, err := w.Wrap(context.Background(), gcpKey, []byte("k"), []byte("a")); err == nil || !strings.Contains(err.Error(), "integrity") {
		t.Errorf("a corrupted response was accepted: %v", err)
	}
}

func TestRouter(t *testing.T) {
	kek := make([]byte, 32)
	_, _ = rand.Read(kek)
	local, _ := NewLocalWrapper(kek)
	aws := fakeAWSWrapper(t)
	gcp := &GCPKMSWrapper{c: fakeGCP{newFakeKMS(t)}}
	r := NewRouter(RouterOptions{Local: local})
	r.aws.make = func() (KeyWrapper, error) { return aws, nil }
	r.gcp.make = func() (KeyWrapper, error) { return gcp, nil }
	wrapperContract(t, r, "local://dev", "")
	wrapperContract(t, r, awsKey, awsOtherKey)
	wrapperContract(t, r, gcpKey, gcpOtherKey)
	// A key wrapped by one service is never handed to another
	ctx := context.Background()
	w, _ := r.Wrap(ctx, awsKey, []byte("k"), []byte("a"))
	if _, err := r.Unwrap(ctx, gcpKey, w, []byte("a")); !errors.Is(err, ErrKeyUnavailable) {
		t.Errorf("cross-service unwrap = %v", err)
	}
	if _, err := r.Wrap(ctx, "vault://x", []byte("k"), nil); !errors.Is(err, ErrKeyUnavailable) {
		t.Errorf("unknown scheme = %v", err)
	}
	if _, err := NewRouter(RouterOptions{}).Wrap(ctx, "local://dev", []byte("k"), nil); !errors.Is(err, ErrKeyUnavailable) {
		t.Errorf("local without a local key = %v", err)
	}
}

// TestAWSKMSLocalStack runs against NOEMR_TEST_AWS_KMS_ENDPOINT (LocalStack),
// creating a key there
func TestAWSKMSLocalStack(t *testing.T) {
	endpoint := os.Getenv("NOEMR_TEST_AWS_KMS_ENDPOINT")
	if endpoint == "" {
		t.Skip("NOEMR_TEST_AWS_KMS_ENDPOINT not set")
	}
	ctx := context.Background()
	cfg, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion("us-east-1"))
	if err != nil {
		t.Fatal(err)
	}
	admin := awskms.NewFromConfig(cfg, func(o *awskms.Options) { o.BaseEndpoint = aws.String(endpoint) })
	mk := func() string {
		k, err := admin.CreateKey(ctx, &awskms.CreateKeyInput{Description: aws.String("noemr test")})
		if err != nil {
			t.Fatal(err)
		}
		return SchemeAWSKMS + *k.KeyMetadata.Arn
	}
	w, err := NewAWSKMSWrapper(ctx, endpoint)
	if err != nil {
		t.Fatal(err)
	}
	wrapperContract(t, w, mk(), mk())
}
