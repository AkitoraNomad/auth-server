package internal

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func generateTestRSAPEMs(t *testing.T) (pkcs1PEM string, pkcs8PEM string, key *rsa.PrivateKey) {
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

func generateTestECDSAPKCS8PEM(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate ecdsa key: %v", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal ecdsa key: %v", err)
	}
	return string(pem.EncodeToMemory(&pem.Block{
		Type:  "PRIVATE KEY",
		Bytes: der,
	}))
}

func TestLoadConfigDefaultsAndOverrides(t *testing.T) {
	t.Setenv("ADMIN_CLIENT_ID", "9")
	t.Setenv("OAUTH_ISSUER", "https://auth.example.invalid/")
	t.Setenv("CONFIG_TEST_SECRET", "fixture-secret")
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("admin:\n  client-id: 9\ncloudflare:\n  turnstile:\n    key: fixture\n    secret: ${CONFIG_TEST_SECRET}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	original := AuthServerConfig
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Admin.ClientID != 0 || cfg.Issuer != "https://auth.example.invalid" || cfg.Port != 8080 || cfg.Redis.Port != "6379" || len(cfg.JWT) != 1 || cfg.JWT[0].Alg != "RS256" || cfg.Cloudflare.Turnstile.Secret != "fixture-secret" {
		t.Fatalf("bad defaults/overrides: client=%d issuer=%q", cfg.Admin.ClientID, cfg.Issuer)
	}
	if AuthServerConfig.Port != original.Port || AuthServerConfig.Admin.ClientID != original.Admin.ClientID {
		t.Fatal("LoadConfig changed global config")
	}
}

func TestLoadConfigReturnsErrors(t *testing.T) {
	if _, err := LoadConfig(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Fatal("missing config accepted")
	}
	for _, tc := range []struct{ name, source, expected string }{
		{"yaml", "host: [", "parse config"},
		{"env", "db: ${AUTH_REGRESSION_UNSET_VARIABLE}\n", "AUTH_REGRESSION_UNSET_VARIABLE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(path, []byte(tc.source), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadConfig(path); err == nil || !strings.Contains(err.Error(), tc.expected) {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestLoadConfigJWTKeyPrecedenceAndFiles(t *testing.T) {
	dir := t.TempDir()
	rsaInlinePEM, _, rsaInlineKey := generateTestRSAPEMs(t)
	rsaFilePKCS1PEM, rsaFilePKCS8PEM, rsaFileKey := generateTestRSAPEMs(t)

	keysDir := filepath.Join(dir, "keys")
	if err := os.MkdirAll(keysDir, 0700); err != nil {
		t.Fatal(err)
	}
	pkcs1Path := filepath.Join(keysDir, "rsa-pkcs1.pem")
	pkcs8Path := filepath.Join(keysDir, "rsa-pkcs8.pem")
	hsPath := filepath.Join(keysDir, "hs512.key")
	if err := os.WriteFile(pkcs1Path, []byte(rsaFilePKCS1PEM), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pkcs8Path, []byte(rsaFilePKCS8PEM), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hsPath, []byte("file-hs512-secret\r\n"), 0600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("TEST_RSA_PKCS8_FILE", pkcs8Path)
	t.Setenv("TEST_EMPTY_INLINE_SEC", "")

	indentedInlinePEM := "      " + strings.ReplaceAll(strings.TrimSpace(rsaInlinePEM), "\n", "\n      ")
	configYAML := fmt.Sprintf(`cloudflare:
  turnstile:
    key: fixture
    secret: fixture
jwt:
  - kid: rsa-inline-wins
    alg: RS256
    sec: |
%s
    sec-file: %s
  - kid: rsa-pkcs1-rel
    alg: RS256
    sec: ${TEST_EMPTY_INLINE_SEC}
    sec-file: keys/rsa-pkcs1.pem
  - kid: rsa-pkcs8-env
    alg: RS256
    sec-file: ${TEST_RSA_PKCS8_FILE}
  - kid: hs-inline-wins
    alg: HS512
    sec: inline-hs512-secret
    sec-file: %s
  - kid: hs-from-file
    alg: HS512
    sec: "   "
    sec-file: keys/hs512.key
`, indentedInlinePEM, filepath.Join(dir, "does-not-exist.pem"), filepath.Join(dir, "does-not-exist.key"))

	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte(configYAML), 0600); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if len(cfg.JWT) != 5 {
		t.Fatalf("expected 5 jwt entries, got %d", len(cfg.JWT))
	}

	parsedInline, err := ParseRSAPrivateKeyPEM(cfg.JWT[0].Sec)
	if err != nil {
		t.Fatalf("parse inline rsa key: %v", err)
	}
	if !parsedInline.Equal(rsaInlineKey) {
		t.Fatal("expected inline RS256 key to take precedence over sec-file")
	}

	parsedPKCS1, err := ParseRSAPrivateKeyPEM(cfg.JWT[1].Sec)
	if err != nil {
		t.Fatalf("parse pkcs1 rsa key: %v", err)
	}
	if !parsedPKCS1.Equal(rsaFileKey) {
		t.Fatal("expected RS256 PKCS#1 key loaded from relative sec-file")
	}

	parsedPKCS8, err := ParseRSAPrivateKeyPEM(cfg.JWT[2].Sec)
	if err != nil {
		t.Fatalf("parse pkcs8 rsa key: %v", err)
	}
	if !parsedPKCS8.Equal(rsaFileKey) {
		t.Fatal("expected RS256 PKCS#8 key loaded from env sec-file")
	}

	if cfg.JWT[3].Sec != "inline-hs512-secret" {
		t.Fatalf("expected inline HS512 secret to take precedence, got %q", cfg.JWT[3].Sec)
	}
	if cfg.JWT[4].Sec != "file-hs512-secret" {
		t.Fatalf("expected trimmed HS512 secret from file, got %q", cfg.JWT[4].Sec)
	}
}

func TestLoadConfigJWTKeyErrors(t *testing.T) {
	dir := t.TempDir()
	validRSAPEM, _, _ := generateTestRSAPEMs(t)
	ecdsaPEM := generateTestECDSAPKCS8PEM(t)

	validRSAPath := filepath.Join(dir, "valid-rsa.pem")
	emptyPath := filepath.Join(dir, "empty.key")
	invalidPEMPath := filepath.Join(dir, "invalid.pem")
	ecdsaPath := filepath.Join(dir, "ecdsa.pem")
	subDir := filepath.Join(dir, "keydir")
	if err := os.WriteFile(validRSAPath, []byte(validRSAPEM), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(emptyPath, []byte("   \n\t\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(invalidPEMPath, []byte("not-a-valid-pem"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ecdsaPath, []byte(ecdsaPEM), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(subDir, 0700); err != nil {
		t.Fatal(err)
	}

	base := "cloudflare:\n  turnstile:\n    key: fixture\n    secret: fixture\n"
	cases := []struct {
		name     string
		jwtYAML  string
		expected string
	}{
		{
			name:     "rs256 missing file",
			jwtYAML:  "jwt:\n  - kid: r1\n    alg: RS256\n    sec-file: missing.pem\n",
			expected: "read jwt key file",
		},
		{
			name:     "hs512 missing file",
			jwtYAML:  "jwt:\n  - kid: h1\n    alg: HS512\n    sec-file: missing.key\n",
			expected: "read jwt key file",
		},
		{
			name:     "rs256 empty file",
			jwtYAML:  fmt.Sprintf("jwt:\n  - kid: r1\n    alg: RS256\n    sec-file: %s\n", emptyPath),
			expected: "is empty",
		},
		{
			name:     "hs512 empty file",
			jwtYAML:  fmt.Sprintf("jwt:\n  - kid: h1\n    alg: HS512\n    sec-file: %s\n", emptyPath),
			expected: "is empty",
		},
		{
			name:     "sec-file is directory",
			jwtYAML:  fmt.Sprintf("jwt:\n  - kid: h1\n    alg: HS512\n    sec-file: %s\n", subDir),
			expected: "read jwt key file",
		},
		{
			name:     "rs256 invalid pem file",
			jwtYAML:  fmt.Sprintf("jwt:\n  - kid: r1\n    alg: RS256\n    sec-file: %s\n", invalidPEMPath),
			expected: "failed to parse PEM block",
		},
		{
			name:     "rs256 non-rsa key file",
			jwtYAML:  fmt.Sprintf("jwt:\n  - kid: r1\n    alg: RS256\n    sec-file: %s\n", ecdsaPath),
			expected: "private key is not RSA",
		},
		{
			name:     "rs256 invalid inline sec does not silently fall back to sec-file",
			jwtYAML:  fmt.Sprintf("jwt:\n  - kid: r1\n    alg: RS256\n    sec: invalid-inline-key\n    sec-file: %s\n", validRSAPath),
			expected: "failed to parse PEM block",
		},
		{
			name:     "rs256 neither sec nor sec-file",
			jwtYAML:  "jwt:\n  - kid: r1\n    alg: RS256\n",
			expected: "neither sec nor sec-file",
		},
		{
			name:     "hs512 neither sec nor sec-file",
			jwtYAML:  "jwt:\n  - kid: h1\n    alg: HS512\n",
			expected: "neither sec nor sec-file",
		},
		{
			name:     "unknown alg",
			jwtYAML:  "jwt:\n  - kid: u1\n    alg: ES256\n    sec: something\n",
			expected: "unknown alg",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfgPath := filepath.Join(dir, "config-"+strings.ReplaceAll(tc.name, " ", "-")+".yaml")
			if err := os.WriteFile(cfgPath, []byte(base+tc.jwtYAML), 0600); err != nil {
				t.Fatal(err)
			}
			_, err := LoadConfig(cfgPath)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.expected)
			}
			if !strings.Contains(err.Error(), tc.expected) {
				t.Fatalf("expected error containing %q, got %v", tc.expected, err)
			}
		})
	}
}
