package basefile

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

const (
	authTypeOIDC    = "oidc"
	envBaseURL      = "BASE_URL"
	envOIDCClientID = "OIDC_CLIENT_ID"
)

// makeBasefile creates a temp directory containing a Basefile with the given content.
func makeBasefile(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Basefile"), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// assertValidationError asserts that err is (or wraps) a *ValidationError
// with the expected Field and Constraint.
func assertValidationError(t *testing.T, err error, field, constraint string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected validation error for field %q constraint %q, got nil", field, constraint)
	}
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected *ValidationError, got: %v", err)
	}
	if ve.Field != field {
		t.Errorf("ValidationError.Field: got %q, want %q", ve.Field, field)
	}
	if ve.Constraint != constraint {
		t.Errorf("ValidationError.Constraint: got %q, want %q", ve.Constraint, constraint)
	}
}

// --- T-003: Valid inputs ---

func TestParse_Minimal(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: myapp
image: ubuntu:24.04
port: 8080
`)
	bf, err := Parse(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if bf.Name != "myapp" {
		t.Errorf("Name: got %q, want %q", bf.Name, "myapp")
	}
	if bf.Image != "ubuntu:24.04" {
		t.Errorf("Image: got %q, want %q", bf.Image, "ubuntu:24.04")
	}
	if bf.Port != 8080 {
		t.Errorf("Port: got %d, want %d", bf.Port, 8080)
	}
}

func TestParse_FullyPopulated(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: myapp
description: My application
version: v1.2.3
image: ubuntu:24.04
port: 8080
setup:
  auth:
    type: oidc
  data:
    - name: data
      path: /data/data
    - name: db
      path: /data/db
    - name: config
      path: /data/config
    - name: etc
      path: /data/etc
env:
  FOO: bar
  BAZ: qux
tasks:
  install:
    - apt install -y myapp
    - myapp init
  start: myapp serve
  backup:db:
    - pg_dump mydb > /var/lib/bases/myapp/db/dump.sql
  backup:files:
    - tar czf /var/lib/bases/myapp/etc/backup.tar.gz /etc/myapp
`)
	bf, err := Parse(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if bf.Setup.Auth.Type != authTypeOIDC {
		t.Errorf("Auth.Type: got %q, want %q", bf.Setup.Auth.Type, authTypeOIDC)
	}
	if len(bf.Setup.Data) != 4 {
		t.Errorf("Setup.Data len: got %d, want 4", len(bf.Setup.Data))
	}
	if bf.Env["FOO"] != "bar" {
		t.Errorf("Env[FOO]: got %q, want %q", bf.Env["FOO"], "bar")
	}
	if len(bf.Tasks) != 4 {
		t.Errorf("Tasks len: got %d, want 4", len(bf.Tasks))
	}
	if len(bf.Tasks[0].Commands) != 2 {
		t.Errorf("install commands: got %d, want 2", len(bf.Tasks[0].Commands))
	}
}

func TestParse_AuthNoSetup(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: myapp
image: ubuntu:24.04
port: 8080
`)
	bf, err := Parse(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if bf.Setup.Auth.Type != "" {
		t.Errorf("Auth.Type: got %q, want empty", bf.Setup.Auth.Type)
	}
}

func TestParse_BackupTaskOrder(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: myapp
image: ubuntu:24.04
port: 8080
tasks:
  backup:files: tar czf /tmp/files.tar.gz /data
  backup:db: pg_dump mydb
  backup:config: cp -r /etc/myapp /tmp/config
`)
	bf, err := Parse(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(bf.Tasks) != 3 {
		t.Fatalf("Tasks len: got %d, want 3", len(bf.Tasks))
	}
	// Declaration order must be preserved.
	if bf.Tasks[0].Key != "backup:files" {
		t.Errorf("Tasks[0].Key: got %q, want %q", bf.Tasks[0].Key, "backup:files")
	}
	if bf.Tasks[1].Key != "backup:db" {
		t.Errorf("Tasks[1].Key: got %q, want %q", bf.Tasks[1].Key, "backup:db")
	}
	if bf.Tasks[2].Key != "backup:config" {
		t.Errorf("Tasks[2].Key: got %q, want %q", bf.Tasks[2].Key, "backup:config")
	}
}

func TestParse_EmptyFile(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, "")
	_, err := Parse(dir)
	if err == nil {
		t.Fatal("expected error for empty file, got nil")
	}
}

// --- T-004: Invalid inputs ---

func TestParse_MissingName(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
image: ubuntu:24.04
port: 8080
`)
	_, err := Parse(dir)
	assertValidationError(t, err, "name", "required")
}

func TestParse_MissingImage(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: myapp
port: 8080
`)
	_, err := Parse(dir)
	assertValidationError(t, err, "image", "required")
}

func TestParse_MissingPort(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: myapp
image: ubuntu:24.04
`)
	_, err := Parse(dir)
	assertValidationError(t, err, "port", "required")
}

func TestParse_NameUppercase(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: MyApp
image: ubuntu:24.04
port: 8080
`)
	_, err := Parse(dir)
	assertValidationError(t, err, "name", "format")
}

func TestParse_NameUnderscore(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: my_app
image: ubuntu:24.04
port: 8080
`)
	_, err := Parse(dir)
	assertValidationError(t, err, "name", "format")
}

func TestParse_NameDot(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: my.app
image: ubuntu:24.04
port: 8080
`)
	_, err := Parse(dir)
	assertValidationError(t, err, "name", "format")
}

func TestParse_NameSlash(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: my/app
image: ubuntu:24.04
port: 8080
`)
	_, err := Parse(dir)
	assertValidationError(t, err, "name", "format")
}

func TestParse_NameEmpty(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: ""
image: ubuntu:24.04
port: 8080
`)
	_, err := Parse(dir)
	assertValidationError(t, err, "name", "required")
}

func TestParse_AuthTopLevelFieldAccepted(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: myapp
image: ubuntu:24.04
port: 8080
auth:
  type: oidc
`)
	_, err := Parse(dir)
	if err != nil {
		t.Errorf("expected no error for top-level auth field, got: %v", err)
	}
}

func TestParse_AuthTypeUnrecognised(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: myapp
image: ubuntu:24.04
port: 8080
setup:
  auth:
    type: saml
`)
	_, err := Parse(dir)
	assertValidationError(t, err, "setup.auth.type", "enum")
}

func TestParse_TopLevelUnknownField(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: myapp
image: ubuntu:24.04
port: 8080
foo: bar
`)
	_, err := Parse(dir)
	assertValidationError(t, err, "foo", "unrecognised")
}

func TestParse_TaskUnrecognised(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: myapp
image: ubuntu:24.04
port: 8080
tasks:
  deploy: myapp deploy
`)
	_, err := Parse(dir)
	assertValidationError(t, err, "tasks", "unrecognised")
}

func TestParse_TaskBackupNoSubname(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: myapp
image: ubuntu:24.04
port: 8080
tasks:
  "backup:": something
`)
	_, err := Parse(dir)
	assertValidationError(t, err, "tasks", "unrecognised")
}

func TestParse_FileNotFound(t *testing.T) {
	t.Parallel()
	dir := t.TempDir() // directory exists but no Basefile inside
	_, err := Parse(dir)
	if !errors.Is(err, ErrFileNotFound) {
		t.Fatalf("expected ErrFileNotFound, got: %v", err)
	}
}

func TestParse_InvalidYAML(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `{unclosed`)
	_, err := Parse(dir)
	if err == nil {
		t.Fatal("expected error for invalid YAML, got nil")
	}
}


func TestParse_SetupDataStringShorthand(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: svc
image: ubuntu:24.04
port: 8080
setup:
  data:
    - db
`)
	bf, err := Parse(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(bf.Setup.Data) != 1 {
		t.Fatalf("Setup.Data: got %d entries, want 1", len(bf.Setup.Data))
	}
	if bf.Setup.Data[0].Name != "db" {
		t.Errorf("Data[0].Name: got %q, want %q", bf.Setup.Data[0].Name, "db")
	}
	if bf.Setup.Data[0].Path != "/data/db" {
		t.Errorf("Data[0].Path: got %q, want %q", bf.Setup.Data[0].Path, "/data/db")
	}
}

func TestParse_SetupDataLongForm(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: svc
image: ubuntu:24.04
port: 8080
setup:
  data:
    - name: uploads
      path: /srv/uploads
`)
	bf, err := Parse(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(bf.Setup.Data) != 1 {
		t.Fatalf("Setup.Data: got %d entries, want 1", len(bf.Setup.Data))
	}
	if bf.Setup.Data[0].Name != "uploads" {
		t.Errorf("Data[0].Name: got %q, want %q", bf.Setup.Data[0].Name, "uploads")
	}
	if bf.Setup.Data[0].Path != "/srv/uploads" {
		t.Errorf("Data[0].Path: got %q, want %q", bf.Setup.Data[0].Path, "/srv/uploads")
	}
}

func TestParse_SetupOIDCDefaults(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: svc
image: ubuntu:24.04
port: 8080
setup:
  auth:
    type: oidc
`)
	bf, err := Parse(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if bf.Setup.Auth.Type != authTypeOIDC {
		t.Errorf("Auth.Type: got %q, want %q", bf.Setup.Auth.Type, authTypeOIDC)
	}
	if bf.Setup.Auth.CallbackPath != "/auth/callback" {
		t.Errorf("CallbackPath: got %q, want %q", bf.Setup.Auth.CallbackPath, "/auth/callback")
	}
	if bf.Setup.Auth.Env.Issuer != "OIDC_ISSUER" {
		t.Errorf("Env.Issuer: got %q, want %q", bf.Setup.Auth.Env.Issuer, "OIDC_ISSUER")
	}
	if bf.Setup.Auth.Env.ClientID != envOIDCClientID {
		t.Errorf("Env.ClientID: got %q", bf.Setup.Auth.Env.ClientID)
	}
	if bf.Setup.Auth.Env.ClientSecret != "OIDC_CLIENT_SECRET" {
		t.Errorf("Env.ClientSecret: got %q", bf.Setup.Auth.Env.ClientSecret)
	}
	if bf.Setup.Auth.Env.CallbackURL != "OIDC_CALLBACK_URL" {
		t.Errorf("Env.CallbackURL: got %q", bf.Setup.Auth.Env.CallbackURL)
	}
	if bf.Setup.BaseURL != envBaseURL {
		t.Errorf("BaseURL: got %q, want %q", bf.Setup.BaseURL, envBaseURL)
	}
}

func TestParse_SetupOIDCPartialOverride(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: svc
image: ubuntu:24.04
port: 8080
setup:
  base_url: MY_URL
  auth:
    type: oidc
    callback_path: /oauth/callback
    env:
      issuer: MY_ISSUER
`)
	bf, err := Parse(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if bf.Setup.BaseURL != "MY_URL" {
		t.Errorf("BaseURL: got %q, want %q", bf.Setup.BaseURL, "MY_URL")
	}
	if bf.Setup.Auth.CallbackPath != "/oauth/callback" {
		t.Errorf("CallbackPath: got %q, want %q", bf.Setup.Auth.CallbackPath, "/oauth/callback")
	}
	if bf.Setup.Auth.Env.Issuer != "MY_ISSUER" {
		t.Errorf("Env.Issuer: got %q, want %q", bf.Setup.Auth.Env.Issuer, "MY_ISSUER")
	}
	// Non-overridden fields should still have defaults.
	if bf.Setup.Auth.Env.ClientID != envOIDCClientID {
		t.Errorf("Env.ClientID: got %q, want default", bf.Setup.Auth.Env.ClientID)
	}
}

func TestParse_NoSetupBlock_BaseURLDefaultApplied(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: svc
image: ubuntu:24.04
port: 8080
`)
	bf, err := Parse(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if bf.Setup.BaseURL != envBaseURL {
		t.Errorf("BaseURL: got %q, want %q", bf.Setup.BaseURL, envBaseURL)
	}
	// Non-OIDC: OIDCEnvNames should be zero-value.
	if bf.Setup.Auth.Env.Issuer != "" {
		t.Errorf("Env.Issuer should be empty for non-OIDC service, got %q", bf.Setup.Auth.Env.Issuer)
	}
}

func TestParse_UnrecognisedTopLevelField_setup_nowValid(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: svc
image: ubuntu:24.04
port: 8080
setup:
  base_url: APP_URL
`)
	_, err := Parse(dir)
	if err != nil {
		t.Errorf("setup: should be a valid top-level field, got error: %v", err)
	}
}

func TestParse_DataEntryNameInvalidFormat(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: svc
image: ubuntu:24.04
port: 8080
setup:
  data:
    - name: ../escape
      path: /data/escape
`)
	_, err := Parse(dir)
	assertValidationError(t, err, "setup.data.name", "format")
}

func TestParse_LogsField(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: myapp
image: ubuntu:24.04
port: 8080
logs:
  - /var/log/app.log
  - /var/log/messages
`)
	bf, err := Parse(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"/var/log/app.log", "/var/log/messages"}
	if len(bf.Logs) != len(want) {
		t.Fatalf("Logs: got %v, want %v", bf.Logs, want)
	}
	for i, v := range want {
		if bf.Logs[i] != v {
			t.Errorf("Logs[%d]: got %q, want %q", i, bf.Logs[i], v)
		}
	}
}

func TestParse_LogsField_Empty(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: myapp
image: ubuntu:24.04
port: 8080
`)
	bf, err := Parse(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(bf.Logs) != 0 {
		t.Errorf("Logs: got %v, want empty", bf.Logs)
	}
}

func TestParse_LogsField_UnknownRejected(t *testing.T) {
	t.Parallel()
	// "logz" is not a valid field — should still be rejected
	dir := makeBasefile(t, `
name: myapp
image: ubuntu:24.04
port: 8080
logz:
  - /var/log/app.log
`)
	_, err := Parse(dir)
	assertValidationError(t, err, "logz", "unrecognised")
}

func TestParse_HealthField(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: myapp
image: ubuntu:24.04
port: 8080
health: /healthz
`)
	bf, err := Parse(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if bf.Health != "/healthz" {
		t.Errorf("Health: got %q, want %q", bf.Health, "/healthz")
	}
}

// --- Strict validation: tasks node shapes ---

func TestParse_TasksListFormRejected(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: myapp
image: ubuntu:24.04
port: 8080
tasks:
  - install
  - start
`)
	_, err := Parse(dir)
	if !errors.Is(err, ErrTasksKind) {
		t.Fatalf("expected ErrTasksKind for list-form tasks, got: %v", err)
	}
}

func TestParse_TaskCommandWrongKind(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		content string
	}{
		{
			name: "mapping value",
			content: `
name: myapp
image: ubuntu:24.04
port: 8080
tasks:
  install:
    cmd: apt install -y myapp
`,
		},
		{
			name: "mapping item in sequence",
			content: `
name: myapp
image: ubuntu:24.04
port: 8080
tasks:
  install:
    - cmd: apt install -y myapp
`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := makeBasefile(t, tc.content)
			_, err := Parse(dir)
			if !errors.Is(err, ErrTaskCommandKind) {
				t.Fatalf("expected ErrTaskCommandKind, got: %v", err)
			}
		})
	}
}

// --- Strict validation: nested unknown fields ---

func TestParse_NestedUnknownFields(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		content string
		field   string
	}{
		{
			name: "setup typo",
			content: `
name: myapp
image: ubuntu:24.04
port: 8080
setup:
  bas_url: APP_URL
`,
			field: "setup.bas_url",
		},
		{
			name: "auth typo",
			content: `
name: myapp
image: ubuntu:24.04
port: 8080
setup:
  auth:
    type: oidc
    callback_pth: /oauth/callback
`,
			field: "setup.auth.callback_pth",
		},
		{
			name: "auth env typo",
			content: `
name: myapp
image: ubuntu:24.04
port: 8080
setup:
  auth:
    type: oidc
    env:
      client_idd: MY_CLIENT_ID
`,
			field: "setup.auth.env.client_idd",
		},
		{
			name: "data entry typo",
			content: `
name: myapp
image: ubuntu:24.04
port: 8080
setup:
  data:
    - name: db
      pth: /data/db
`,
			field: "setup.data.pth",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := makeBasefile(t, tc.content)
			_, err := Parse(dir)
			assertValidationError(t, err, tc.field, "unrecognised")
		})
	}
}

// --- Strict validation: port range ---

func TestParse_PortRange(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		port       string
		constraint string // empty means the port is valid
	}{
		{name: "zero", port: "0", constraint: "required"},
		{name: "negative", port: "-1", constraint: "range"},
		{name: "above max", port: "65536", constraint: "range"},
		{name: "far above max", port: "70000", constraint: "range"},
		{name: "min valid", port: "1", constraint: ""},
		{name: "max valid", port: "65535", constraint: ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := makeBasefile(t, `
name: myapp
image: ubuntu:24.04
port: `+tc.port+`
`)
			_, err := Parse(dir)
			if tc.constraint == "" {
				if err != nil {
					t.Fatalf("expected port %s to be valid, got: %v", tc.port, err)
				}
				return
			}
			assertValidationError(t, err, "port", tc.constraint)
		})
	}
}

// --- Strict validation: duplicates ---

func TestParse_DuplicateDataNames(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: myapp
image: ubuntu:24.04
port: 8080
setup:
  data:
    - name: db
      path: /data/db
    - name: db
      path: /srv/db
`)
	_, err := Parse(dir)
	assertValidationError(t, err, "setup.data.name", "duplicate")
}

func TestParse_DuplicateTaskKeys(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: myapp
image: ubuntu:24.04
port: 8080
tasks:
  install: apt install -y myapp
  install: apt install -y other
`)
	_, err := Parse(dir)
	assertValidationError(t, err, "tasks", "duplicate")
}

// --- Strict validation: version format ---

func TestParse_VersionFormat(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		version string
		valid   bool
	}{
		{name: "leading dash", version: `"-rf"`, valid: false},
		{name: "flag-like", version: `"--upload-pack=evil"`, valid: false},
		{name: "internal space", version: `"v1 .2"`, valid: false},
		{name: "semver tag", version: "v1.2.3", valid: true},
		{name: "plain semver", version: "1.0.0", valid: true},
		{name: "date tag", version: "release-2024.06", valid: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := makeBasefile(t, `
name: myapp
image: ubuntu:24.04
port: 8080
version: `+tc.version+`
`)
			_, err := Parse(dir)
			if tc.valid {
				if err != nil {
					t.Fatalf("expected version %s to be valid, got: %v", tc.version, err)
				}
				return
			}
			assertValidationError(t, err, "version", "format")
		})
	}
}

func TestParse_HealthField_Empty(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: myapp
image: ubuntu:24.04
port: 8080
`)
	bf, err := Parse(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if bf.Health != "" {
		t.Errorf("Health: got %q, want empty", bf.Health)
	}
}
