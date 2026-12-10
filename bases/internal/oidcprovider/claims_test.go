package oidcprovider_test

import (
	"testing"
	"time"

	"bases/internal/authstore"
	"bases/internal/oidcprovider"
)

func adminUser() authstore.User {
	return authstore.User{
		ID:        "u-admin",
		Username:  "alice",
		Email:     "alice@example.com",
		IsAdmin:   true,
		CreatedAt: time.Unix(1700000000, 0).UTC(),
	}
}

func nonAdminUser() authstore.User {
	return authstore.User{
		ID:        "u-plain",
		Username:  "bob",
		Email:     "bob@example.com",
		IsAdmin:   false,
		CreatedAt: time.Unix(1700000001, 0).UTC(),
	}
}

func TestBuildClaims_Sub(t *testing.T) {
	t.Parallel()
	u := adminUser()
	claims := oidcprovider.BuildClaims(u)
	if claims["sub"] != u.ID {
		t.Errorf("sub: got %v, want %q", claims["sub"], u.ID)
	}
}

func TestBuildClaims_Email(t *testing.T) {
	t.Parallel()
	u := adminUser()
	claims := oidcprovider.BuildClaims(u)
	if claims["email"] != u.Email {
		t.Errorf("email: got %v, want %q", claims["email"], u.Email)
	}
}

func TestBuildClaims_PreferredUsername(t *testing.T) {
	t.Parallel()
	u := adminUser()
	claims := oidcprovider.BuildClaims(u)
	if claims["preferred_username"] != u.Username {
		t.Errorf("preferred_username: got %v, want %q", claims["preferred_username"], u.Username)
	}
}

func TestBuildClaims_Name(t *testing.T) {
	t.Parallel()
	u := adminUser()
	claims := oidcprovider.BuildClaims(u)
	if claims["name"] != u.Username {
		t.Errorf("name: got %v, want %q", claims["name"], u.Username)
	}
}

func TestBuildClaims_Groups_Admin(t *testing.T) {
	t.Parallel()
	claims := oidcprovider.BuildClaims(adminUser())
	groups, ok := claims["groups"].([]string)
	if !ok {
		t.Fatalf("groups: expected []string, got %T (%v)", claims["groups"], claims["groups"])
	}
	if len(groups) != 1 || groups[0] != "bases-admins" {
		t.Errorf("groups: got %v, want [\"bases-admins\"]", groups)
	}
}

func TestBuildClaims_Groups_NonAdmin(t *testing.T) {
	t.Parallel()
	claims := oidcprovider.BuildClaims(nonAdminUser())
	groups, ok := claims["groups"].([]string)
	if !ok {
		t.Fatalf("groups: expected []string, got %T (%v)", claims["groups"], claims["groups"])
	}
	if len(groups) != 0 {
		t.Errorf("groups: got %v, want []", groups)
	}
}
