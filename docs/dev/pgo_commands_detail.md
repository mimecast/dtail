# PGO: commands run by `dtail-tools pgo`

The exact commands `dtail-tools pgo` (and so `make pgo`, `make pgo-generate`) runs, step by step, with the default flags. Use it to reproduce one step by hand or to debug a failing workload. The overview is in [pgo_implementation.md](pgo_implementation.md); the code is `internal/tools/pgo/pgo.go`. Add `-v` to see each command's output.

Paths below use the defaults `-profiledir pgo-profiles` and `-outdir pgo-build`. `<iterdir>` is `pgo-profiles/iter_<cmd>_<unix-nanoseconds>`, a fresh directory per iteration that is removed afterwards.

## 1. Baseline builds

One per command, in command-list order (default `dcat dgrep dmap dtail dserver`), without build tags:

```bash
go build -o pgo-build/dcat-baseline ./cmd/dcat
go build -o pgo-build/dgrep-baseline ./cmd/dgrep
go build -o pgo-build/dmap-baseline ./cmd/dmap
go build -o pgo-build/dtail-baseline ./cmd/dtail
go build -o pgo-build/dserver-baseline ./cmd/dserver
```

## 2. Test data

`internal/tools/common` (`GenerateLogFile`, `GenerateCSVFile`) writes two files into the profile directory and deletes them at the end:

- `pgo-profiles/test.log`: about `-datasize` lines (default 1,000,000) of `[<timestamp>] <LEVEL> - User <user> performed <action> action (duration: <n>ms, status: <status>)`, with levels INFO, WARN, ERROR and DEBUG.
- `pgo-profiles/test.csv`: about `-datasize`/10 rows with the header `timestamp,user,action,duration,status`.

The generator sizes the files in bytes (100 per log line, 50 per CSV row), so the line counts are approximate.

## 3. Workloads

Each workload runs `-iterations` times (default 3). The CPU profile of iteration `i` is saved as `pgo-profiles/<cmd>.pprof.<i>.pprof`.

### dcat, dgrep, dmap

Serverless runs. The tool then copies `<iterdir>/<cmd>_cpu_*.prof`.

```bash
pgo-build/dcat-baseline -cfg none -plain -profile -profiledir <iterdir> \
  pgo-profiles/test.log

pgo-build/dgrep-baseline -cfg none -plain -profile -profiledir <iterdir> \
  -regex "ERROR|WARN" pgo-profiles/test.log

pgo-build/dmap-baseline -cfg none -plain -profile -profiledir <iterdir> \
  -files pgo-profiles/test.csv -query "select status, count(*) group by status"
```

### dtail (`runDtailWorkload`)

`dtail` follows a file on a server, so the workload sets one up in `<iterdir>/dtailwork` (`<workdir>` below):

1. It generates a throwaway RSA key pair: `<workdir>/id_rsa`, `id_rsa.pub`, and the public key as `<workdir>/cache/pgoprofile.authorized_keys`.
2. It starts `dserver` with `<workdir>` as working directory, so the server finds that key in `./cache`, and waits until the port accepts connections:

   ```bash
   pgo-build/dserver-baseline -cfg none -port 12223
   ```

3. It creates `<workdir>/dtail_follow.log` and appends a line containing `ERROR` every 50 ms until the run ends.
4. It runs the client. `-shutdownAfter 6` ends the session, and the client then writes its CPU profile:

   ```bash
   pgo-build/dtail-baseline -cfg none -plain -trustAllHosts \
     -user pgoprofile -auth-key-path <workdir>/id_rsa \
     -profile -profiledir <iterdir> \
     -servers localhost:12223 -files <workdir>/dtail_follow.log \
     -regex ERROR -shutdownAfter 6
   ```

5. If the client output contains `SSH handshake failed`, `unable to authenticate`, `no supported methods remain` or `Unable to find private SSH key`, the run fails: such a profile would measure handshake retries, not streaming. Otherwise the tool copies `<iterdir>/dtail_cpu_*.prof`.

### dserver (`runDServerWorkload`)

1. Same key setup as for `dtail`, in `<iterdir>/dserverwork`.
2. It starts the server with the pprof endpoint on:

   ```bash
   pgo-build/dserver-baseline -cfg none -pprof localhost:16060 -port 12222
   ```

3. Load clients, with the test files given as absolute paths:

   ```bash
   pgo-build/dcat-baseline -cfg none -plain -trustAllHosts \
     -user pgoprofile -auth-key-path <workdir>/id_rsa \
     -servers localhost:12222 -files <abs>/test.log

   pgo-build/dgrep-baseline -cfg none -plain -trustAllHosts \
     -user pgoprofile -auth-key-path <workdir>/id_rsa \
     -servers localhost:12222 -regex "ERROR|WARN" -files <abs>/test.log

   pgo-build/dmap-baseline -cfg none -plain -trustAllHosts \
     -user pgoprofile -auth-key-path <workdir>/id_rsa \
     -servers localhost:12222 -files <abs>/test.csv \
     -query "select status, count(*) group by status"
   ```

4. The `dcat` client runs once first as an auth probe. If it fails or shows one of the handshake errors listed above, the run stops before the capture.
5. Four goroutines run the three clients in a loop until the capture ends.
6. After 500 ms the tool fetches an 8-second CPU profile, equivalent to:

   ```bash
   curl "http://localhost:16060/debug/pprof/profile?seconds=8" > pgo-profiles/dserver.pprof.<i>.pprof
   ```

7. `verifyDServerProfileRepresentative` runs `go tool pprof -top -nodecount=30` on it. The run fails when handshake work (RSA, ECDSA, Ed25519, big-number math, curve25519, TLS, SHA-256/512, functions named `handshake`) makes up 60% or more of `flat%` in the top 30 functions, or 40% or more with no read or streaming function among them. Symmetric ciphers (AES, ChaCha20) count as streaming work.

## 4. Merge and check

```bash
go tool pprof -proto pgo-profiles/dcat.pprof.0.pprof pgo-profiles/dcat.pprof.1.pprof \
  pgo-profiles/dcat.pprof.2.pprof > pgo-profiles/dcat.pprof
```

Empty iteration profiles are skipped. If only one is left it is renamed instead of merged; if none is left the run fails. The merged profile must then contain at least one sample, counted from `go tool pprof -raw` (`verifyProfileNonEmpty`).

`-profileonly` stops here.

## 5. PGO builds

```bash
go build -pgo pgo-profiles/dcat.pprof -o pgo-build/dcat ./cmd/dcat
go build -pgo pgo-profiles/dgrep.pprof -o pgo-build/dgrep ./cmd/dgrep
go build -pgo pgo-profiles/dmap.pprof -o pgo-build/dmap ./cmd/dmap
go build -pgo pgo-profiles/dtail.pprof -o pgo-build/dtail ./cmd/dtail
go build -pgo pgo-profiles/dserver.pprof -o pgo-build/dserver ./cmd/dserver
```

A command whose profile is missing or empty is skipped with a warning.

## 6. Timing comparison

`comparePerformance` writes `/tmp/pgo_bench.log` (about 10,000 lines) and `/tmp/pgo_bench.csv` (about 1,000 rows), then times one run of the baseline and one of the optimized binary:

```bash
pgo-build/dcat-baseline -cfg none -plain /tmp/pgo_bench.log
pgo-build/dgrep-baseline -cfg none -plain -regex ERROR /tmp/pgo_bench.log
pgo-build/dmap-baseline -cfg none -plain -files /tmp/pgo_bench.csv -query "select count(*)"
```

and the same with `pgo-build/dcat`, `pgo-build/dgrep` and `pgo-build/dmap`. `benchmarkCommand` has no case for `dtail` and `dserver` and returns `unknown benchmark command`, so a run that includes them ends with an error here, after everything else is written.
