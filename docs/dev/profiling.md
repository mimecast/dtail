# Profiling DTail

How to get CPU and memory profiles from `dcat`, `dgrep`, `dmap` and `dtail`, and how to read them. Most of the time this is all you need:

```bash
make profile-quick
```

It builds the binaries, generates a 10 MB log and a 10 MB CSV file, runs `dcat`, `dgrep` and `dmap` with profiling on and prints the top functions of each profile.

## Profiling a single run

The client commands (`dcat`, `dgrep`, `dmap`, `dtail`) take these flags (`internal/profiling/flags.go`):

- `-cpuprofile`: CPU profile only.
- `-memprofile`: memory profiles only.
- `-profile`: both.
- `-profiledir DIR`: where to write them (default `profiles`).

```bash
make build
./dcat -profile -plain -cfg none /path/to/file.log
./dgrep -cpuprofile -profiledir profiles -regex "error" /path/to/file.log
./dmap -profile -files data.csv -query "select count(*) logformat csv"
```

`dserver` and `dtailhealth` have none of these flags. They serve the standard Go pprof HTTP endpoints with `--pprof ADDR`; `dserver` also turns on mutex and block profiling then. The clients accept `--pprof` too.

A run writes these files, named `<command>_<type>_<YYYYMMDD_HHMMSS>.prof`:

- `*_cpu_*.prof`: CPU samples for the whole run.
- `*_mem_*.prof`: heap profile written when the command exits, after a GC. `go tool pprof` shows in-use memory by default.
- `*_alloc_*.prof`: the same sampled heap data written as the `allocs` profile, so `go tool pprof` shows all allocations since start (`alloc_space`) by default.

## Reading profiles

```bash
./dtail-tools profile -mode list                       # profiles in ./profiles
./dtail-tools profile -mode analyze profiles/dcat_cpu_20240101_120000.prof
./dtail-tools profile -mode analyze profiles/dcat_cpu_20240101_120000.prof -web
```

`analyze` prints the top 10 functions (`go tool pprof -top`, with `-alloc_space` for `_mem_` and `_alloc_` files). `-web` runs `go tool pprof -http=:8080` instead; it must come after the file name. The make targets wrap the same calls:

```bash
make profile-list
make profile-analyze PROFILE=profiles/dcat_cpu_20240101_120000.prof
make profile-web PROFILE=profiles/dcat_cpu_20240101_120000.prof
```

For anything more, use `go tool pprof` directly:

```bash
go tool pprof profiles/dcat_cpu_*.prof            # interactive: top, list FUNC, peek FUNC
go tool pprof -http=:8080 profiles/dcat_cpu_*.prof # web UI with flame graph
go tool pprof -alloc_space profiles/dcat_alloc_*.prof
go tool pprof -inuse_space profiles/dcat_mem_*.prof
go tool pprof -diff_base=before.prof after.prof    # compare two runs
```

The graph view and `-svg` output need Graphviz.

## Profiling suites

`dtail-tools profile` generates test data in `testdata/`, builds `dcat`, `dgrep` and `dmap` if they are missing, runs them with `-profile` and prints the top 5 functions of the newest CPU and memory profile per command.

| Make target | Command | Workload |
|---|---|---|
| `make profile-quick` | `-mode quick` | 10 MB log and 10 MB CSV, one run of each command |
| `make profile-all` | `-mode full` | 10 MB and 100 MB logs, 50 MB CSV, 100,000-line DTail stats log; several queries |
| `make profile-dmap` | `-mode dmap` | `from STATS` queries on 1,000 and 1,000,000-line DTail stats logs |

Other flags of `dtail-tools profile` (`internal/tools/profile/profile.go`): `-dir` (profile directory, default `profiles`), `-testdata` (default `testdata`), `-runs` (repetitions in `full` mode), `-timeout` (per command, default 30s) and `-commands dcat,dgrep` (which commands the final summary covers). `make profile-clean` removes `profiles/` and `testdata/`; `make profile-help` lists the targets.

## Profiling from Go benchmarks

`benchmarks/profile_runner.go` has `ProfileBenchmark` and `RunProfiledCommand`. They run a binary from the repository root (`../dcat` relative to `benchmarks/`) with `-profile` and write the profiles and the command output to `benchmarks/profiles/`. Build the binaries first with `make build`.

The same file defines `BenchmarkDCatWithProfiling`, `BenchmarkDGrepWithProfiling` and `BenchmarkDMapWithProfiling`, but it is not a `_test.go` file, so `go test -bench=WithProfiling` finds none of them. To profile from a benchmark, call `ProfileBenchmark` from a `_test.go` file in `benchmarks/`:

```go
func BenchmarkMyFeature(b *testing.B) {
    ProfileBenchmark(b, "MyFeature", "dcat", "--plain", "--cfg", "none", "__TESTFILE__")
}
```

For `dcat` and `dgrep`, `__TESTFILE__` is replaced with a generated test file.

## Profiling inside the code

`internal/profiling` can also be used directly:

```go
profiler := profiling.NewProfiler(profiling.Config{
    CPUProfile:  true,
    MemProfile:  true,
    ProfileDir:  "profiles",
    CommandName: "mycommand",
})
defer profiler.Stop() // stops the CPU profile, writes the mem and alloc profiles

profiler.Snapshot("before_processing") // heap profile now
// ... work ...
profiler.Snapshot("after_processing")
profiler.LogMetrics("after_processing") // logs heap, GC and goroutine numbers
```

`NewProfiler` starts the CPU profile right away. `Snapshot` writes `<command>_snapshot_<label>_<timestamp>.prof` and does nothing unless `MemProfile` is set. `profiling.GetMetrics()` returns the numbers behind `LogMetrics` as a `ProfileMetrics` struct.

## A typical optimisation loop

1. Record a baseline: `make benchmark-baseline` (asks for a name).
2. Profile the slow case, for example `./dcat -profile -plain -cfg none big.log`.
3. Find the hot spots: `make profile-analyze PROFILE=profiles/dcat_cpu_<ts>.prof`. Start with functions that have a high `flat%`.
4. Change the code.
5. Compare: `make benchmark-compare BASELINE=benchmarks/baselines/baseline_<ts>_<name>.txt`.

If no profile appears, check that the command exited normally: profiles are written when it stops. A very short run gives a CPU profile with few or no samples, so use a bigger input.

## References

- [Profiling Go programs](https://go.dev/blog/pprof)
- [pprof](https://github.com/google/pprof)
