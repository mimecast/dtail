# Profile-Guided Optimization (PGO)

How to build DTail binaries with Go's profile-guided optimization. To profile `dcat`, `dgrep` and `dmap` and build optimized binaries in `pgo-build/`:

```bash
make pgo-commands COMMANDS='dcat dgrep dmap'
```

`make pgo` does the same for all five commands, but its last step fails for `dtail` and `dserver` (see [Known limits](#known-limits)). The exact commands each step runs are in [pgo_commands_detail.md](pgo_commands_detail.md).

Normal builds (`make build`) do not use PGO: there is no `default.pgo` in `cmd/*`.

## What `dtail-tools pgo` does

The code is in `internal/tools/pgo/pgo.go`. For each command it:

1. Builds a plain binary, `pgo-build/<cmd>-baseline`.
2. Generates test data (`test.log`, `test.csv` in the profile directory) and runs a workload with the baseline binary `-iterations` times, collecting a CPU profile each time.
3. Merges the iteration profiles into `pgo-profiles/<cmd>.pprof` with `go tool pprof -proto`.
4. Builds `pgo-build/<cmd>` with `go build -pgo pgo-profiles/<cmd>.pprof`.
5. Times baseline against optimized binary on small data and prints the difference.

The workloads:

- `dcat`, `dgrep`, `dmap`: one serverless run each on the test data, with `-profile`.
- `dtail`: a follow session against a local `dserver`, on a file that grows during the run, bounded by `-shutdownAfter 6`.
- `dserver`: CPU profile fetched from its `--pprof` endpoint for 8 seconds while `dcat`, `dgrep` and `dmap` clients keep it busy.

## Profile checks

Each profile must exist, be non-empty and contain at least one CPU sample (`verifyProfileNonEmpty`); otherwise the run stops with an error. `mergeProfiles` also fails when every iteration profile is empty. These checks exist because a 0-byte `dtail.pprof` and a zero-sample `dserver.pprof` were once produced and committed without anyone noticing.

The two SSH workloads also reject profiles that measure the SSH handshake instead of reading and streaming: `dtail` fails if the client output shows an authentication error, and `dserver` runs one client as an auth probe before the capture and checks the captured profile afterwards (`verifyDServerProfileRepresentative`).

## Make targets

| Target | Runs |
|---|---|
| `make pgo` | `dtail-tools pgo` (all five commands) |
| `make pgo-quick` | `dtail-tools pgo -datasize 100000 -iterations 2` |
| `make pgo-commands COMMANDS='dcat dgrep'` | `dtail-tools pgo dcat dgrep` |
| `make pgo-generate` | `dtail-tools pgo -profileonly` (profiles only) |
| `make build-pgo` | builds `dcat dgrep dmap dtail dserver` into `pgo-build/` from existing `pgo-profiles/*.pprof`, without PGO where a profile is missing |
| `make install-pgo` | `build-pgo`, then copies the binaries to `$GOPATH/bin`; if that fails, with `sudo` to `/usr/local/bin` |
| `make pgo-clean` | removes `pgo-profiles/` and `pgo-build/` |

`make build-pgo` uses the Makefile's `GO_TAGS`; `dtail-tools pgo` builds without build tags.

## `dtail-tools pgo` flags

```
dtail-tools pgo [flags] [commands...]
```

- `-profiledir DIR`: profiles and test data (default `pgo-profiles`).
- `-outdir DIR`: binaries (default `pgo-build`).
- `-datasize N`: lines in `test.log` (default 1000000); `test.csv` gets N/10 rows.
- `-iterations N`: workload runs per command (default 3).
- `-profileonly`: stop after the profiles.
- `-v`, `-verbose`: show build and command output.

Without command arguments it runs `dcat dgrep dmap dtail dserver`, in that order, so the serverless profiles are done before the SSH workloads start.

## Known limits

- The timing step knows only `dcat`, `dgrep` and `dmap`. For `dtail` and `dserver` it fails with `unknown benchmark command`, so `make pgo`, `make pgo-quick` and a plain `dtail-tools pgo` end with an error. The profiles and PGO binaries are written before that.
- Baselines are built only for the commands named. The `dserver` workload runs `dcat-baseline`, `dgrep-baseline` and `dmap-baseline` as load clients, and the `dtail` workload starts `dserver-baseline`. Running `dtail-tools pgo dserver` or `dtail-tools pgo dtail` alone works only if those binaries are already in `pgo-build/` from an earlier run.
- The SSH workloads use fixed ports: 12222 and `localhost:16060` (pprof) for `dserver`, 12223 for `dtail`.

## Results

Measured once on a 100 MB serverless run, PGO on top of the current read path gave about 7-8% for `dgrep`, about 3% for `dcat`, and no change beyond noise for `dmap`. Output was byte-identical to the non-PGO build. Gains depend on how well the workload matches real use.

## Profiles

`pgo-profiles/` and `pgo-build/` are in `.gitignore`. Do not commit profiles: they depend on the workload and the architecture. Regenerate them with `make pgo-generate` after larger changes to hot paths, and keep them in an artifact store if a build pipeline needs them.

If a profile has zero samples, the workload did not exercise the binary: for example the server got no client traffic or the `dtail` session did not authenticate. Run with `-v` to see the client output, fix the cause and regenerate.
