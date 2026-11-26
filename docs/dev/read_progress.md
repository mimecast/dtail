# Read progress (`.syn progress`)

`dcat`, `dgrep` and `dmap` can read many gigabytes per server. dserver reports how far a session's reads got, and the client shows bytes, total, percentage, rate and ETA summed over all servers. The user guide is [read progress](../read-progress.md).

Code:

- `internal/protocol/progress.go`: the frame (`EncodeProgress`, `ParseProgress`).
- `internal/handlers/read_progress.go`: counting on the server.
- `internal/handlers/output_progress.go`: the mailbox in the session output.
- `internal/io/fs/progress.go`: the byte counter below the file reader.
- `internal/clients/handlers/progress.go`, `internal/clients/progress.go`, `internal/clients/stats.go`: the client side.

## The frame

```
.syn progress bytes=<n> total=<n> files=<n> filestotal=<n>
```

It is a hidden control message, sent as a marked control frame (`protocol.EscapedControlFraming`, see [wire_framing.md](./wire_framing.md)). The fields are blank-separated `key=value` tokens. The parser ignores unknown keys and treats missing ones as 0, so later servers can add fields.

- `bytes`: bytes the session's file reads have consumed so far. For `.gz` and `.zst` files these are the compressed bytes on disk.
- `total`: summed size of the files the session reads. A file whose read ended counts with the bytes read from it.
- `files`: files whose read ended.
- `filestotal`: files the session reads.

All four describe the session's current generation: every read command of a plain command stream (generation 0), or of the latest `SESSION START`/`UPDATE`.

The frame was added to protocol 5 without a capability and without a version change. An older protocol 5 client ignores it, because `handleHiddenMessage` drops unknown hidden messages. A client talking to an older dserver gets no frame and shows no progress; with `--progress` its final line reads `reporting=0/N`. The final line of a session that read no file (none matched, or none was permitted) reads the same.

## Server side

### What is counted

Only snapshot reads of files: cat and grep mode, which includes `dmap`, since its reads are cat and grep commands feeding the aggregate. Not counted:

- tail mode (`dtail`), which has no end;
- `journal:` targets and stdin, which have no size;
- the scheduler's shared group reads (`readWithGroup`), which count no bytes.

### Registration

`readCommand.readFileIfPermissions` registers each file as soon as the session's permission check for it passed (`trackProgress`), with its size from `os.Stat` of the resolved path. A read command's total is therefore complete at once, also for globs with more files than `MaxConcurrentCats` that wait for a cat slot. Denied and missing files are not counted; their read is reported as a failure as usual.

Every file argument (each entry of a comma-separated `--files`) is a read command of its own, and dserver starts a session's commands one after the other. The session total therefore grows while its commands start, and the percentage can drop when one does: a small file may be read in full (100%) before the command for a large one has registered it.

### Counting

`fs.ReadOptions.Progress` (an `fs.ByteCounter`) is passed to `ReadFile`. In `makeFileReader`, `countedSource` hands the counter the open file (`Opened`) and wraps the descriptor in a `countingReader`. The wrapper sits below bufio and below the gzip or zstd decompressor. A read therefore costs one atomic add per buffer fill, not per line, and compressed files count the bytes on disk. Each reopen starts the file's count over.

### Growing files

A log can be appended to while it is read, and a cat or grep read continues to the end it finds. On every report tick, `fileProgress.refreshSize` re-stats the files being read through their open descriptors, so a file that was rotated away meanwhile is still the one measured. Only open files are stat'ed, which is at most `MaxConcurrentCats` per session. A file read past its last known size counts with the bytes read as its size.

### End of a file

When a file's read ends, however it ended, the bytes read from it become its size (`fileProgress.finish`). At EOF that is the whole file. For a read that ended early (`--max`, cancellation, a read error), the unread rest leaves the total. The final report then shows 100% while `bytes` stays what was actually read: a `--max 1` grep of a 1 GB file ends with what its reader had taken from disk by then, not with 1 GB. Failures are reported by `.syn command failed` as before.

A newer generation starts the tracking over. Read commands of an older generation are not tracked.

### Sending

`readProgress.report` is one goroutine per session, started by a registration. It posts the totals every second (`progressReportInterval`) when they changed. It ends once every registered file's read has ended (`flushAndIdle`), and the next registration starts it again, so a session that stays open after its reads (an interactive one) keeps no ticker. `readCommand.readFiles` posts once more when all files of its command have ended.

Posts go to a one-slot mailbox on the output coordinator (`outputCoordinator.postProgress`), not to the server message queue:

- A post never blocks. It replaces a frame not sent yet, so only the latest numbers wait.
- `outputCoordinator.next` takes the mailbox ahead of payload, at a payload frame boundary (`tryReadProgress`). Payload goes before server messages, so without this a cat that keeps the session output buffer full would hold back every progress frame until its read ended.
- `tryReadQueued` takes the mailbox before `tryFlushOrClose`, and `queuedUnits` counts it, so the final progress always comes before `.syn close connection`.
- The frame carries its generation (`encodeGeneratedMessage`), and a frame of a replaced generation is dropped (`readServerMessage`).
- While a `SESSION` acknowledgement holds back output, or messages deferred for one are waiting (`sessionAckGate.pending`), the frame stays in the mailbox, so it overtakes none of them.

Serverless mode uses the same handler and coordinator. Its payload bypasses the frames, but its control frames do not.

## Client side

- `baseHandler.handleProgressMessage` keeps the session's latest progress. `MaprHandler` passes hidden frames to the same switch. `Progress()` and the `ProgressReporter` interface expose it; the interface is type-asserted rather than added to `Handler`.
- An ok acknowledgement of `SESSION START`/`UPDATE` clears the progress (`resetProgress`, called by `handleSessionAckMessage`). What was reported belongs to the replaced workload, and a new workload that reports nothing (following lines, a journal) would otherwise keep showing the old numbers.
- `baseClient.progressTotals` sums the handlers of all connections and counts the servers that reported (`reporting`).
- `progressMeter` measures the rate over the last 15 s (`progressRateWindow`). It restarts the rate when the bytes shrink, which means a new workload after an interactive reload. A smaller total alone means a read that ended early. ETA is `(total-bytes)/rate`.
- The stats loop measures the progress every second (`progressTick`, `stats.tickProgress`) and shows a change in one of two ways:
  - By default, as fields of the STATS line: `bar`, `progress%`, `progress`, `rate`, `eta`, `files`, `reporting`, `bytes`, `total`. A STATS line has its fields sorted by name (`protocol.EncodeStatsLine`, `DLog.Mapreduce`). They are checked every 3 s (`statsTicks`, `stats.tick`) against what the last STATS line showed, and dropped by `--quiet` and `--plain`. The Ctrl-C statistics include them too.
  - With `--progress` (`Args.Progress`, accepted by all clients, meant for `dcat`, `dgrep` and `dmap`), as a line on stderr every second, whatever the quiet mode (`stats.writeProgress`): `PROGRESS|bar=[######--------------]|progress%=30.0|...`. The fields are in a fixed order with the bar first (one `#` per 5%, `progressReport.bar`), so successive lines show it filling up in place. After the sessions end, `baseClient.Start` writes one final line (`stats.finishProgress`), unless the last line already showed the final numbers (`stats.progressWritten`); that line is then the final one. Interactive sessions and the `dmap` query builder write no PROGRESS lines, because stderr would bypass the paused output and the line editor.
- The JSON control channel gets progress events through `stats.progressSink` instead (see [agent control](../agent-control.md)).
- While no server has reported, the bar is all `?` and `progress%`, `rate` and `eta` are `unknown`.

## Tests

- `internal/protocol/progress_test.go`: encoding and parsing.
- `internal/io/fs/progress_test.go`, `progress_zstd_test.go`: the counted bytes equal the size on disk for plain, gzip and zstd files; follow reads count nothing.
- `internal/handlers/read_progress_test.go`: totals, ended files counted by what was read, generations, a file growing while it is read, the reporting goroutine ending with the reads; the mailbox ahead of queued payload; the final progress before the close handshake for `dcat` and `dgrep` in server and serverless mode.
- `internal/clients/handlers/progress_test.go`: client and MapReduce handler, invalid frames, unmarked look-alikes printed as payload.
- `internal/clients/progress_test.go`: rate window (kept when only the total shrinks), ETA, formatting, STATS fields, PROGRESS lines and the final line (not repeated).
- `integrationtests/progress_test.go`: `dcat`, `dgrep` and `dmap` with `--plain --progress` over a plain and a gzip file, against dserver and serverless. The final line must count every byte. Stdout must hold no PROGRESS line and equal the output of the run without `--progress`.
