Log Formats
===========

A log format tells DTail how to split a log line into the fields that the [DTail Query Language](./querylanguage.md) works with. You can write your logs in a format DTail knows, or add a parser for your own format (see below). `integrationtests/mapr_testdata.log` is an example file in the `default` format.

## Available log formats

| Name | Lines | Fields |
|------|-------|--------|
| `default` | DTail's own `MAPREDUCE` lines. | Common and default variables, `key=value` fields. |
| `generic` | Any line. | Common variables only. |
| `generickv` | `key1=value1\|key2=value2\|...` | Common variables, `key=value` fields. |
| `csv` | Comma separated, with a header on the first line of each file. | Common variables, one field per column. |
| `mimecast`, `mimecastgeneric` | Mimecast's formats. | Only in builds with the `proprietary` tag. |
| `custom1`, `custom2` | Yours. | Placeholders to register your own parser under. |

### default

The fields of a line are separated by `|`:

```text
INFO|TIME|PID|CALLER|CPUS|GOROUTINES|CGOCALLS|LOADAVG|UPTIME|MAPREDUCE:TABLE|key1=value1|key2=value2|...
INFO|1002-071143|1|stats.go:56|8|13|7|0.21|471h0m21s|MAPREDUCE:STATS|currentConnections=0|lifetimeConnections=1
```

A line is ignored when it does not start with `INFO`, has no `MAPREDUCE:` in its tenth field, or has fewer than 11 fields. A field after the table without a `=` is a parse error.

### generickv

Every line is accepted. Its `|`-separated `key=value` fields become fields; fields without a `=` are skipped.

### csv

* Values are taken as they are, including blanks around them.
* A row may have fewer columns than the header. More columns are a parse error.
* Values and header names containing commas or double quotes use standard CSV quoting (`"a ""b"", c"`).
* A record must fit on one line. Embedded CR or LF is not supported, and exporting such a value fails instead of writing broken rows.
* Query outfiles use the same encoding, so `logformat csv` can read them.

### mimecast, custom1 and custom2

The `mimecast` parsers need the `proprietary` build tag (`DTAIL_USE_PROPRIETARY=yes make build`); their sources are not in this repository. Without the tag they are stubs that fail with `the mimecast logformat is not available in this build of DTail`. `custom1` and `custom2` fail with `custom1 log format is not implemented` (or `custom2 ...`) until you register a parser under that name.

## Selecting a log format

| Query | Log format |
|-------|------------|
| With a `logformat NAME` clause | `NAME` (case sensitive). |
| With `from` (also `from .` and `from *`) | The server's `MapreduceLogFormat`, `default` unless configured. |
| Without `from` | `generic`. |

```console
% dmap --files /var/log/example.log --query 'select service,sum(bytes) group by service logformat generickv'
```

* `MapreduceLogFormat` is set in the `Server` section of `dtail.json`; see [server configuration](./server-configuration.md).
* If dserver cannot create the parser (an unknown name, a stub or a placeholder), it logs an error and falls back to `generic`.
* The client does not know a server's `MapreduceLogFormat`. Its warning about unknown `$`-variables assumes `default`.

## Log format variables

Fields starting with `$` are variables set by DTail. All other fields are barewords taken from the line.

### Common variables

Every built-in format sets these:

| Variable | Value |
|----------|-------|
| `$line` | The whole log line. |
| `$hostname`, `$server` | The server's hostname. |
| `$timezone` | The server's time zone. |
| `$timeoffset` | The offset of `$timezone` in seconds east of UTC. |
| `$empty` | The empty string. |
| `*` | A placeholder, e.g. `count(*)` to count every line in one group. |

### Default log format variables

Only the `default` format sets these, from the fixed fields at the start of the line:

| Variable | Value |
|----------|-------|
| `$time` | The timestamp as written in the line. |
| `$date` | `YYYYMMDD`; only for the timestamp form with a year. |
| `$hour`, `$minute`, `$second` | `HH`, `MM`, `SS`. |
| `$severity`, `$loglevel` | The log level. Always `INFO`, as other lines are ignored. |
| `$pid` | Process ID. |
| `$caller` | The caller of the logger. |
| `$cpus` | Number of CPUs. |
| `$goroutines` | Number of goroutines. |
| `$cgocalls` | Number of cgo calls. |
| `$loadavg` | 1-minute load average. |
| `$uptime` | Uptime. |

The timestamp comes in two forms: `YYYYMMDD-HHMMSS` (e.g. `20211002-071209`), and `MMDD-HHMMSS` (e.g. `1002-071143`), which dserver writes in its own log lines. The second form has no year, so it sets no `$date`.

## Implementing your own log format `Foo`

1. Copy a template into the `logformat` package:

   ```console
   % cp internal/mapr/logformat/generickv.go internal/mapr/logformat/foo.go
   ```

2. Rename `genericKV` to `foo` and `GenericKV` to `Foo` throughout (`fooParser`, `newFooParser`), and write your parsing code in `MakeFieldsInto`:

   ```go
   type fooParser struct {
   	base defaultParser // a named field, never embedded
   }

   func (p *fooParser) MakeFieldsInto(dst map[string]string, maprLine, _ string) error {
   	clear(dst)
   	p.base.addDefaultFields(dst, maprLine) // the common $variables
   	start := 0
   	for {
   		token, next, done := protocol.ScanField(maprLine, start) // next |-field
   		_ = p.base.addKeyValueField(dst, token) // YOUR CODE: fill the fields
   		if done {
   			break
   		}
   		start = next
   	}
   	return nil
   }
   ```

3. Register it in `foo.go`:

   ```go
   func init() {
   	mustRegisterParser("foo", wrapParserFactory(newFooParser))
   }
   ```

4. Recompile. Queries can now use `logformat foo`.

Rules for the parser:

* Fill fields with `p.base.addDefaultFields`, `p.base.addKeyValueField` (for a `key=value` token) or `p.base.addDynamicField` (for a key and a value), not by writing map keys yourself: these helpers fill only the fields the query uses.
* Return `ErrIgnoreFields` for a line your format ignores.
* Keep `defaultParser` in a named field. If you embed it, its `MakeFieldsInto` silently parses every line in DTail's own layout.
* `sourceID` identifies the file a line came from. A parser that keeps state per file (like the csv header) keys it by `sourceID`.
* From outside the package, register a parser with `logformat.RegisterParser("custom1", factory)`. This is the intended way to fill `custom1` and `custom2`.

[Log format parsers and probes](dev/logformat_probes.md) describes the parser interfaces, the full template and registration from other packages.

## Custom probes

DTail samples log lines to find the tables, fields and `$`-variables a format extracts. The Tab completion and `:fields` of [interactive queries](./interactive-query.md) use them.

A format needs no probe of its own: the generic probe parses the sample with your parser, so a newly registered format is discoverable at once. Implement the optional `Prober` interface to name tables, list a fixed schema, hide fields or supply better sample values, and `ProbeTabler` when your format has tables. List only upper-case table names, as a query upper-cases its table name.

`internal/mapr/logformat/custom1.go` holds a commented example. For the types, rules and limits see [log format parsers and probes](dev/logformat_probes.md).
