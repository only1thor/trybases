# f-027-webauthn-ui

## Open

### Task 1: Add domain field, embed FS, static file serving, update call sites

- [ ] TEST: add `TestStaticStyleCSS` to `internal/authui/login_test.go`; verify it fails (404 or compile error)
- [ ] IMPL: create `internal/authui/static/style.css` (copy verbatim from `internal/server/static/style.css`)
- [ ] IMPL: create `internal/authui/embed.go` with `//go:embed templates` and `//go:embed static` directives
- [ ] IMPL: create placeholder `internal/authui/templates/login.html` and `internal/authui/templates/register.html`
- [ ] IMPL: update `internal/authui/authui.go` — add `domain` field to `handler`, add `loginTmpl`/`regTmpl` fields, update `New()` to accept `domain string`, parse templates, register `GET /static/` route
- [ ] IMPL: update `internal/authui/helpers_test.go` — pass `"bases.test"` as domain arg to `authui.New()`
- [ ] IMPL: update `internal/server/server.go` — pass `s.cfg.Domain` to `authui.New()`; add `GET /static/` route to authMux
- [ ] TEST: run `TestStaticStyleCSS` — expect PASS
- [ ] TEST: run `go test ./internal/authui/... -v` — all existing tests pass
- [ ] TEST: run `golangci-lint run ./internal/authui/... ./internal/server/...` — no errors
- [ ] IMPL: commit `feat(authui): add domain param, embed FS, static file serving`

### Task 2: Render login.html from GET /login

- [ ] TEST: update `TestGetLogin_RendersChallenge` in `login_test.go` — assert `Content-Type: text/html` and body contains `navigator.credentials.get`; verify it fails
- [ ] IMPL: replace `internal/authui/templates/login.html` with the full HTML+JS template (auto-triggers `navigator.credentials.get` on load, POSTs to `/login`, inline error display)
- [ ] IMPL: update `getLogin` handler in `authui.go` to render `loginTmpl` with `OptionsJSON template.JS` and `AuthRequestID string`; return `text/html`
- [ ] TEST: run `TestGetLogin_RendersChallenge` — expect PASS
- [ ] TEST: run `go test ./internal/authui/... -v` — all tests pass
- [ ] TEST: run `golangci-lint run ./internal/authui/...` — no errors
- [ ] IMPL: commit `feat(authui): render login.html from GET /login`

### Task 3: Render register.html from GET /register

- [ ] TEST: replace `TestGetRegister_RendersForm` in `register_test.go` — assert `200 text/html`, body contains `navigator.credentials.create`, session cookie present; verify it fails
- [ ] IMPL: replace `internal/authui/templates/register.html` with the full HTML+JS template (username/email form, `navigator.credentials.create`, POSTs to `/register`, redirects to `loginURL`, inline error display)
- [ ] IMPL: update `getRegister` handler in `authui.go` to render `regTmpl` with `OptionsJSON template.JS` and `LoginURL string`; return `text/html`
- [ ] TEST: run `TestGetRegister_RendersForm` — expect PASS
- [ ] TEST: run `go test ./internal/authui/... -v` — all tests pass
- [ ] TEST: run `golangci-lint run ./internal/authui/...` — no errors
- [ ] IMPL: commit `feat(authui): render register.html from GET /register`

### Task 4: Make POST /register standalone (no OIDC flow)

- [ ] TEST: replace `TestPostRegister_ValidSubmission` in `register_test.go` — assert no `CompleteLogin` call, redirect to `https://bases.test/auth/login`, user created, credential stored, invite marked used; verify it fails
- [ ] TEST: remove `authRequestID` from `json.Marshal` in `TestPostRegister_DuplicateUsername_Returns409` and `TestPostRegister_InvalidAssertion_Returns400`
- [ ] IMPL: update `postRegister` in `authui.go` — remove `AuthRequestID` from request struct, remove `CompleteLogin` call, redirect to `"https://" + h.domain + "/auth/login"`
- [ ] TEST: run `TestPostRegister_ValidSubmission` — expect PASS
- [ ] TEST: run `go test ./internal/authui/... -v` — all tests pass
- [ ] TEST: run `go test ./... -count=1` — all packages pass
- [ ] TEST: run `golangci-lint run ./internal/authui/... ./internal/server/...` — no errors
- [ ] IMPL: commit `feat(authui): make POST /register standalone, redirect to management login`

## Closed
