package authstore_test

import (
	"encoding/hex"
	"testing"

	"bases/internal/authstore"
)

func TestNameFromAAGUID(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input []byte
		want  string
	}{
		{
			name:  "Apple iCloud Keychain",
			input: mustDecodeHex(t, "fbfc3007154e4ecc8c0b6e020557d7bd"),
			want:  "iCloud Keychain",
		},
		{
			name:  "YubiKey 5 NFC",
			input: mustDecodeHex(t, "fa2b99dc9e3942578f924a30d23c4118"),
			want:  "YubiKey 5 NFC",
		},
		{
			name:  "unknown AAGUID returns empty string",
			input: []byte{0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f},
			want:  "",
		},
		{
			name:  "nil AAGUID returns empty string",
			input: nil,
			want:  "",
		},
		{
			name:  "empty AAGUID returns empty string",
			input: []byte{},
			want:  "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := authstore.NameFromAAGUID(tt.input)
			if got != tt.want {
				t.Errorf("NameFromAAGUID(%x) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func mustDecodeHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatalf("mustDecodeHex(%q): %v", s, err)
	}
	return b
}
