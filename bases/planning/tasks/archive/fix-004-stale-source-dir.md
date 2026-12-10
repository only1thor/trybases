# fix-004-stale-source-dir

## Open

## Closed

- [x] T-001 (TEST): Write a unit test `TestParseFromURL_CheckTagFailure_CleansUpDest` in
  `internal/basefile/` that stubs `checkTag` to return an error after the rename step and
  asserts `dest` does not exist on disk after `ParseFromURL` returns. Confirm the test
  fails before the fix is applied.

- [x] T-002 (IMPL): In `internal/basefile/url.go` `ParseFromURL`, add
  `_ = os.RemoveAll(dest)` on the `checkTag` error path before returning. Also read the
  rollback block in `internal/install/install.go` (the `cloned == true` branch) and
  confirm ordering is correct; document findings in the PR description. No code change
  expected in `install.go` unless a bug is found.

- [x] T-003 (VERIFY): Run `go build ./...`, `go vet ./...`, `go test ./...`, and
  `golangci-lint run ./...` on bases-dev. Then simulate a failed install by attempting
  to install a service URL with a non-existent version tag; confirm the source directory
  under `<sourcesDir>/` is absent after the failure; confirm a second install attempt
  proceeds past the `ErrSourceExists` check.
