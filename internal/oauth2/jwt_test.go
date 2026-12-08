package oauth2

import (
	"auth-server/internal"
	"auth-server/internal/model"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gooauth2 "github.com/go-oauth2/oauth2/v4"
	gooauth2models "github.com/go-oauth2/oauth2/v4/models"
)

func generateRSAKeyPEMs(t *testing.T) (pkcs1PEM string, pkcs8PEM string, key *rsa.PrivateKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	pkcs1 := pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(key),
	})
	pkcs8Bytes, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal pkcs8 rsa key: %v", err)
	}
	pkcs8 := pem.EncodeToMemory(&pem.Block{
		Type:  "PRIVATE KEY",
		Bytes: pkcs8Bytes,
	})
	return string(pkcs1), string(pkcs8), key
}

func TestLoadJWTConfigFromFilesAndPrecedence(t *testing.T) {
	oldCfg := internal.AuthServerConfig
	oldKeys := JWTKeys
	t.Cleanup(func() {
		internal.AuthServerConfig = oldCfg
		JWTKeys = oldKeys
	})

	dir := t.TempDir()
	filePKCS1PEM, filePKCS8PEM, fileRSAKey := generateRSAKeyPEMs(t)
	inlinePKCS1PEM, _, inlineRSAKey := generateRSAKeyPEMs(t)

	pkcs1Path := filepath.Join(dir, "rsa-pkcs1.pem")
	pkcs8Path := filepath.Join(dir, "rsa-pkcs8.pem")
	hsPath := filepath.Join(dir, "hs512.key")
	if err := os.WriteFile(pkcs1Path, []byte(filePKCS1PEM), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pkcs8Path, []byte(filePKCS8PEM), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hsPath, []byte("hs512-from-file\n"), 0600); err != nil {
		t.Fatal(err)
	}

	internal.AuthServerConfig = internal.Config{
		Issuer: "https://auth.example.invalid",
		JWT: []internal.JWTConfig{
			{Kid: "rsa-file-pkcs1", Alg: "RS256", SecFile: pkcs1Path},
			{Kid: "rsa-file-pkcs8", Alg: "RS256", SecFile: pkcs8Path},
			{Kid: "rsa-inline", Alg: "RS256", Sec: inlinePKCS1PEM, SecFile: filepath.Join(dir, "missing.pem")},
			{Kid: "hs-file", Alg: "HS512", SecFile: hsPath},
			{Kid: "hs-inline", Alg: "HS512", Sec: "hs512-inline", SecFile: filepath.Join(dir, "missing.key")},
		},
	}

	if err := LoadJWTConfig(); err != nil {
		t.Fatalf("LoadJWTConfig failed: %v", err)
	}
	if len(JWTKeys) != 5 {
		t.Fatalf("expected 5 keys, got %d", len(JWTKeys))
	}

	rsa0, ok := JWTKeys[0].(*model.RSAKey)
	if !ok || !rsa0.PrivateKey.Equal(fileRSAKey) || rsa0.Kid() != "rsa-file-pkcs1" {
		t.Fatalf("unexpected first RS256 key: %#v", JWTKeys[0])
	}
	if internal.AuthServerConfig.JWT[0].Sec == "" {
		t.Fatal("expected resolved secret to be populated on AuthServerConfig.JWT[0].Sec for session signing")
	}

	rsa1, ok := JWTKeys[1].(*model.RSAKey)
	if !ok || !rsa1.PrivateKey.Equal(fileRSAKey) || rsa1.Kid() != "rsa-file-pkcs8" {
		t.Fatalf("unexpected second RS256 key: %#v", JWTKeys[1])
	}

	rsa2, ok := JWTKeys[2].(*model.RSAKey)
	if !ok || !rsa2.PrivateKey.Equal(inlineRSAKey) || rsa2.Kid() != "rsa-inline" {
		t.Fatalf("expected inline RS256 key to take precedence: %#v", JWTKeys[2])
	}

	hs3, ok := JWTKeys[3].(*model.HMACKey)
	if !ok || string(hs3.Secret) != "hs512-from-file" || hs3.Kid() != "hs-file" {
		t.Fatalf("unexpected file HS512 key: %#v", JWTKeys[3])
	}

	hs4, ok := JWTKeys[4].(*model.HMACKey)
	if !ok || string(hs4.Secret) != "hs512-inline" || hs4.Kid() != "hs-inline" {
		t.Fatalf("expected inline HS512 key to take precedence: %#v", JWTKeys[4])
	}

	// Verify the RS256 key loaded from file can sign and verify an access token end-to-end.
	tokenInfo := gooauth2models.NewToken()
	tokenInfo.SetAccessCreateAt(time.Now())
	tokenInfo.SetAccessExpiresIn(time.Hour)
	tokenInfo.SetScope("manage:system")
	access, _, err := NewJWTAccessGenerate().Token(context.Background(), &gooauth2.GenerateBasic{
		Client:    &gooauth2models.Client{ID: "client-1"},
		UserID:    "42",
		TokenInfo: tokenInfo,
	}, false)
	if err != nil {
		t.Fatalf("sign access token with file-loaded RSA key: %v", err)
	}
	claims, err := ParseAccessToken(access, "client-1")
	if err != nil {
		t.Fatalf("verify access token signed with file-loaded RSA key: %v", err)
	}
	if claims.Subject != "42" || claims.ClientID != "client-1" || claims.Scope != "manage:system" {
		t.Fatalf("unexpected token claims: %#v", claims)
	}
}

func TestLoadJWTConfigErrors(t *testing.T) {
	oldCfg := internal.AuthServerConfig
	oldKeys := JWTKeys
	t.Cleanup(func() {
		internal.AuthServerConfig = oldCfg
		JWTKeys = oldKeys
	})

	dir := t.TempDir()
	emptyPath := filepath.Join(dir, "empty.key")
	invalidPEMPath := filepath.Join(dir, "invalid.pem")
	if err := os.WriteFile(emptyPath, []byte(" \n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(invalidPEMPath, []byte("not-a-pem"), 0600); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name     string
		cfg      internal.JWTConfig
		expected string
	}{
		{
			name:     "rs256 missing file",
			cfg:      internal.JWTConfig{Kid: "r1", Alg: "RS256", SecFile: filepath.Join(dir, "missing.pem")},
			expected: "read jwt key file",
		},
		{
			name:     "hs512 missing file",
			cfg:      internal.JWTConfig{Kid: "h1", Alg: "HS512", SecFile: filepath.Join(dir, "missing.key")},
			expected: "read jwt key file",
		},
		{
			name:     "rs256 empty file",
			cfg:      internal.JWTConfig{Kid: "r1", Alg: "RS256", SecFile: emptyPath},
			expected: "is empty",
		},
		{
			name:     "hs512 empty file",
			cfg:      internal.JWTConfig{Kid: "h1", Alg: "HS512", SecFile: emptyPath},
			expected: "is empty",
		},
		{
			name:     "rs256 invalid pem file",
			cfg:      internal.JWTConfig{Kid: "r1", Alg: "RS256", SecFile: invalidPEMPath},
			expected: "failed to parse PEM block",
		},
		{
			name:     "rs256 missing both",
			cfg:      internal.JWTConfig{Kid: "r1", Alg: "RS256"},
			expected: "neither sec nor sec-file",
		},
		{
			name:     "hs512 missing both",
			cfg:      internal.JWTConfig{Kid: "h1", Alg: "HS512"},
			expected: "neither sec nor sec-file",
		},
		{
			name:     "unknown alg",
			cfg:      internal.JWTConfig{Kid: "u1", Alg: "ES256", Sec: "x"},
			expected: "unknown alg",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			internal.AuthServerConfig = internal.Config{JWT: []internal.JWTConfig{tc.cfg}}
			err := LoadJWTConfig()
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.expected)
			}
			if !strings.Contains(err.Error(), tc.expected) {
				t.Fatalf("expected error containing %q, got %v", tc.expected, err)
			}
		})
	}
}
