# Early optimization: trace logging and turbo buffering (historical)

A record of one early optimization round, kept for history. The numbers were measured then and are not current; for current figures run `make benchmark` or see `docs/reports/`. "Turbo mode" below is today's only read path (see [turboboost_optimization.md](turboboost_optimization.md)); the "non-turbo mode" it is compared with, and its `DTAIL_TURBOBOOST_DISABLE` switch, no longer exist.

## Changes

### Trace logging (`internal/io/dlog/dlog.go`)

`Trace()` and `Devel()` called `runtime.Caller(1)` on every call, even with trace logging off, at about 497 ns per call. Both now return early when the log level is below theirs:

```go
func (d *DLog) Trace(args ...interface{}) string {
    if d.maxLevel < Trace {
        return ""
    }
    // ...
}
```

On per-line hot paths, callers now also check `TraceEnabled()` first, so the arguments are not even boxed.

### Buffering (`internal/server/handlers/turbo_writer.go`, now `internal/handlers/line_writer.go`)

In serverless mode the turbo writer flushed after every line. The serverless condition was removed, so it flushes only when the buffer is full:

```go
// before
if w.writeBuf.Len() >= w.bufSize || w.serverless {
    return w.flushBuffer()
}

// after
if w.writeBuf.Len() >= w.bufSize {
    return w.flushBuffer()
}
```

## Results at the time

Before, turbo mode was 3 to 6 times slower than non-turbo mode:

- `dcat`, 10 MB: 678 ms turbo, 210 ms non-turbo.
- `dgrep`, 10 MB: 570 ms turbo, 96 ms non-turbo.

After, turbo mode was 2.87 times faster:

- `dcat`, 1M lines: 0.66 s turbo, 1.89 s non-turbo.
- `dcat` with colors: 1.69 s turbo, 2.24 s non-turbo.

The trace-logging overhead was the main cost: DTail spent more time preparing log calls it then dropped than processing data.
