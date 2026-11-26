DTail Query Language
====================

The query language runs SQL-like MapReduce queries over log files. You use it with `dmap`, with `dtail --query`, and in the scheduled and continuous jobs of `dserver`. This page is its reference.

```console
% dmap --files /var/log/dserver/dserver.log \
    --query 'from STATS select $hostname,max($goroutines),lifetimeConnections group by $hostname'
```

DTail has to know the format of the log lines to extract fields from them; see [log formats](./logformats.md). The [examples](./examples.md) page has more queries. In an interactive session, `:query <query>` runs a query and Tab completes it; see [interactive queries](./interactive-query.md).

## Syntax

A query is a list of clauses in any order. Only `select` is required.

<!-- internal/mapr/vocabulary_test.go checks the CLAUSE, FLOATOPERATOR,
STRINGOPERATOR, AGGREGATION and FUNCTION lines against the parser. -->

```text
QUERY := CLAUSE1 [CLAUSE2 ...]
CLAUSE := select SELECT1[,SELECT2...]
          | from TABLE
          | where CONDITION1[,CONDITION2...]
          | group [by] FIELD1[,FIELD2...]
          | order [by] ORDERFIELD [desc]
          | rorder [by] ORDERFIELD [asc]
          | set SET1[,SET2...]
          | interval NUMBER
          | limit NUMBER
          | outfile [append] STRING
          | logformat LOGFORMAT
```

where:

```text
TABLE := A table name, e.g. STATS for the lines holding MAPREDUCE:STATS (see
         "Tables and log formats" below)
SELECT := FIELD|AGGREGATION(FIELD)
CONDITION := ARG1 OPERATOR ARG2
ARG := FIELD|FLOAT|STRING
OPERATOR := FLOATOPERATOR|STRINGOPERATOR
FLOATOPERATOR := One of: == != < <= =< > >= =>
STRINGOPERATOR := eq|ne|contains|ncontains|lacks|hasprefix|nhasprefix|hassuffix|nhassuffix
ORDERFIELD := FIELD|AGGREGATION(FIELD)
SET := $VARIABLE = FLOAT|STRING|FIELD|FUNCTION(FIELD)|FUNCTION(FUNCTION(FIELD))...
LOGFORMAT := default|generic|generickv|csv|... (case sensitive)
AGGREGATION := count|sum|min|max|avg|last|len|percentage|percentile
FUNCTION := md5sum|maskdigits
```

and the values are:

```text
NUMBER := A whole number, e.g. 42
FLOAT := A floating point number, e.g. 3.14
STRING := A quoted string, e.g. "foo"
FIELD := BAREWORD|$VARIABLE
BAREWORD := A word without quotes, e.g. foo: a value extracted from the log
            line.
$VARIABLE := A word starting with $, e.g. $foo: a value set by DTail itself
             (e.g. $hostname) or by a set clause.
```

Clause keywords and where operators are case insensitive (`SELECT`, `EQ`). Aggregation and function names must be lower case: `COUNT(foo)` is rejected.

## Clauses

| Clause | Meaning |
|--------|---------|
| `select a,count(b)` | The result columns: fields and aggregations of fields. Each may appear only once. |
| `from TABLE` | Read only the lines of this table (see "Tables and log formats"). |
| `where a > 1, b eq "x"` | Use only lines that satisfy every condition. |
| `group by a,b` | One result row per distinct combination of values. `by` is optional. |
| `order by x [desc]` | Sort by a select field, descending. |
| `rorder by x [asc]` | Sort by a select field, ascending. |
| `set $v = f(a)` | Set a variable on every line that passed `where`. |
| `interval N` | Report results every N seconds (default 5; `0` means 1). |
| `limit N` | Print or write at most N rows. |
| `outfile [append] PATH` | Write the result as CSV to `PATH`. |
| `logformat NAME` | Parse the lines with this [log format](./logformats.md). |

## Aggregations

| Aggregation | Result per group |
|-------------|------------------|
| `count(f)` | Number of lines that have the field. |
| `sum(f)` | Sum of the field's values. |
| `min(f)`, `max(f)` | Smallest and largest value. |
| `avg(f)` | Sum divided by the number of numeric values. |
| `last(f)` | The value received last. A select field without an aggregation is a `last`. |
| `len(f)` | Length of the value received last. |
| `percentage(f)` | The group's share of the field's total over all groups, in percent. |
| `percentile(f)` | Percentile rank (0-100) of the group's sum of the field among those of all groups; equal sums share a rank. |

`count` prints a whole number, `last` the value as received, and the others a number with six decimals. An aggregation only sees lines that have its field. `sum`, `min`, `max`, `avg`, `percentage` and `percentile` also need a finite number: any other value is skipped and logged as an aggregation error. See "Missing fields" below.

## Where conditions

| Operator | Compares | True when |
|----------|----------|-----------|
| `==` `!=` | numbers | equal, not equal |
| `<` `<=` `>` `>=` | numbers | less, less or equal, greater, greater or equal |
| `=<` `=>` | numbers | aliases for `<=` and `>=` |
| `eq` `ne` | strings | equal, not equal |
| `contains` `ncontains` | strings | the left side contains the right side, or does not |
| `lacks` | strings | alias for `ncontains` |
| `hasprefix` `nhasprefix` | strings | the left side starts with the right side, or does not |
| `hassuffix` `nhassuffix` | strings | the left side ends with the right side, or does not |

Separate conditions with commas, blanks or `and`. A line must satisfy all of them; there is no `or`.

Number operators take only barewords: numbers, or fields holding numbers. `where bytes > "3"` is rejected.

String operators take fields, quoted strings and bare numbers, as in `where status eq "ok"` or `where code eq 404`. An unquoted word is a field name, so `status eq ok` compares `status` with the field `ok`.

A condition on a field the line does not have is false, also with the negating operators: `where status ne "ok"` skips lines without `status`. A number comparison with a value that is not a number is false as well.

## Setting variables

`set` gives each line a new `$`-variable, computed from a value, a field or a function of a field:

```console
% dmap --files app.log --query 'select $m,count($line) set $m = maskdigits($line) group by $m'
```

| Function | Result |
|----------|--------|
| `md5sum(f)` | Hex MD5 checksum of the value. |
| `maskdigits(f)` | The value with every digit `0`-`9` replaced by `.`. |

* `set` runs after `where` and before grouping. You can select and group by the variable, but a `where` condition on it is false, as `where` runs first.
* Put blanks around the `=` (`set $a = $b`, not `set $a=$b`). The name must start with `$`.
* Functions nest, and the inner one runs first: `set $h = md5sum(maskdigits($line))`.
* The right side is a number, a quoted string, a field or a function of a field. If the line does not have that field, the field name itself is used as the value.

## Fields and quoting

Barewords are the `key=value` fields of a line (`service`, `bytes`). `$`-variables are set by DTail (`$hostname`, `$line`, ...) or by `set`. Which fields exist depends on the [log format](./logformats.md).

* Outside quotes a comma is the same as a blank: `select a b` means `select a,b`.
* In `select`, `group by`, `order by` and `from`, a quoted word is a field or table name and may contain blanks and commas (`select "foo bar"`).
* In `where` and `set`, a quoted word is a string literal.

### Escaping keywords

Backticks make a word a literal field name:

```console
% dmap --files example.log --query 'select `count($foo)` group by `count($foo)`'
```

This selects the field named `count($foo)` instead of counting `$foo`. In the same way you can use a field named like a clause keyword (`` `from` ``), like `by` (`` `by` ``) or like a number (`` `1` ``).

## Tables and log formats

DTail's own log lines carry a table name, such as `|MAPREDUCE:STATS|`. `from TABLE` reads only the lines of that table. The name is upper-cased, quoted or not (`from stats` reads `STATS`), and matched literally: `from A.B` does not read `|MAPREDUCE:AXB|`.

Without a `logformat` clause, `from` also decides the log format:

| Query | Lines read | Log format |
|-------|------------|------------|
| `from NAME` | The lines of the table `NAME`. | The server's `MapreduceLogFormat`, `default` unless configured. |
| `from *` | Every `MAPREDUCE` line, whatever its table. | As for `from NAME`. |
| `from .` | Every line. | As for `from NAME`. |
| No `from` | Every line. | `generic` |

* A table name with lower-case letters in the log (`|MAPREDUCE:stats|`) matches no `from NAME`. Only `from *`, `from .` and a query without `from` read such lines.
* `logformat csv` without `from` behaves like `from .`.
* The table alone selects the lines: `dmap` has no `--regex`, and `dtail --query` ignores `--regex`, `--grep` and `--invert` (with a warning for `--invert`). Use `where` to narrow down the lines.
* `logformat` names are case sensitive. If dserver has no parser for the name (`logformat CSV`), it logs an error and falls back to `generic`.

### When a field has no value

Two mistakes are common:

1. A `key=value` field written as a `$`-variable. For `...|service=web|bytes=100` write `select service,sum(bytes)`, not `$service`. An unknown `$name` has no value: as a group field it is the empty string, as a select field it adds no row, and in `where` it matches no line. The client warns about it on stderr, e.g. `warning: $service is not a known variable for log format "default"; did you mean bareword service?`.
2. A query without `from`. Its log format is `generic`, which has only the common variables (`$line`, `$hostname`, ...): no `key=value` fields and no `$time`. For DTail's own logs add `from STATS` (or another table); for other logs name the format, e.g. `logformat generickv`.

## Results

Without `group by`, a query groups by its first select field. `select count(*)` is a single group, while `select count($line)` alone gives every distinct line a group of its own.

Rows are sorted by the group key, unless `order` (descending) or `rorder` (ascending) names one of the select fields. `order by x asc` is rejected; use `rorder` instead.

A printed result shows at most 10 rows unless the query has a `limit`, and a warning then gives the total number of rows. An outfile gets all rows unless the query has a `limit`.

Each server sends its aggregates once per `interval`. The client reports about as often (it prints the table or writes the outfile), and once more at the end. It does not print a table that is empty or has not changed.

`outfile PATH` writes the result as CSV, with the select fields as the header, and writes the query to `PATH.query`. The client writes these files; for a server job that is the dserver running the job. `outfile append PATH` appends to the file instead of replacing it.

```console
% dmap --files /var/log/dserver/dserver.log \
    --query 'from STATS select $hour,count($line),avg($goroutines) group by $hour rorder by count($line) limit 5 outfile result.csv'
```

## Details

### Strict parsing

* A query starts with a bare clause keyword. A quoted (`"select"`) or backticked keyword starts no clause, and the query is rejected with `unexpected word "select"`.
* `from`, `order`, `rorder`, `interval`, `limit`, `logformat` and `outfile` take one value. A further word is rejected by name, e.g. `unexpected word "gro" after the value of the 'limit' clause`. Older releases ignored such words.
* `order` and `rorder` take one field, which must also be in `select`. The direction word that matches the clause (`order ... desc`, `rorder ... asc`) changes nothing; the opposite one is rejected.
* In `select` and `group by` every word is a field, so `select count(x) gro` selects a field named `gro`. Only a bare `by` is rejected there (`select count(x) gropu by x`), as it is almost certainly a typo.
* `limit` must not be negative, and `interval` must be a non-negative number. Nothing may follow the `)` of an aggregation (`count(foo)bar`).
* A where or set condition with a missing part is rejected.

### Each select field only once

`select count($line),count($line)` fails with `'select' clause has 'count($line)' more than once`. Every select field is a result column named as written, so two equal fields would share one value. For the same reason you cannot select `` `count($foo)` `` together with `count($foo)`. Different aggregations of one field are fine.

The client rejects such a query before it connects. A job logs the error and writes no outfile. A `:reload` with such a query is rejected, and the running query goes on. Should a client send it anyway, dserver rejects it as well and sends no results:

* On the plain command stream it reports the failed map command (`map: invalid query`), rejects the session's read commands the same way, and closes the session normally.
* With `--interactive-query` it rejects the session (`session request rejected: invalid session spec: ...`).

### Outfile

* Without `append`, the result is written to `PATH.tmp` and renamed to `PATH`. With `append`, a CSV header is written only when the file is new or empty, and `PATH.query` is replaced.
* A relative `PATH` is relative to the client's working directory.
* Only the bare, lower-case word `append` in front of a path turns on append mode. `outfile append` alone, `outfile "append"` and ``outfile `append` `` write a file named `append`; a word after a quoted or backticked `append` is rejected.
* A path starting with `append:` is rejected. To write a file with such a name, use `outfile ./append:result.csv`.

What `append` appends depends on how the query runs:

| Run as | Interim reports | Appended |
|--------|-----------------|----------|
| `dmap`, or `dtail --query` with an outfile | Hold the whole result so far and append nothing. | The final result, once, when the query ends. |
| Scheduled job | None. | The final result, once per run. |
| Continuous job | Each holds one interval's rows. | Every interval's rows, once. |

With `dmap` and `dtail --query`:

* The interim reports only check that `PATH` can be opened for appending (creating an empty file if needed) and log an error every interval if it cannot. They do not write `PATH.query`.
* The query ends when the client exits, or when an interactive `:reload`, `:query` or `:tail` replaces it, even a `:reload` with the same query text. The result so far is appended then, and the new query appends its own result when it ends.
* Until then the result exists only in memory: a SIGKILL, a crash, a forced exit or a failed final write loses all of it. Without `append` every interim report replaces `PATH`, so at most the last interval is lost.

### Interval and report timing

Every dserver sends what it aggregated since its last send once per interval, and the rest when its input ends (for `dmap`, when it has read its files to the end). A query that is stopped or replaced before that sends no rest.

The client reports for the first time half an interval after the query started (also after `:reload` or `:query`), then once per interval, and once at the end. The first report waits for the servers' first aggregates: it comes one second after the last connected server sent them, but no later than half an interval after the first server did. A connected server that sends nothing, because no line matches, therefore delays the first table by up to half an interval, or until about a second after its connection ended. A server that is further behind shows up in the next table. Since every such wait is at most half an interval, `interval 1` reports half a second after the sends.

The later reports come once per interval, each planned from the time the previous one was due, however long that one took. Continuous jobs report every interval, starting half an interval after they start. Scheduled jobs report no interim results and write their outfile once.

Servers and client run on their own clocks, so a result can miss up to about one interval of the servers' latest lines.

### Missing fields

An aggregation only sees the lines of a group that have its field. A line with none of the select fields adds no row. A group field that the line does not have counts as the empty string.

| Aggregation | Shown when no line of the group has the field | Note |
|-------------|-----------------------------------------------|------|
| `count`, `sum`, `min`, `max`, `len` | `0` | |
| `last` | empty | |
| `avg` | `0` | Lines without the field, or with a non-number, do not lower it. |
| `percentage` | `0` | The group adds nothing to the total. |
| `percentile` | `0` | The group takes no part in the ranking. |

For example, with the lines `bytes=10|status=ok`, `status=ok` and `bytes=abc|status=ok` in one group, `avg(bytes)` is `10` and `count(status)` is `3`.

* dserver sends the number of values along with each sum, and the client adds up both before dividing, so `avg` over several servers weighs every value equally.
* `sum`, `avg`, `min`, `max`, `percentage` and `percentile` skip `NaN` and `Inf` and log them as aggregation errors.
* With a mix of positive and negative values, `percentage` can fall outside 0-100.

### Cumulative and non-cumulative results

The client merges the servers' results field by field. When none of the lines behind a result has a field, that field keeps its previous value.

* `dmap`, `dtail --query` with an `outfile`, and scheduled jobs are cumulative: each result merges all servers and all intervals so far.
* `dtail --query` without an `outfile`, and continuous jobs, are not cumulative: each result starts from zero and shows the lines received since the previous one. A group whose lines all lacked a field in that time shows it as if no line had it (e.g. `min` is `0`).

A non-cumulative result does not hold exactly one interval's lines, as lines can arrive one result late:

* A dserver puts the groups of an interrupted send back into its next interval, and lines it is still batching go out with a later send.
* When the client cannot merge a server's result at once, it retries after 10 ms, so that result can join the global result after the report.

### Group keys and special characters

* Several group fields form a tuple: `("x,y", "z")` and `("x", "y,z")` are different groups. Internally, compound keys escape commas and percent signs. The selected values are unchanged, but tied rows may come out in a different order.
* The character `∥` (U+2225) separates the parts of a result on the wire. In group keys and in `last()` and `len()` values (plain select fields included) it is replaced by `||`.

### Interactive sessions

* `:query <query>` takes the query as you type it, without shell quoting. In `dtail` it switches from following lines to the query, and `:tail` switches back. `:reload --query '...'` changes the query as well.
* Tab completes the language together with the tables, fields, `$`-variables and sample values that a background probe found, and offers `from` and the table first. `:fields` lists what the probe found. Queries are shown with syntax highlighting.
* The field catalog lists only tables a query can name. Fields of lines with a lower-case table name appear without a table (under `fields:` in `:fields`), and Tab offers them only while the query names no table.
* The completion reads a partial query with the parser's own tokenizer and clause rules (`AnalyzePartial` in `internal/mapr/complete.go`).

See [interactive queries](./interactive-query.md), and [custom probes](./logformats.md#custom-probes) for how a log format describes its fields.
