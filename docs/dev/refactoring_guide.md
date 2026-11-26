# Integration test helpers

How to write integration tests with the helpers in `integrationtests/testhelpers.go`, and which older tests still need moving to them. To run the suite:

```bash
make test-integration
```

This runs `make clean build`, clears the Go test cache and then runs `DTAIL_INTEGRATION_TEST_RUN_MODE=yes go test -v --race -count=1 ./integrationtests` (with the Makefile's `GO_TAGS`). The tests run the binaries from the repository root (`../dcat`, `../dserver`, ...).

## Helpers

All in `integrationtests/testhelpers.go` unless noted:

- `skipIfNotIntegrationTest(t)`: skips the test unless `DTAIL_INTEGRATION_TEST_RUN_MODE` is set.
- `NewTestServer(t)`, then `server.Start(logLevel)` or `server.StartWithConfig(&ServerConfig{ExtraArgs: ..., Env: ...})`: starts `../dserver --cfg none` on a port from `getUniquePortNumber()`, waits until `dtailhealth` reports it healthy (up to 60 s) and stops it when the test ends. `server.Address()` returns `host:port`.
- `NewCommandArgs()`: builds client arguments. Set `Plain`, `NoColor`, `Servers`, `TrustAllHosts`, `Files`, `LogLevel`, `Logger` or `ExtraArgs`, then call `ToSlice()`. `ExtraArgs` go before `--servers` and `--files`.
- `runDualModeTest(t, DualModeTest{Name, ServerlessTest, ServerTest})`: skip check, then runs the two functions as subtests `Serverless` and `ServerMode`.
- `cleanupFiles(t, files...)` and `TestFileSet{...}.Cleanup(t)`: remove files when the test ends. `TestFileSet.Cleanup` removes `OutputFile` and `ExtraFiles`, not the input or expected file.
- `createTestContext(t)`, `createTestContextWithTimeout(t)` (2 minutes), `createTestContextWithLongTimeout(t)` (5 minutes): contexts cancelled when the test ends.
- `runCommand(ctx, t, stdoutFile, cmd, args...)` (`commandutils.go`) runs a client and writes its stdout to `stdoutFile`; `compareFiles(t, a, b)` (`fileutils.go`) compares two files.

## Example

A server-mode `dcat` test with the helpers:

```go
func testDCat1WithServer(t *testing.T, inFile string) {
    outFile := "dcat1.out"
    cleanupFiles(t, outFile)

    server := NewTestServer(t)
    if err := server.Start("error"); err != nil {
        t.Fatal(err)
    }

    args := NewCommandArgs()
    args.Plain = true
    args.NoColor = true
    args.TrustAllHosts = true
    args.Servers = []string{server.Address()}
    args.Files = []string{inFile}

    if _, err := runCommand(server.ctx, t, outFile, "../dcat", args.ToSlice()...); err != nil {
        t.Fatal(err)
    }
    if err := compareFiles(t, outFile, inFile); err != nil {
        t.Error(err)
    }
}
```

The old way to do the same, still found in many files: `getUniquePortNumber()`, `startCommand(ctx, t, "", "../dserver", "--cfg", "none", "--logger", "stdout", "--logLevel", "error", "--bindAddress", "localhost", "--port", ...)`, a `time.Sleep(500 * time.Millisecond)` instead of a readiness check, a hand-written argument list and `defer os.Remove(...)` for each file. The skip check is written out as `if !config.Env("DTAIL_INTEGRATION_TEST_RUN_MODE") { t.Log("Skipping"); return }`.

## Remaining migration

These test files still start `dserver` themselves with `startCommand` or `startCommandWithEnv` (`commandutils.go`):

`authkey_test.go`, `dcat_test.go`, `dgrep_test.go`, `dgrep_literal_info_test.go`, `dgrep_literal_regex_test.go`, `djournal_test.go`, `dserver_test.go`, `dserver_group_test.go`, `dserver_retry_test.go`, `dtail_test.go`, `dtailhealth_test.go`, `progress_test.go`, `runtime_query_compatibility_test.go`, `spaced_path_test.go`.

Move them one test function at a time and run `make test-integration` after each change. Server flags and environment variables go into `ServerConfig.ExtraArgs` and `ServerConfig.Env`. New tests should use the helpers from the start.
