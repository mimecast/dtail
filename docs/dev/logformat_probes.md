# Log format parsers and probes

How to write a log format parser for MapReduce queries, how to register it, and how its probe tells the interactive query completion which tables, fields and `$variables` the format extracts. All code is in `internal/mapr/logformat/`. The user guide is [log formats](../logformats.md); the probe command and its wire format are in [probe.md](./probe.md).

## Parser interfaces

`generickv.go` is the smallest complete parser and a good one to read first.

- `Parser`: `MakeFields(maprLine, sourceID string) (map[string]string, error)` allocates a field map and parses the line into it.
- `FieldsIntoParser` (optional): `MakeFieldsInto(dst map[string]string, maprLine, sourceID string) error` fills a map owned by the caller and must clear it first. The MapReduce aggregator prefers it and falls back to `MakeFields`.
- `SourceReleaser` (optional): `ReleaseSource(sourceID string)`, for parsers with per-source state such as the csv header rows. The aggregator calls it after it parsed the last line of a source.
- `WhitespacePreservingParser` (optional): `PreserveWhitespace() bool` returning true. The parser then gets the line as it is, with only its LF or CRLF removed, as `csv` needs. Other parsers get every line with surrounding blanks trimmed.

Arguments:

- `maprLine` is the whole raw log line.
- `sourceID` identifies the file or stream the line came from. Stateful parsers key their per-file state by it; stateless parsers ignore it.

`protocol.ScanField` returns the next `|`-delimited field of a line. The delimiters belong to the protocol package: `|` for log fields and `protocol.CSVDelimiter` (`,`) for CSV fields.

Field names starting with `$` are variables. All other names are bareword fields extracted from the line.

Only parsers inside the `logformat` package receive the query (through the unexported `setQuery`) and can fill just the fields the query uses. A parser registered from outside the package never sees the query and fills all its fields.

## Parser template

Copy `generic.go` or `generickv.go` to `foo.go` and rename:

```go
package logformat

import (
	"errors"

	"github.com/mimecast/dtail/internal/mapr"
	"github.com/mimecast/dtail/internal/protocol"
)

type fooParser struct {
	// Keep the defaultParser in a named field, NOT as an embedded field:
	// embedding it would promote defaultParser.MakeFieldsInto onto
	// fooParser, so the allocation-free path would silently parse every
	// line in DTail's own MAPREDUCE layout instead of yours (see the
	// FieldsIntoParser doc comment in parser.go). With a named field the
	// compiler insists on a MakeFieldsInto of your own.
	base defaultParser
}

func newFooParser(hostname, timeZoneName string, timeZoneOffset int) (*fooParser, error) {
	defaultParser, err := newDefaultParser(hostname, timeZoneName, timeZoneOffset)
	if err != nil {
		return &fooParser{}, err
	}
	return &fooParser{base: *defaultParser}, nil
}

func (p *fooParser) setQuery(query *mapr.Query) {
	// Lets the base parser populate only the fields the query needs.
	p.base.setQuery(query)
}

func (p *fooParser) MakeFields(maprLine, sourceID string) (map[string]string, error) {
	fields := make(map[string]string, p.base.fieldsCapacity)
	if err := p.MakeFieldsInto(fields, maprLine, sourceID); err != nil {
		if errors.Is(err, ErrIgnoreFields) {
			return nil, err
		}
		return fields, err
	}
	return fields, nil
}

func (p *fooParser) MakeFieldsInto(dst map[string]string, maprLine, _ string) error {
	clear(dst)
	p.base.addDefaultFields(dst, maprLine)
	start := 0

	for {
		token, next, done := protocol.ScanField(maprLine, start)
		..
		<YOUR CUSTOM CODE HERE>
		..
		if done {
			break
		}
		start = next
	}

	return nil
}
```

Fill the map through the base parser's helpers instead of writing raw keys: `p.base.addDefaultFields(...)` for the common `$`-variables, and `p.base.addDynamicField(...)` or `p.base.addKeyValueField(...)` for bareword fields, which respect the query's field plan. Return `ErrIgnoreFields` for a line the parser ignores.

## Registration

`NewParser` looks parsers up in a registry of parser factories (`parser.go`); there is no switch statement to extend. `registerBuiltInParsers` registers the built-in formats. A file inside the package registers its format from an `init` function:

```go
func init() {
	mustRegisterParser("foo", wrapParserFactory(newFooParser))
}
```

`logformat.RegisterParser("name", factory)` is exported, so code outside the package can register or replace a parser. This is the intended way to implement `custom1` and `custom2`:

```go
func init() {
	logformat.RegisterParser("custom1", func(hostname, timeZoneName string, timeZoneOffset int) (logformat.Parser, error) {
		return newMyCustom1Parser(hostname, timeZoneName, timeZoneOffset)
	})
}
```

The factory must return a new parser on every call (see "Rules for probe results").

## Probes

A probe looks at a sample of log lines and reports which tables, fields and `$`-variables a log format extracts from them, for example to complete MapReduce queries. A format does not need a probe of its own:

- `logformat.Probe(name, hostname, sample)` builds the format's parser without a query, so it fills all fields, and runs the generic probe.
- The generic probe, `logformat.ProbeWithParser(parser, sample)`, parses every sampled line with `MakeFields`/`MakeFieldsInto`, skips lines that return `ErrIgnoreFields` or an error, and collects field names and a few sample values.
- `logformat.Names()` lists every registered format. `logformat.KnownVariables(name)` lists the `$`-variables a built-in format can fill.

### Types (`probe.go`)

`ProbeSample` holds the sampled lines (`ProbeLine`: `Line` and `SourceID`), with the lines of each source in the source's order. A stateful format reads it the way its parser reads a file: the `csv` probe takes the first line of every source as its header row.

`ProbeResult` holds `Tables` (table name to bareword field to sample values), `Variables` (`$`-variable to sample values) and an optional `Note` shown with the fields. Formats without tables put their fields under the table `logformat.ProbeAnyTable` (the empty name). `Probe` adds the format's `KnownVariables` that the sample did not show, without values, to every non-empty result.

`ProbeResult.TableVariables` (table to `$`-variable to sample values) holds the `$`-variables that each table's lines filled. A query `from TABLE` is offered only those, never `KnownVariables` the lines did not show.

- The generic probe fills it for every table of its result, also when there is only one table.
- When it is not nil, `Probe` gives every table in `Tables` an entry (empty if your `Prober` set none, meaning no variables seen) and drops entries for tables that `Tables` does not list.
- A `Prober` may leave it nil. The format then has no per-table data, and `ProbeResult.VariablesOf(table)` falls back to `Variables`, so results built before the field existed stay valid.
- `ProbeResult.FilterTable(table)` returns the part about one table, which is what a table-targeted probe answers.

`ProbeTabler` is an optional interface, `ProbeLineTable(line string) (table string, ok bool)`. It returns a line's table without parsing its fields, and must be cheap enough to run over every line a probe scans, including lines its sample does not keep. The `default` format implements it.

- A probe adds the tables found this way, without fields, to the result (`ProbeTableScanner`), so the table list covers the whole scanned window.
- A table-targeted probe keeps exactly the lines a `ProbeTabler` assigns to the table (`ProbeTableScanner.Matcher`). Names are compared after cutting them to `ProbeMaxNameBytes`, as they are listed.
- A line that no `ProbeTabler` claims is kept if it contains the table name as a word of its own, or as the first `ProbeMaxNameBytes` bytes of a longer word (the name such a table is listed under). A format that names tables only in its `Prober` therefore still gets table probes, but less precisely. Implement `ProbeTabler` if your format has tables.
- A panic in `ProbeLineTable` is recovered. The format's tabler is not used for the rest of the probe, and the probe reports `probe: log format probe failed` for the format.

`Prober` is an optional interface, `Probe(sample ProbeSample) (ProbeResult, error)`. If the parser your factory returns implements it, `Probe` calls it instead of the generic probe, the same way the aggregator detects `FieldsIntoParser` and `SourceReleaser`. There is no second registry: the format's one registration covers its probe.

### Writing a probe

A custom probe can call `ProbeWithParser(p, sample)` and adjust the result, or replace it entirely: to name tables, list a fixed schema without sampling, hide fields, or supply better sample values. `custom1.go` has this example in a comment:

```go
var _ Prober = (*custom1Parser)(nil)

func (p *custom1Parser) Probe(sample ProbeSample) (ProbeResult, error) {
	result, err := ProbeWithParser(p, sample)
	if err != nil {
		return result, err
	}
	if fields, ok := result.Tables[ProbeAnyTable]; ok {
		delete(fields, "secret")
		delete(result.Tables, ProbeAnyTable)
		result.Tables["ORDERS"] = fields
		result.Note = "custom1: order log, one line per order"
	}
	return result, nil
}
```

What the built-in probes do:

- The `default` probe groups fields by each line's `MAPREDUCE:<TABLE>`, the table of `from TABLE`.
- Query table names are upper-cased, so no query can select a line whose table name has lower-case letters; only a query without a table reads it (`mapr.SelectableTable`). The `default` probe lists such a line's fields under `ProbeAnyTable` and names the table in the `Note`. A probe of your own should also list only tables a query can name.
- The `csv` probe adds the columns of the header rows, even when no data row was sampled.

### Rules for probe results

Empty results: a format whose parser cannot be built (the `custom1` and `custom2` templates, the `mimecast` stubs, unknown names) gives an empty result and no error, and is left out of the answer. So does a format using the generic probe that parses no line of the sample. A format with its own probe decides for itself: the `csv` probe lists the header columns even when no data line parses, and a result with only a `Note` is not empty.

Caps: `Probe` cuts every result, including one your `Prober` built.

| Limit | Value | Constant |
|-------|-------|----------|
| Tables | 64 | `ProbeMaxTables` |
| Fields per table, variables, variables per table | 256 | `ProbeMaxFieldsPerTable` |
| Distinct sample values per field | 5 | `ProbeMaxValuesPerField` |
| Bytes per value, cut at a UTF-8 boundary | 64 | `ProbeMaxValueBytes` |
| Bytes per table, field and variable name | 64 | `ProbeMaxNameBytes` |
| Bytes of note | 256 | `ProbeMaxNoteBytes` |

- Names that are equal after the cut share one entry.
- The generic probe keeps the first tables and values it sees. Of a line's fields that no longer fit, it keeps the first in sorted order, so the same sample always gives the same result.
- Of a `Prober`'s result, the first tables, fields and variables in sorted order are kept.
- `TableVariables` entries are kept only for tables that remain in the capped `Tables`.

Errors: `Probe` returns an error only when a `Prober` returns one or the parser panics during the probe (the panic is recovered).

Fresh parsers: your factory must return a new parser on every call, as the built-in factories do. `Probe` builds a parser for the probe alone and releases the sample's sources on it afterwards (`SourceReleaser`). With a parser shared with a running query, that would release the query's sources.

No embedding: embedding another parser promotes its `Probe` (for example the default format's grouping by table) and its `ProbeLineTable` onto your type. This is the same trap as with `MakeFieldsInto`: keep a reused parser in a named field.

### How the csv probe picks its sources

The `csv` probe only probes sources that look like csv files (`csv_probe.go`):

- The first line must parse as one csv record with at least two columns that are neither empty nor longer than `ProbeMaxNameBytes`. Only those columns are listed; the others, for example after a trailing comma, are left out.
- At least half of the sampled data rows must parse with between two columns and the header's number of columns (the parser accepts rows with fewer columns than the header).
- Once three data rows were sampled, at most half of them may echo the header. A row echoes the header if, in some column whose name contains a letter, its value equals that name apart from the digits of numbers. One or two such rows are not enough evidence.

The echo rule tells a header from a log line. A header row names its columns and so differs from the data, while the first line of a free-text log looks like the others (`request 1 done, ok` before `request 2 done, ok`).

Other sources are left out, and a sample without a csv-like source gives an empty result. So a log of another format, such as dserver's own `|`-separated log, gets no `csv` section in `:fields` and no csv field names in the Tab completion.

The check is a heuristic with known limits:

- A csv file with a single column is never probed (`dmap` still queries it).
- Neither is a csv file without a header row in which most rows repeat a value of the first row; its columns would be named after that row's values.
- A free-text log in which most lines contain a comma, but no more commas than its first line, is still probed as csv if in at least half of its lines every text between the commas differs from the first line's by more than numbers (`user bob logged in, from berlin` before `user alice logged out, from paris`), or if fewer than three lines after the first were sampled.
