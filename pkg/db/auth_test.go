package db

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"

	"github.com/no-emr/platform/pkg/config"
)

func TestRDSIAMToken(t *testing.T) {
	src := rdsIAM{region: "eu-west-1", creds: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
		return aws.Credentials{AccessKeyID: "AKIDEXAMPLE", SecretAccessKey: "secret"}, nil
	})}
	tok, err := src.Password(context.Background(), "db.example.eu-west-1.rds.amazonaws.com", 5432, "noemr_service")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse("https://" + tok)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Host != "db.example.eu-west-1.rds.amazonaws.com:5432" || q.Get("Action") != "connect" || q.Get("DBUser") != "noemr_service" ||
		!strings.Contains(q.Get("X-Amz-Credential"), "/eu-west-1/rds-db/") || q.Get("X-Amz-Signature") == "" {
		t.Errorf("token = %s", tok)
	}
}

func TestCloudSQLIAMToken(t *testing.T) {
	src := cloudSQLIAM{tokens: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "ya29.test", Expiry: time.Now().Add(time.Hour)})}
	if p, err := src.Password(context.Background(), "10.0.0.3", 5432, "noemr@example-project.iam"); err != nil || p != "ya29.test" {
		t.Fatalf("password = %q, %v", p, err)
	}
}

type fixedPassword string

func (f fixedPassword) Password(context.Context, string, uint16, string) (string, error) {
	return string(f), nil
}

func TestIAMNeedsTLSAndNoPassword(t *testing.T) {
	for dsn, ok := range map[string]bool{
		"postgres://u@db:5432/noemr?sslmode=require":     true,
		"postgres://u@db:5432/noemr?sslmode=verify-full": true,
		"postgres://u@db:5432/noemr":                     false, // prefer: plaintext fallback
		"postgres://u@db:5432/noemr?sslmode=disable":     false,
		"postgres://u:pw@db:5432/noemr?sslmode=require":  false,
	} {
		cc, err := pgx.ParseConfig(dsn)
		if err != nil {
			t.Fatal(err)
		}
		before, err := withPasswordSource(cc, fixedPassword("tok"))
		if (err == nil) != ok {
			t.Errorf("%s: err = %v", dsn, err)
			continue
		}
		if ok {
			c := cc.Copy()
			if err := before(context.Background(), c); err != nil || c.Password != "tok" {
				t.Errorf("%s: password %q, %v", dsn, c.Password, err)
			}
		}
	}
}

func TestDBAuthSetting(t *testing.T) {
	if src, err := passwordSourceFor(context.Background(), config.DatabaseConfig{}); src != nil || err != nil {
		t.Errorf("default = %v, %v", src, err)
	}
	if _, err := passwordSourceFor(context.Background(), config.DatabaseConfig{Auth: "kerberos"}); err == nil {
		t.Error("an unknown DB_AUTH was accepted")
	}
	t.Setenv("AWS_REGION", "")
	t.Setenv("AWS_DEFAULT_REGION", "")
	t.Setenv("AWS_CONFIG_FILE", t.TempDir()+"/none")
	if _, err := passwordSourceFor(context.Background(), config.DatabaseConfig{Auth: AuthAWSIAM}); err == nil || !strings.Contains(err.Error(), "region") {
		t.Errorf("aws-iam without a region = %v", err)
	}
	if src, err := passwordSourceFor(context.Background(), config.DatabaseConfig{Auth: AuthAWSIAM, AWSRegion: "eu-west-1"}); err != nil || src.(rdsIAM).region != "eu-west-1" {
		t.Errorf("aws-iam = %v, %v", src, err)
	}
}
