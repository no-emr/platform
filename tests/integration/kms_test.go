//go:build integration

package integration

import (
	"context"
	"crypto/rand"
	"os"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	awskms "github.com/aws/aws-sdk-go-v2/service/kms"

	"github.com/no-emr/platform/pkg/vault"
)

// TestTenantMovesToAWSKMS moves a tenant from the local key to an AWS KMS
// key (LocalStack, NOEMR_TEST_AWS_KMS_ENDPOINT) and back: data sealed before
// each move stays readable, and the tenant's keys are wrapped only by the key
// it is on
func TestTenantMovesToAWSKMS(t *testing.T) {
	endpoint := os.Getenv("NOEMR_TEST_AWS_KMS_ENDPOINT")
	if endpoint == "" {
		t.Skip("NOEMR_TEST_AWS_KMS_ENDPOINT not set")
	}
	e := setup(t)
	ctx := context.Background()
	cfg, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion("us-east-1"))
	if err != nil {
		t.Fatal(err)
	}
	k, err := awskms.NewFromConfig(cfg, func(o *awskms.Options) { o.BaseEndpoint = aws.String(endpoint) }).
		CreateKey(ctx, &awskms.CreateKeyInput{Description: aws.String("noemr tenant key")})
	if err != nil {
		t.Fatal(err)
	}
	tenantKEK := vault.SchemeAWSKMS + *k.KeyMetadata.Arn

	kek := make([]byte, 32)
	_, _ = rand.Read(kek)
	local, _ := vault.NewLocalWrapper(kek)
	keys, err := vault.New(e.db, vault.NewRouter(vault.RouterOptions{Local: local, AWSEndpoint: endpoint}), "local://platform", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer keys.Close()
	tenantID := createTenant(t, e)
	before, err := keys.Seal(ctx, tenantID, vault.PurposeIdentifier, "r1", []byte("sealed under the local key"))
	if err != nil {
		t.Fatal(err)
	}
	if err := keys.CheckKEK(ctx, tenantKEK); err != nil {
		t.Fatalf("check the KMS key: %v", err)
	}
	if err := keys.SetTenantKEK(ctx, tenantID, tenantKEK); err != nil {
		t.Fatal(err)
	}
	wrappedBy := func() []string {
		var out []string
		rows, _ := e.db.Query(ctx, `SELECT DISTINCT kek_uri FROM tenant_key WHERE tenant_id = $1`, tenantID)
		defer rows.Close()
		for rows.Next() {
			var s string
			rows.Scan(&s)
			out = append(out, s)
		}
		return out
	}
	if got := wrappedBy(); len(got) != 1 || got[0] != tenantKEK {
		t.Errorf("tenant keys wrapped by %v", got)
	}
	keys.Forget(tenantID) // unwrap through KMS, not the cache
	if plain, err := keys.Open(ctx, tenantID, vault.PurposeIdentifier, "r1", before); err != nil || string(plain) != "sealed under the local key" {
		t.Fatalf("open after the move = %q, %v", plain, err)
	}
	after, _ := keys.Seal(ctx, tenantID, vault.PurposeIdentifier, "r2", []byte("sealed under KMS"))

	// Back to the platform key
	if err := keys.SetTenantKEK(ctx, tenantID, ""); err != nil {
		t.Fatal(err)
	}
	keys.Forget(tenantID)
	if got := wrappedBy(); len(got) != 1 || got[0] != "local://platform" {
		t.Errorf("after moving back, wrapped by %v", got)
	}
	if plain, err := keys.Open(ctx, tenantID, vault.PurposeIdentifier, "r2", after); err != nil || string(plain) != "sealed under KMS" {
		t.Errorf("open after moving back = %q, %v", plain, err)
	}
}
