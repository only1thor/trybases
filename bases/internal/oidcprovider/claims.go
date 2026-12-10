package oidcprovider

import "bases/internal/authstore"

// BuildClaims maps a User record to OIDC claims suitable for inclusion in an
// ID token or userinfo response. The returned map always contains:
//
//   - sub: user.ID
//   - email: user.Email
//   - name: user.Username
//   - preferred_username: user.Username
//   - groups: ["bases-admins"] when user.IsAdmin is true, [] otherwise
func BuildClaims(u authstore.User) map[string]any {
	groups := []string{}
	if u.IsAdmin {
		groups = []string{"bases-admins"}
	}
	return map[string]any{
		"sub":                u.ID,
		"email":              u.Email,
		"name":               u.Username,
		"preferred_username": u.Username,
		"groups":             groups,
	}
}
