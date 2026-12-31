// Command dev-signin is a sign-in issuer for local development only. It lets
// a developer sign in as any name, so the parts of NoEMR that belong to a
// signed-in person (owning a record, grants, shares, the access log, export
// and deletion) can be tried without an identity provider.
//
// It refuses to run unless ENVIRONMENT=local and listens on 127.0.0.1 only.
// Its signing key lives in memory: tokens stop working when it restarts. It
// is an OpenID Connect issuer only as far as NoEMR needs: discovery, keys,
// and a signed ID token. Never point a real host at it.
//
//	GET /token?name=alice   an ID token whose subject is "alice", valid one hour
package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"syscall"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

// Audience is the client ID tokens are issued for; NOEMR_OIDC_ISSUERS names it
const Audience = "noemr-local"

var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "dev-signin:", err)
		os.Exit(1)
	}
}

func run() error {
	if os.Getenv("ENVIRONMENT") != "local" {
		return errors.New("refusing to run: this issuer signs in anyone, so it runs only with ENVIRONMENT=local")
	}
	port := 8087
	if p := os.Getenv("DEV_SIGNIN_PORT"); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil {
			return fmt.Errorf("DEV_SIGNIN_PORT: %w", err)
		}
		port = n
	}
	issuer := fmt.Sprintf("http://localhost:%d", port)
	h, err := newHandler(issuer)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	fmt.Printf("dev-signin: issuer %s, audience %s (local development only)\n", issuer, Audience)
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// newHandler serves discovery, the public key and tokens for issuer
func newHandler(issuer string) (http.Handler, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	keyID := strconv.FormatInt(time.Now().UnixNano(), 36)
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key},
		(&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", keyID))
	if err != nil {
		return nil, err
	}
	jwks := jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: keyID, Algorithm: "RS256", Use: "sig"}}}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]interface{}{
			"issuer":                                issuer,
			"jwks_uri":                              issuer + "/jwks",
			"authorization_endpoint":                issuer + "/token",
			"response_types_supported":              []string{"id_token"},
			"subject_types_supported":               []string{"public"},
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, jwks) })
	mux.HandleFunc("GET /token", func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Query().Get("name")
		if !validName.MatchString(name) {
			http.Error(w, "name: lowercase letters, digits, dot, dash or underscore", http.StatusBadRequest)
			return
		}
		now := time.Now()
		raw, err := jwt.Signed(signer).Claims(jwt.Claims{Issuer: issuer, Subject: name, Audience: jwt.Audience{Audience},
			IssuedAt: jwt.NewNumericDate(now), Expiry: jwt.NewNumericDate(now.Add(time.Hour))}).
			Claims(map[string]interface{}{"auth_time": now.Unix()}).Serialize()
		if err != nil {
			http.Error(w, "sign token", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = fmt.Fprintln(w, raw)
	})
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok")) })
	return mux, nil
}

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
