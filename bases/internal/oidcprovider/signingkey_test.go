package oidcprovider_test

import (
	"crypto/ecdsa"
	"testing"

	"gopkg.in/yaml.v3"

	"bases/internal/oidcprovider"
)

func TestGenerateSigningKey_ReturnsNonEmpty(t *testing.T) {
	t.Parallel()
	key, err := oidcprovider.GenerateSigningKey()
	if err != nil {
		t.Fatalf("GenerateSigningKey: %v", err)
	}
	if key == "" {
		t.Error("expected non-empty signing key")
	}
}

func TestGenerateSigningKey_IsUnique(t *testing.T) {
	t.Parallel()
	key1, err := oidcprovider.GenerateSigningKey()
	if err != nil {
		t.Fatalf("GenerateSigningKey (1): %v", err)
	}
	key2, err := oidcprovider.GenerateSigningKey()
	if err != nil {
		t.Fatalf("GenerateSigningKey (2): %v", err)
	}
	if key1 == key2 {
		t.Error("expected unique signing keys across calls")
	}
}

func TestParseSigningKey_ReturnsECDSA(t *testing.T) {
	t.Parallel()
	pem, err := oidcprovider.GenerateSigningKey()
	if err != nil {
		t.Fatalf("GenerateSigningKey: %v", err)
	}
	signer, err := oidcprovider.ParseSigningKey(pem)
	if err != nil {
		t.Fatalf("ParseSigningKey: %v", err)
	}
	if _, ok := signer.(*ecdsa.PrivateKey); !ok {
		t.Errorf("expected *ecdsa.PrivateKey, got %T", signer)
	}
}

func TestParseSigningKey_InvalidInput(t *testing.T) {
	t.Parallel()
	_, err := oidcprovider.ParseSigningKey("not-a-pem-key")
	if err == nil {
		t.Error("expected error for invalid PEM input, got nil")
	}
}

// TestSigningKey_ConfigRoundTrip verifies that a signing key survives a
// marshal/unmarshal cycle through YAML (as it would be persisted in bases.yaml).
func TestSigningKey_ConfigRoundTrip(t *testing.T) {
	t.Parallel()
	pem, err := oidcprovider.GenerateSigningKey()
	if err != nil {
		t.Fatalf("GenerateSigningKey: %v", err)
	}

	// Store key in a Config, round-trip through YAML.
	cfg := oidcprovider.Config{SigningKey: pem}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatalf("yaml.Marshal: %v", err)
	}
	var cfg2 oidcprovider.Config
	if err := yaml.Unmarshal(data, &cfg2); err != nil {
		t.Fatalf("yaml.Unmarshal: %v", err)
	}

	// Parse both the original and the recovered key; their public keys must match.
	k1, err := oidcprovider.ParseSigningKey(pem)
	if err != nil {
		t.Fatalf("ParseSigningKey (original): %v", err)
	}
	k2, err := oidcprovider.ParseSigningKey(cfg2.SigningKey)
	if err != nil {
		t.Fatalf("ParseSigningKey (recovered): %v", err)
	}

	ec1, ok1 := k1.(*ecdsa.PrivateKey)
	ec2, ok2 := k2.(*ecdsa.PrivateKey)
	if !ok1 || !ok2 {
		t.Fatalf("expected *ecdsa.PrivateKey for both keys")
	}
	if ec1.X.Cmp(ec2.X) != 0 || ec1.Y.Cmp(ec2.Y) != 0 {
		t.Error("public key mismatch after YAML round-trip")
	}
}
