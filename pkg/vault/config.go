package vault

import (
	"encoding/base64"
	"fmt"

	"github.com/no-emr/platform/pkg/config"
	"github.com/no-emr/platform/pkg/db"
)

// FromConfig builds the vault selected by configuration. Every KEK URI
// scheme is reachable, whatever the provider, so a tenant on its own key
// service key and keys wrapped before a move keep working; the provider
// names the platform key (VAULT_DEFAULT_KEK).
func FromConfig(cfg config.VaultConfig, database db.DB) (*Vault, error) {
	var local *LocalWrapper
	if cfg.LocalKEK != "" {
		kek, err := base64.StdEncoding.DecodeString(cfg.LocalKEK)
		if err != nil {
			return nil, fmt.Errorf("vault: VAULT_LOCAL_KEK is not base64: %w", err)
		}
		if local, err = NewLocalWrapper(kek); err != nil {
			return nil, err
		}
	}
	switch cfg.Provider {
	case "local":
		if local == nil {
			return nil, fmt.Errorf("vault: the local provider needs VAULT_LOCAL_KEK")
		}
	case "awskms", "gcpkms":
	default:
		return nil, fmt.Errorf("vault: unknown provider %q (local, awskms, gcpkms)", cfg.Provider)
	}
	router := NewRouter(RouterOptions{Local: local, AWSEndpoint: cfg.AWSKMSEndpoint, GCPEndpoint: cfg.GCPKMSEndpoint})
	return New(database, router, cfg.DefaultKEK, cfg.KeyCacheTTL)
}
