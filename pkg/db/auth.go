package db

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	rdsauth "github.com/aws/aws-sdk-go-v2/feature/rds/auth"
	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"

	"github.com/no-emr/platform/pkg/config"
)

// Database sign-in methods (DB_AUTH)
const (
	AuthPassword = "password"
	AuthAWSIAM   = "aws-iam"
	AuthGCPIAM   = "gcp-iam"
)

// cloudSQLLoginScope is the OAuth scope Cloud SQL accepts as a database password
const cloudSQLLoginScope = "https://www.googleapis.com/auth/sqlservice.login"

// passwordSource gives a fresh password for each new connection: an IAM
// token, so no database password is stored anywhere. Tokens are only
// checked when a connection opens; open connections outlive them.
type passwordSource interface {
	Password(ctx context.Context, host string, port uint16, user string) (string, error)
}

// passwordSourceFor returns nil for password sign-in
func passwordSourceFor(ctx context.Context, cfg config.DatabaseConfig) (passwordSource, error) {
	switch cfg.Auth {
	case "", AuthPassword:
		return nil, nil
	case AuthAWSIAM:
		ac, err := awsconfig.LoadDefaultConfig(ctx)
		if err != nil {
			return nil, fmt.Errorf("aws-iam database sign-in: %w", err)
		}
		region := cfg.AWSRegion
		if region == "" {
			region = ac.Region
		}
		if region == "" {
			return nil, errors.New("aws-iam database sign-in needs a region (DB_AWS_REGION or AWS_REGION)")
		}
		return rdsIAM{region: region, creds: ac.Credentials}, nil
	case AuthGCPIAM:
		ts, err := google.DefaultTokenSource(ctx, cloudSQLLoginScope)
		if err != nil {
			return nil, fmt.Errorf("gcp-iam database sign-in: %w", err)
		}
		return cloudSQLIAM{tokens: oauth2.ReuseTokenSource(nil, ts)}, nil
	}
	return nil, fmt.Errorf("DB_AUTH must be password, aws-iam or gcp-iam")
}

// rdsIAM signs an RDS IAM authentication token (valid 15 minutes) for the
// connection's host, port and user with the task's AWS credentials
type rdsIAM struct {
	region string
	creds  aws.CredentialsProvider
}

func (r rdsIAM) Password(ctx context.Context, host string, port uint16, user string) (string, error) {
	return rdsauth.BuildAuthToken(ctx, net.JoinHostPort(host, strconv.Itoa(int(port))), r.region, user, r.creds)
}

// cloudSQLIAM uses an OAuth access token of the service account as the
// password, which Cloud SQL accepts for IAM database users
type cloudSQLIAM struct {
	tokens oauth2.TokenSource
}

func (c cloudSQLIAM) Password(context.Context, string, uint16, string) (string, error) {
	t, err := c.tokens.Token()
	if err != nil {
		return "", err
	}
	return t.AccessToken, nil
}

// withPasswordSource sets each new connection's password from src. IAM
// tokens are bearer credentials: they are refused over a connection without TLS.
func withPasswordSource(cc *pgx.ConnConfig, src passwordSource) (func(context.Context, *pgx.ConnConfig) error, error) {
	// sslmode=prefer (the default) keeps a plaintext fallback: refused too
	tls := cc.TLSConfig != nil
	for _, f := range cc.Fallbacks {
		tls = tls && f.TLSConfig != nil
	}
	if !tls {
		return nil, errors.New("IAM database sign-in needs TLS: set sslmode=require or verify-full in DATABASE_URL")
	}
	if cc.Password != "" {
		return nil, errors.New("with IAM database sign-in, DATABASE_URL must not carry a password")
	}
	return func(ctx context.Context, c *pgx.ConnConfig) error {
		p, err := src.Password(ctx, c.Host, c.Port, c.User)
		if err != nil {
			return fmt.Errorf("database sign-in token: %w", err)
		}
		c.Password = p
		return nil
	}, nil
}
