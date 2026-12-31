package vault

import (
	"encoding/base64"
	"fmt"

	"github.com/no-emr/platform/pkg/config"
	"github.com/no-emr/platform/pkg/db"
)

// FromConfig builds the vault selected by configuration
func FromConfig(cfg config.VaultConfig, database db.DB) (*Vault, error) {
	var wrapper KeyWrapper
	switch cfg.Provider {
	case "local":
		kek, err := base64.StdEncoding.DecodeString(cfg.LocalKEK)
		if err != nil {
			return nil, fmt.Errorf("vault: VAULT_LOCAL_KEK is not base64: %w", err)
		}
		w, err := NewLocalWrapper(kek)
		if err != nil {
			return nil, err
		}
		wrapper = w
	default:
		return nil, fmt.Errorf("vault: unknown provider %q", cfg.Provider)
	}
	return New(database, wrapper, cfg.DefaultKEK, cfg.KeyCacheTTL)
}
