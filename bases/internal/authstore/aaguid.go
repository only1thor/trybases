package authstore

import "fmt"

// aaguidNames maps lowercase 32-hex-char AAGUID strings to human-readable
// authenticator names. Covers the most common passkey authenticators.
// The format is the raw 16 bytes encoded as 32 lowercase hex digits (no dashes).
var aaguidNames = map[string]string{
	// Apple
	"fbfc3007154e4ecc8c0b6e020557d7bd": "iCloud Keychain",
	"ada5f7d7c9344a4ca9b69a6d06c2bd38": "Apple Touch ID",
	// Google
	"ea9b8d664d011d213ce4b6b48cb575d4": "Google Password Manager",
	"b93fd96112b444b5a67f4ed6d2fd56e8": "Chromium Browser",
	// Microsoft / Windows Hello
	"08987058cadc4b81b6e130de50dcbe96": "Windows Hello",
	"9ddd1817af5a4672a2b93e3dd95000a9": "Windows Hello PIN",
	"6028b017b1d44c02b4b3afcdafc96f80": "Windows Hello",
	// YubiKey
	"fa2b99dc9e3942578f924a30d23c4118": "YubiKey 5 NFC",
	"2fc0579f811347eab116bb5a8db9202a": "YubiKey 5C NFC",
	"c5ef55ffad9a4b9fb580adebafe026d0": "YubiKey 5Ci",
	"c1f9a0bc14305d441107ed3efa3890be": "YubiKey 5C",
	"cb69481e8ff74226143e0e8fe1a1f5ab": "YubiKey 5 NFC (FIDO2)",
	// Android / Samsung
	"b93fd96112b444b5a67f4ed6d2fd56e9": "Android Authenticator",
	"53414d53554e47b93fd96112b444b5a6": "Samsung Pass",
	// 1Password
	"bada5566a7aa401fd98232424851737b": "1Password",
	// Dashlane
	"d548826e79b4db40a3d8d95ec1fe6662": "Dashlane",
	// iCloud Keychain (legacy)
	"dd4ec289e01d41319f3a164f265cbfe0": "iCloud Keychain",
	// Proton Pass
	"530b3acbeefb4a3cbabe8b8e2b9f0b7f": "Proton Pass",
}

// NameFromAAGUID returns a human-readable authenticator name for the given
// AAGUID bytes, or an empty string if the AAGUID is unknown.
func NameFromAAGUID(aaguid []byte) string {
	if len(aaguid) != 16 {
		return ""
	}
	return aaguidNames[fmt.Sprintf("%x", aaguid)]
}
