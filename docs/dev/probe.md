# Probe command

The probe command lets a client ask a server what the lines of some of its files look like: which MapReduce tables, fields and `$variables` they carry. The interactive query completion uses the answers. A second form, the path listing, asks which files and directories under a path prefix the session user may read; the `--files` path completion uses it. The command is part of protocol 5 and needs no capability.

Server code:

- `internal/protocol/probe.go`: wire types, limits and error reasons.
- `internal/handlers/probecommand.go`: the command itself.
- `internal/handlers/probe_targets.go`: resolving the requested paths.
- `internal/handlers/probe_answer.go`: sampling, log format probes, answer size cap.
- `internal/handlers/probe_table.go`: table-targeted probes.
- `internal/handlers/probe_list.go`: path listing. The directory rule is `sessionuser.PathRules` in `internal/sessionuser/beneath.go`; journal units come from `journal.ListUnits` (`internal/io/journal/units.go`) through the per-dserver `journal.UnitCache` (`internal/io/journal/unitcache.go`).
- The sampler is `probe.Sample` (`internal/mapr/probe`, `internal/io/fs/sample.go`). Field extraction per log format is `logformat.Probe` (`internal/mapr/logformat/probe.go`, see [logformat_probes.md](./logformat_probes.md)).

Client code is listed in "Client side" below.

## Request

The client sends

```
probe <base64 of the request JSON>
```

in an ordinary command frame (`protocol <version> base64 <...>`). It is built with `protocol.EncodeProbeCommand`:

```json
{"id": "p1", "files": ["/var/log/app/*.log", "journal:app.service"]}
```

- `id`: 1 to 64 ASCII letters, digits, `.`, `_` or `-`, but not `-` alone (`protocol.ValidProbeID`). The answer echoes it.
- `files`: read targets (path, glob or `journal:` target), each written as the path word of a read command. A path that contains a space or starts with `base64%` is encoded with `protocol.EncodeReadPath`.
- `table` (optional): makes the probe table-targeted, see "Table-targeted probe". It must be 1 to 64 bytes of valid UTF-8 without blanks, control or format characters, `|` (the log field separator), `,`, quotes or backticks (`protocol.ValidProbeTable`). It is compared exactly, and a query's `from` clause names tables in upper case. It is not allowed together with `list`. Older servers ignore it and answer a plain probe.
- `list`: makes the request a path listing, see "Path listing".

## Answer

The server answers every probe command exactly once, with a hidden control frame (a marked control frame, see [wire_framing.md](./wire_framing.md)):

```
.syn probe <id> <base64 of the answer JSON>
```

`protocol.DecodeProbeAnswer` decodes it:

```json
{
  "id": "p1",
  "defaultLogFormat": "default",
  "formats": {
    "default": {
      "tables": {"STATS": {"currentConnections": ["0", "3"]},
                 "ORDERS": {"orderID": ["42"]}},
      "tableVariables": {"STATS": {"$caller": ["stats.go:56"]},
                         "ORDERS": {"$caller": ["orders.go:10"]}},
      "variables": {"$caller": ["stats.go:56", "orders.go:10"], "$hostname": ["web1"]}
    }
  },
  "filesSampled": 1,
  "linesSampled": 500,
  "truncated": false,
  "errors": [{"file": "/var/log/secret.log", "error": "read: no permission to read file"}]
}
```

- `defaultLogFormat` is the server's `MapreduceLogFormat` (`default` when unset): the format of a query that has a table but no `logformat`.
- `formats` has an entry for every registered log format (`logformat.Names`: built-ins, templates and proprietary ones) whose probe found something. It mirrors `logformat.ProbeResult`:
  - `tables` maps each table to its fields, each with up to 5 distinct sample values of at most 64 bytes. For the default format the table is the line's `MAPREDUCE:<TABLE>`; formats without tables use the table `""`.
  - `tableVariables` maps each table to the `$variables` its lines filled, with samples, so that a query `from TABLE` is offered only those. Every table in `tables` has an entry, also in a format with one table. The entry is empty when none of the table's sampled lines filled a variable (for example a table found only by the window scan). It never holds known variables without values. Only a format whose custom probe gives no per-table data leaves `tableVariables` out; its tables then fall back to `variables` (`logformat.ProbeResult.VariablesOf`, on the client `answerTableVariables`). Variables per table are capped like fields, at 256.
  - `variables` is the format-wide view: variables of all sampled lines, plus the format's known variables without values.
  - `note` is an optional text from a custom probe.
  - Formats that parse no line are left out.
- `table` echoes the request's `table` of a table-targeted probe.
- `errors` lists `{file, error}` entries. `file` is the request entry, or the format name for `probe: log format probe failed`, or empty for errors of the whole request. `error` is a fixed reason that names no server-side path or error detail; those stay in the server log. The reasons are the read failure reasons (`read: no file to read`, `read: no permission to read file`, `read: unable to read file`, `read: more files than the server reads`, `read: unable to parse command`) and the `protocol.ProbeError*` reasons: `probe: invalid request`, `probe: another probe is running`, `probe: more files than a probe samples`, `probe: journal targets need capability journal-v1`, `probe: timed out`, `probe: log format probe failed`, and for path listings `probe: path listing disabled` and `probe: unable to list`.

A request that does not decode, or has an invalid id, is answered with id `-` and `probe: invalid request`.

## What the server samples

Each entry of `files` is resolved like the path of a read command, with the same checks:

1. `protocol.DecodeReadPath`, as in `readCommand.parsePath`. A word that does not decode gives `read: unable to parse command`. Blank entries and `-` (stdin in serverless mode) are invalid: a probe never reads stdin.
2. A `journal:` target needs the server's `journal-v1` capability. Any other entry goes through `filepath.Clean` and a single `filepath.Glob` (no retries), capped at `MaxGlobTargets`.
3. Every match must pass the session user's `readfiles` permission check (the one of `ServerHandler.PrepareReadTarget`, symlinks resolved first). Denied matches are not sampled. Non-regular files are skipped silently unless nothing else matched.

At most `protocol.ProbeMaxFiles` (8) files are sampled per request, counted over all entries and glob matches. Extra entries and matches are dropped and reported as `probe: more files than a probe samples`. A file named twice (by a path and a glob, or by a symlink and its target) is sampled once and uses one slot.

`probe.Sample` samples each file:

- an uncompressed file: its last 256 KiB, at most 500 lines;
- a compressed file: its first 500 lines;
- a journal target: `journalctl -n 500`.

A tail sample also returns the file's first line separately. The server puts it in front of the sampled lines so that header formats (csv) see their column names. It does not count towards `linesSampled`.

The tail window is streamed through a 64 KiB buffer (`fs.SampleTail`). Every line of the window, including lines the 500-line limit drops, is also passed to the table scanners of the log formats (`fs.SampleOptions.Observe`, `logformat.ProbeTableScanner`, for parsers that implement `logformat.ProbeTabler`). The default format reads a line's `MAPREDUCE:<TABLE>` without parsing its fields. The answer lists every table found in the window this way, without fields and with an empty `tableVariables` entry if none of its lines was kept. So the table list is as complete as the window allows, and the client can send a table probe for any table it found.

A table name with lower-case letters cannot be selected by a query, because query table names are upper-cased (`mapr.SelectableTable`). Lines of such a table count for the table-less entry `""`, since only a query without a table reads them; the format's `note` names the first such table.

A `ProbeTabler` that panics is recovered and not used for the rest of the probe. Its format is reported as `probe: log format probe failed` and logged at WARN, like a failing log format probe.

### Bounds and timeout

A probe takes no cat or tail limiter slot. Every step is bounded by size: 8 entries, one glob per entry capped at `MaxGlobTargets`, 8 bounded samples. In addition, `probeTimeout` (10 s) stops the sampling, `journalctl` included; files not sampled by then are reported as `probe: timed out`. The glob, the permission checks and the log format probes do not check the timeout.

The answer JSON is at most `protocol.ProbeMaxAnswerBytes` (48 KiB before base64). When it is larger, the server first drops all sample values and notes, then as many tables, fields and variables as needed, keeping the default log format's items longest, and sets `truncated`. In the cut order a table's `tableVariables` follow its fields, so a cut never keeps them without the table, and a kept table of a format with per-table data keeps its entry, possibly empty.

### Logging

A probe can check thousands of paths in every round of every interactive session, so its permission checks (`ServerHandler.probeReadTarget`, `sessionuser.User.ResolveReadTargetQuietly`) log each path at debug level only, as does `Probe: unable to read file`. The result is the same as a read's check, and a read command's own check keeps its info lines. At the default level a probe logs:

- one info line, `Probe answered`, with the counts of its answer;
- for a field probe, one warning `Probe: unable to read entry <entry> <reason> matches <n>` per entry and reason that could not be read (at most 8 entries, each cut to 256 bytes), instead of one line per match.

A path listing logs a directory it cannot open or read (`Probe: unable to list directory`) at debug level, and a permission rule that does not compile at WARN only in the session user's first listing. The permission regexes are compiled once per session user. `BenchmarkProbeList500` in `internal/handlers/probe_logging_test.go` counts the lines a listing of 500 files logs.

## Table-targeted probe

A table that logs rarely is thin or missing in a plain sample (the last 256 KiB or 500 lines of a file). A request with `table` scans a larger window for that table's lines only, and answers that table only (`internal/handlers/probe_table.go`).

- It has the same checks and bounds as a plain probe: path resolution and `readfiles` check as above, at most 8 files, the 10 s `probeTimeout`, one probe per session at a time (including the in-flight token, see "Place in the session"), and no cat slot.
- It scans `probeTableScanBytes` (4 MiB, 16 plain windows) from the end of each uncompressed file, or as much decompressed input from the start of a compressed file (`fs.SampleOptions.ScanBytes`). For a journal target it asks `journalctl` for `probeTableScanLines` (5,000) entries (`fs.SampleOptions.ScanLines`). With at most 8 files that is at most 32 MiB read per probe. The window is streamed, so memory does not grow with it.
- It keeps only the table's lines (`fs.SampleOptions.Keep` = `logformat.ProbeTableScanner.Matcher`), at most 500 lines and 256 KiB of line data per file, as in a plain sample:
  - A line that some format's `ProbeTabler` assigns to a table (for the default format, its `MAPREDUCE:<TABLE>`) is kept if that is the requested table. A line of another table that merely mentions the name is not kept.
  - A line no `ProbeTabler` claims is kept if it contains the table name as a word of its own, not next to an ASCII letter, digit or `_` (`logformat.ProbeTableLineMatcher`). This serves formats that name tables without implementing `ProbeTabler`. Only lines that contain the name are looked at more closely.
  - Table names are compared after cutting them to 64 bytes (`logformat.ProbeMaxNameBytes`), as a probe lists them. The word match also accepts a longer word whose cut form is the name. So the listed name of a long table probes that table; tables that are equal up to the cut are one table to a probe.
  - A panicking `ProbeTabler` is handled as in a plain probe.
- The answer holds the requested table only, per log format (`logformat.ProbeResult.FilterTable`): its fields and its `tableVariables`, and no format-wide `variables`. For a format without per-table data, the table gets the format-wide variables. A format without that table is left out. If no line names the table, the answer has no formats, but the files still count as sampled. `linesSampled` counts the kept lines.

## Place in the session

- A probe has no session generation. It does not replace the running `SESSION` workload, and its answer is never dropped as stale output.
- One probe runs per session at a time. A probe that arrives meanwhile is answered at once with `probe: another probe is running`. The client may send the next probe as soon as an answer arrived.
- At most one probe answer per session may wait to be queued (`ServerHandler.probeInFlight`, `startProbe` in `probecommand.go`). A probe that arrives while the previous answer is not queued yet makes the command input wait at most `probeInFlightWait` (500 ms, well under the client's 2 s reload acknowledgement timeout), then answers busy without sampling. A client that sends probes without reading therefore cannot make dserver hold a goroutine and an answer per probe, and a `SESSION UPDATE` behind a probe is still applied in time.
- Answers can stay unqueued even while the client reads: the session output reads payload before server messages, so during a sustained follow flood the probe answers wait. The client's probes time out meanwhile, and later ones are answered busy as above.
- The busy and invalid-request answers are queued without waiting (`trySendProbeAnswer`). When the server messages are full they are dropped and logged, and the client's probe times out.
- A probe never sends `.syn command failed`, so it changes no exit status.
- A probe never ends the session (`commandShutdownIfWanted` in `internal/handlers/serverhandler.go`): a session whose only command is a probe stays open. If the session's other work finished while a probe ran and left the idle shutdown to it, the probe starts that shutdown after its answer, so the close handshake still comes last.
- Serverless mode works the same way: the in-process server sends the answer frame over the in-process transport.

## Path listing

A request with a non-empty `list` and no `files` asks for the entries of a directory instead of fields:

```json
{"id": "l1", "list": "/var/log/ap"}
```

The server splits the prefix after its last `/` into the directory part (`/var/log/`) and the start of the names (`ap`). A prefix without `/` means dserver's working directory; send `./` to list it. The answer uses the same frame:

```json
{"id": "l1", "dir": "/var/log/", "entries": [{"name": "apache2", "dir": true}, {"name": "app.log"}], "filesSampled": 0, "linesSampled": 0, "truncated": false}
```

`dir` is the directory part as sent. `entries` are base names, sorted, with `dir: true` for directories (including symlinks to directories).

`list` is a plain path, not encoded like a `files` entry. It may be at most 4096 bytes (`protocol.ProbeListMaxPrefixBytes`) of valid UTF-8 without NUL. A request with both `files` and `list`, or with `list` and `table`, or with an invalid `list`, gets `probe: invalid request`. With `Server.PathCompletionDisable: true` every listing is answered with `probe: path listing disabled`; field probes still work.

### What a listing offers

A listing is bounded by the session user's `readfiles` permissions (`probe_list.go`). It never offers a file the user may not read. It may offer the names of some directories beneath which nothing is readable.

Files: a file is offered only when the read permission check of a read command allows it (as `ServerHandler.PrepareReadTarget`, but logging at debug level: symlinks resolved, the OS/ACL check, then the rules, where deny wins). A symlink is offered as what it points to. Dangling and looping symlinks, sockets, FIFOs and devices are never offered.

Directories: a directory is offered unless the rules show that nothing beneath its resolved path is readable (`sessionuser.PathRules.MayReadBeneath`, compiled once per session user). It is hidden when no allow rule can still match a path starting with `<dir>/`, or when a single deny rule already matches `<dir>/` itself.

- A deny rule that matches within `<dir>/` matches every path beneath it.
- A deny rule that matches only at its end, through an assertion about what follows (`$`, `\b`), may deny only some paths beneath, or `<dir>/` alone. It hides the directory only if it also matches all the sample paths `<dir>/x`, `<dir>/x/x`, `<dir>/.x`, `<dir>/y/y/y/y.y`, `<dir>/-` and `<dir>/-/-` (`denySamples`, matched with the regexp of the read check). The last two contain no word character, for rules such as `!^/d/(?s).+\b`.

Each rule's regex runs as an NFA over the directory path (`regexp/syntax`). At the end of the path the next rune is unknown, so assertions are tried once for each kind of next rune: a word rune, another rune, or the end of the text (`endOfPrefix`). Contradictory assertions such as `\b\B` keep no allow rule alive. A newline is not one of the kinds, because no path that contains one is readable. An unanchored allow rule also counts as alive if it may start a match later in the path (`matchesLater`). So `$`, `\z`, `\b$`, `(?m)$` or `\Bfoo`, which permit files in any directory, offer every directory.

Examples:

- `^/var/log/app/` offers `/`, `/var`, `/var/log` and `app`, but not `/var/log/secret`.
- `!^/var/log/private/` and `!^/var/log/secret/.*$` hide `private` and `secret`. A deny rule that matches `<dir>/` and everything beneath it matches every sample and always hides the directory.
- `!^/var/log/[^/]*$` (the files directly in `/var/log`), `!^/var/log/(old/.*)?$` and `!^/x/$` leave `/var/log` and `x` offered. A subdirectory may hold readable files, and hiding the parent would make them unreachable by completion.
- Rules that deny only the first two levels beneath (`!^/d/[^/]*(/[^/]*)?$`, `!^/home/[^/]*/?[^/]*$`) keep `d` offered, because the deepest sample is four levels down. A rule that denies exactly four levels still hides it, since the samples go no deeper.

This is an approximation that errs towards offering, and it reveals directory names. A directory is offered although nothing beneath it is readable when:

- a deny rule denies everything beneath it without matching `<dir>/` itself (`!^/var/log/secret/.+$`; write `.*$` or `!^/var/log/secret/` instead);
- it is denied only by what a deny rule requires after its `/`;
- a deny rule matches `<dir>/` at its end but not all the samples, while it denies everything the allow rules cover;
- only several deny rules together deny it.

`TestMayReadBeneath` pins these as known approximations, for example: `^/var/log/.*\.log$` with `!^/var/log/private/.*\.log$` or with `!^/var/log/private/(.*\.log)?$` offers `private`; `^/srv/app/[^/]+/logs/` with `!^/srv/app/secret/(logs/.*)?$` offers `secret`; `^/data/` with `!^/data/x/[^/]` offers `x`. Such a name is always one that an allow rule covers, and a glob read's `no permission` versus `no file` answers reveal as much. To hide a directory reliably, deny the directory path itself (`!^/var/log/private/`). An unanchored allow rule such as `\.log$` makes every directory listable. As with reads, dserver's own scheduled and continuous jobs are not restricted.

The listed directory itself must pass the same directory rule. A directory that fails it, does not exist, is not a directory or cannot be read is answered as an empty listing without error, so the answer does not tell these cases apart.

Names starting with `.` are offered only when the name prefix starts with `.`. Names that are not valid UTF-8 are never offered. Nothing is listed recursively.

### Prefixes with `..`

The directory part of the prefix is made absolute and cleaned lexically (`filepath.Abs`) before its symlinks are resolved. A `..` therefore removes the component before it, whatever that is: `/a/missing/../b/` and `/a/forbidden/../b/` both list `/a/b/`. Resolving the raw prefix would require every component before a `..` to exist and be a directory, which would leak whether forbidden directories exist.

Cleaning cannot widen the listing: every check runs on the cleaned absolute path with its symlinks resolved, as a read's check does, and `link/..` removes the symlink, not its target. A read also cleans its path lexically (`filepath.Clean` before the glob), so listing and read agree on which file a prefix with `..` names.

### Listing bounds

- At most 100,000 names are read from the directory.
- The permissions of at most 5,000 names that match the prefix are checked. The scan keeps only the first 5,000 matching names in sorted order, the ones the checks can reach, and holds at most 10,000 at a time, so its memory does not grow with the directory.
- At most 500 entries are answered (`protocol.ProbeListMaxEntries`), the first in sorted order. The answer JSON stays within 48 KiB; if needed the last entries are dropped.
- The probe's 10 s timeout applies (`probe: timed out`).

Reaching any bound sets `truncated`, also in an answer without entries. The client treats a listing without `truncated` as complete and narrows it locally, so when the first 5,000 names are all denied and a permitted one sorts after them, `truncated` makes the client fetch a narrower prefix. A scan cut off by the timeout answers `probe: timed out` with `truncated`.

`truncated` can reveal that more than 5,000 names the user cannot see share a prefix, or that a listable directory holds 100,000 names. This is accepted: the time a listing takes reveals the number more precisely (some µs per checked name), and a read's "no permission" versus "no file" answers reveal single names.

### Journal units

A prefix starting with `journal:` lists systemd units instead. `dir` is `journal:`, and the entries are the units reported by `journalctl --field _SYSTEMD_UNIT` (at most 10,000 read) whose names start with the rest of the prefix and whose target `journal:<unit>` the permissions allow. As for journal reads, the rule must match the whole target. When no allow rule of the user can match a target starting with the prefix, the listing is empty and `journalctl` is not run. Listing units needs the `journal-v1` capability (otherwise `probe: journal targets need capability journal-v1`). A failing `journalctl` gives `probe: unable to list`.

Listing the units reads the whole journal: about 2 s of CPU and 560 MB RSS for a 3.4 GB journal with 2,743 units. dserver therefore shares the unit list between all its sessions in a `journal.UnitCache`, created once by `handlers.NewJournalUnitCache` and passed in as `Dependencies.JournalUnits`.

- A successful list is reused for 60 s (`journal.DefaultUnitCacheTTL`); a failed run is not cached.
- Listings that arrive while `journalctl` runs wait for that run. The run belongs to none of them, so no probe's 10 s timeout bounds it: a listing that gives up fails alone, and the run goes on and is cached. On a host whose journal takes longer than 10 s to list, the Tab after a timed-out one is answered from the cache.
- One run at a time. It ends after at most 30 s (`unitFlightTimeout`), or when dserver shuts down (`UnitCache.Close`, called by `Server.stopSharedWork`); a listing through a closed cache fails.
- A panic in the lister becomes the run's error. The waiting listings log it with its stack at WARN and answer `probe: unable to list`.
- The cache holds only the unit names (at most 10,000); every listing filters them by its own session user's permissions.

Serverless mode has no shared cache and runs `journalctl` for every listing.

Otherwise a listing behaves like a field probe: one probe of either kind per session at a time, no limiter slot, no session generation, never a failed command.

## Client side

Only interactive sessions probe: `--interactive-query`, `dtail` on a terminal (where interactive mode is the default), and the JSON control channel (`--control json`, `startJSONControl`). They probe in every mode, since fields are also useful before switching to `--query`.

Code:

- `internal/clients/handlers/probe.go`: `handlers.Prober`, the per-connection request and answer handling.
- `internal/clients/interactive_probe.go`: `interactiveProber`, the background rounds.
- `internal/clients/interactive_catalog.go`: `fieldCatalog`, the merged answers.
- `interactive_probe_table.go`, `interactive_catalog_tables.go`: table probes.
- `interactive_probe_paths.go`, `interactive_catalog_paths.go`, `interactive_complete_paths.go`, `interactive_tty_paths.go`: path completion.

The `dmap` query builder (`clients.QueryBuilderClient`, `dmap` without a query on a terminal) is an interactive session too. Its sessions hold no workload (`builderHoldSpec`, tail mode without files), so it probes the `--files` of the client's arguments (`baseClient.sessionFiles`) instead of the session spec's files. Requests, catalog and completion are the same.

### Receiving answers

`baseHandler.handleHiddenMessage` passes a marked control frame that starts with `protocol.HiddenProbePrefix` to `handleProbeMessage`. That decodes it and queues the answer (4 at most) without blocking the frame reader. An answer that does not decode or does not fit the queue is dropped and logged at debug level. An unmarked frame that looks like an answer is payload.

`handlers.Prober` is implemented by `ClientHandler` and `MaprHandler`. `Probe(ctx, request)` takes the handler's probe slot, waits for the capabilities frame (the session is up), drops answers still queued (late answers to requests given up on), sends the command and waits for the answer with the request's id, skipping answers with other ids. Only one call per handler runs at a time, matching the server's one probe per session: a concurrent call waits for the slot as long as its context allows. Every wait ends with the context or the session.

On-demand requests (a path listing or table probe asked for by Tab) share this slot with the background probe and wait for it instead of cancelling it. Cancelling would free only the client's slot: dserver keeps sampling (up to 10 s) and would answer the new request with `probe: another probe is running`. While Tab waits, the output's writers keep running (their output held, not printed), so the running probe's answer is read at once. Tab's own wait stays bounded at 1 s; the request carries on in the background.

### Background rounds

`interactiveProber` is started by `startInteractiveControl` (or `startJSONControl`) and waited for when the session ends. It runs one round at a time:

- right away at the start (each probe waits for its session to come up);
- on `request()`, after every applied `:reload`, and on `:probe` via `probeNow`;
- `probeInterval` (60 s) after the previous round, while the output is not paused (`interactivePause` tells it).

A round sends the session's current files (as `protocol.EncodeReadPath` path words, stdin left out, at most `ProbeMaxFiles`) to up to three connections, concurrently, bounded by `probeRoundTimeout` (30 s). The connections are read afresh for each round, so reconnected connections are used. Failures are logged at debug level only; the prober prints nothing.

Every interactive session probes right away, including the one-shot ones of `dcat` and `dgrep --interactive-query`. An interactive session is an active `SESSION`, which dserver never shuts down as idle (`claimIdleShutdown` returns false while `sessionCommandState.keepAlive()`). It stays open after its read ended, with or without a probe, until the client ends it (`:quit`, Ctrl+C, end of the control TTY) or the idle session timeout. The probe's `commandShutdownIfWanted` (see "Place in the session") only matters while no `SESSION` is active.

### Which connections

`probeTargets` picks at most three connections. Connections whose session is up (the capabilities frame arrived, `WaitForCapabilities(0)`) come first, then connections still connecting, each group in the client's order. Connections still connecting only fill slots that the connected ones leave free.

A connection whose session ended (it waits for its reconnect, which replaces it) or whose handler cannot probe is never asked. When a connection's `Start` ends without a session (refused dial, failed handshake, a context that ended before a throttle slot was free), its handler is shut down (`ServerConnection.shutdownHandlerWithoutSession`), so it counts as ended. A server that is first in `--servers` but down therefore neither holds up a round (and `:probe`) until the round timeout nor takes the path listings.

A probe to a connection still connecting waits for its session, up to the round timeout, or until its dial fails. A reconnect starts no round of its own: the next round asks the reconnected connection, at the latest the periodic one within 60 s (while the output is not paused).

### Field catalog

`fieldCatalog` keeps each server's latest answer together with the files it was asked about. An answer that only reports `probe: another probe is running` is ignored. `snapshot(files)` (via `interactiveProber.catalogSnapshot`) merges the answers about the session's current files, in any order. After a `:reload` to other files, answers about the old files no longer count, including those of servers not asked again (more than 3 servers, a reconnect, a failed probe). They count again once the session is back on those files.

Per log format the snapshot holds the union of tables, fields and `$variables` with at most 5 distinct sample values each, and the distinct notes. It also holds the default log format that most servers name (on a tie, the one that reached the top count first, going through the servers sorted by name), the source servers, the time of the latest answer, `truncated` and the servers' errors. Tab completion and `:fields` (`fieldsText`, `internal/clients/interactive_fields.go`) read only this cache.

Per-table `$variables`: the catalog keeps them per table (`catalogFormat.TableVariables`). `catalogFormat.variablesOf(table)` returns only what that table's lines filled, and nothing for a table no answer gave variables for. The only fallback is explicit: an answer's format without per-table data (from an older dserver, or a custom probe that sets none) contributes its format-wide `variables` to each of its tables (`answerTableVariables`), and a catalog format with no per-table data at all returns its format-wide variables. Once a `from` table is typed, the query completion offers only the `$variables` and sample values of that table's lines (`queryCandidateSource.variableNames`).

### The `:probe` command

`:probe` (`baseClient.runProbeCommand`) first resumes the output, then `probeNow` requests a round and waits up to `probeNowWait` (5 s) for the first round that started after the request. `probeRounds` counts started and finished rounds and keeps the last round's `probeRoundResult`, so a round already running with the old files does not count. `:probe` reports which servers answered, answered busy (`ProbeErrorBusy`) or failed, or that later answers will still be stored. It returns at once when the prober stops. Busy answers can only come from dserver (another probe of the session was still running there); the client's own probes share the handler's slot and never fail busy.

### Table probes

`interactiveProber.requestTable` (`interactive_probe_table.go`) sends a table-targeted probe of the session's current files to the round's probe targets (at most 3). Two things trigger it:

- Tab inside a `--query` value whose `from` table is typed (`completion.probeTable`, `completeWithTableProbe`). Only the Tab that sends the request waits for it, at most 1 s with the paused output held, and then completes again. A Tab while the request is still on its way, or after the wait ran out, completes from the cache at once and shows the hint `tableProbeMissingHint`.
- `:fields TABLE` (`awaitTableProbe`). The table is taken as the catalog spells it, else in upper case. `:fields` waits at most `tableProbeWait` (2 s), with the paused output held, before it answers.

Table probes share the on-demand request state of the path listings: one request per table on its way, ids `t<n>` from the same counter as the listings' `l<n>`, bounded by the round timeout, and waited for when the prober stops.

No table probe is sent:

- while the catalog holds an answer to a table probe of that table and those files that is younger than `tableProbeMaxAge` (60 s, `fieldCatalog.hasTableProbe`), even one that found nothing, so a table no line names is not probed on every Tab;
- within `tableProbeRetryAfter` (5 s) of a table probe that no server answered (all failed, timed out or answered busy, `markTableProbeFailed`), so a server that answers nothing while it floods follow output is not asked on every Tab;
- for a session that reads only stdin, or for a name that `protocol.ValidProbeTable` rejects.

`requestTable` checks the pending requests before the catalog, under one lock, so a request that has just been answered is never sent twice.

The answers are kept per server and table (`fieldCatalog.storeTable`, at most 64, oldest dropped first). A busy answer is ignored. The plain answer of a server that ignores `table` is kept for the table too. Table answers are merged into the snapshot of the same files: tables, fields, per-table `$variables`, servers and times, and `catalogSnapshot.TableProbes` (table to lines sampled). Their errors are left out, as they repeat those of the plain probes. `:fields TABLE` shows the table's `$variables` (`variablesOf`) under it and a line `table T probed on its own: N lines of it sampled`.

### Path completion

Tab inside a `:reload --files` value completes the base name of the last comma-separated entry (`completeFilesValue`, `internal/clients/interactive_complete_paths.go`) from path listings.

Requests: the `list` value is the entry's directory key followed by the start of the names. The directory key is the part up to the last `/`, or `./` if there is none (an empty `list` is invalid), or `journal:` for a journal target. The name part is empty for a first listing of the directory, `.` when the typed name starts with `.` (hidden names are only listed then), or the typed name to narrow a truncated listing.

Cache: `fieldCatalog` keeps each answer by its request, with the server that gave it (`storeListing`, `findListing` in `interactive_catalog_paths.go`), for 2 minutes and at most 64 listings.

- A listing of the names starting with `q` serves every typed name starting with `q`. An empty `q` does not serve a name starting with `.`.
- A truncated listing is used meanwhile, and a narrower one is requested.
- Busy-only answers are not cached.
- An answer that failed for the moment (`probe: timed out`, `probe: unable to list`) is kept for only 5 s (`pathListingTransientMaxAge`), long enough for a Tab right after it to show the reason. A `timed out` answer arrives only after the server's probe timeout, well after the Tab's 1 s wait. Such an answer counts as truncated, so it never completes a narrower prefix: the server does not set `truncated` when the journal unit listing times out or fails.

Sending: `interactiveProber.listPaths` (`interactive_probe_paths.go`) sends the request (ids `l1`, `l2`, ...) to the first connection the probe rounds would ask: the first one up (see "Which connections"), or, while none is up, the first one still connecting. It sends each prefix once while a request for it is on its way. The request uses the round timeout and is not tied to the Tab that asked, so a late answer is cached for the next Tab.

Prefetching: after every requested round (session start, `:reload`, `:probe`), once it counts as finished, the prober lists the directories of the session's files in the background (`prefetchListings`, called by `run`), so files next to the ones read complete at once. It skips globbed directories, stdin, `journal:` units (listed on Tab only, as they cost a `journalctl` run) and directories whose whole listing is cached and younger than 2 minutes; `:probe` refreshes those too, so a new file shows up. Neither the next round nor `:probe` waits for the prefetch. Periodic rounds list nothing: a listing makes dserver check every file of the directory, which cost noticeable CPU when every session did it every minute.

Waiting (`awaitPathListing`, `waitForListing` in `internal/clients/interactive_tty_paths.go`): when the listing is not cached, Tab sends the request and waits at most `pathListingWait` (1 s) with the paused output held (`interactivePause.holdOutput`; the pause state is kept). The answer can only be read while the output's writers run (see "Answers while the output is paused"). During the wait, the client logger and the serverless direct output write into one ordered in-memory buffer of at most 4 MiB (`outputHold`) instead of blocking; when it is full they block as if paused. Nothing is printed, the edit line stays on screen, and the held text is written first when the output resumes. If no listing arrives in time, or the request fails, a hint says so. A listing answered with an error reason shows the reason as a hint, Go-quoted unless plainly printable (`displayText`), so it cannot write control sequences.

Candidates: directories get a trailing `/`. Names are escaped for the shell quote they are typed in (`escapeForQuote`; the common prefix is taken on the decoded text). Names with a comma, leading or trailing blanks (which `--files` trims), control characters or format characters (such as the bidirectional override U+202E, which could disguise a name on the terminal) are not offered. With several connections, each set of candidates is headed by the server that listed it.

### Answers while the output is paused

`TestProbeAnswerWhileOutputPaused` in `internal/clients/interactive_probe_pause_test.go` covers this. With a remote dserver, payload is framed through the connection handler, and the paused writer blocks the handler's `Write`. An answer queued behind pending payload therefore arrives only after the output resumes. In serverless mode, the in-process server writes payload straight to the gated output, past the handler, so the answer of a probe it is already running arrives while paused. A request sent while paused is not handled before the output runs, though, because the in-process server logs to the paused client output (found by the path completion's serverless integration test).

So the query completion uses what the background rounds stored, and waits for a server only for a table probe (the Tab that sends it, at most 1 s; `:fields TABLE` at most 2 s). The path completion waits at most 1 s. Every such wait holds the paused output (`interactivePause.holdOutput`) so the answer can be read.
