package oidcprovider

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"

	"github.com/go-jose/go-jose/v4"
)

// ErrSigningKeyGenFailed is returned when ECDSA key generation fails.
var ErrSigningKeyGenFailed = errors.New("oidcprovider: signing key generation failed")

// ErrSigningKeyInvalid is returned when a PEM-encoded key cannot be parsed.
var ErrSigningKeyInvalid = errors.New("oidcprovider: invalid signing key")

// GenerateSigningKey generates a new ECDSA P-256 private key and returns it as
// a PEM-encoded PKCS8 string suitable for storage in bases.yaml.
func GenerateSigningKey() (string, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", ErrSigningKeyGenFailed
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return "", ErrSigningKeyGenFailed
	}
	block := &pem.Block{Type: "PRIVATE KEY", Bytes: der}
	return string(pem.EncodeToMemory(block)), nil
}

// ParseSigningKey parses a PEM-encoded ECDSA private key produced by
// GenerateSigningKey and returns it as a crypto.Signer.
func ParseSigningKey(pemKey string) (crypto.Signer, error) {
	block, _ := pem.Decode([]byte(pemKey))
	if block == nil {
		return nil, ErrSigningKeyInvalid
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, ErrSigningKeyInvalid
	}
	ecKey, ok := key.(*ecdsa.PrivateKey)
	if !ok {
		return nil, ErrSigningKeyInvalid
	}
	return ecKey, nil
}

// signingKeyImpl wraps an ECDSA private key and implements op.SigningKey.
type signingKeyImpl struct {
	id  string
	key crypto.Signer // *ecdsa.PrivateKey
}

func (s *signingKeyImpl) SignatureAlgorithm() jose.SignatureAlgorithm { return jose.ES256 }
func (s *signingKeyImpl) Key() any                                    { return s.key }
func (s *signingKeyImpl) ID() string                                  { return s.id }

// publicKeyImpl wraps an ECDSA public key and implements op.Key.
type publicKeyImpl struct {
	id  string
	key *ecdsa.PublicKey
}

func (k *publicKeyImpl) ID() string                                  { return k.id }
func (k *publicKeyImpl) Algorithm() jose.SignatureAlgorithm          { return jose.ES256 }
func (k *publicKeyImpl) Use() string                                 { return "sig" }
func (k *publicKeyImpl) Key() any                                    { return k.key }
