Examples
========

Working examples for every DTail command. Run a command with `--help` to see all its options.

The animations were recorded against six local demo servers (`web01` to `db01`, listed in `servers.txt`), so they read `logs/app.log` where the commands below use real paths. They are rendered from the scripts in [`tapes/`](tapes/) with `make gifs`.

## Table of contents

* [How to use `dtail`](#how-to-use-dtail)
* [How to use `dcat`](#how-to-use-dcat)
* [How to use `dgrep`](#how-to-use-dgrep)
* [How to use `dmap`](#how-to-use-dmap)
* [Watching the read progress of `dcat`, `dgrep` and `dmap`](#watching-the-read-progress-of-dcat-dgrep-and-dmap)
* [How to use the DTail serverless mode](#how-to-use-the-dtail-serverless-mode)
* [Exit statuses of `dcat` and `dgrep`](#exit-statuses-of-dcat-and-dgrep)
* [More examples](#more-examples)

## How to use `dtail`

### Following logs

To follow the logs of many servers at once and print only the lines that match a regular expression (Go syntax):

```console
% dtail --servers serverlist.txt --grep INFO --files "/var/log/dserver/*.log"
```

![dtail](images/dtail.gif "Tail example")

You can leave out `--files` and give the files as arguments:

```console
% dtail --servers serverlist.txt --grep INFO "/var/log/dserver/*.log"
```

`--servers` takes a file or a comma-separated list. A server list file has one `HOST` or `HOST:PORT` per line:

```text
# web tier
web01.example.org
web02.example.org:2223
```

```console
% dtail --servers server1.example.org,server2.example.org:2223 --grep INFO /var/log/app.log
```

In a file, blank lines and lines starting with `#` are skipped; a `#` after an entry does not start a comment. Whitespace around entries, around the commas and around the file's path is ignored, and so are empty entries and a UTF-8 byte order mark at the start of the file.

If the list names no server, the client fails with `no server to connect to`. That happens with a file of only comment lines, with `--servers ' '`, with a `--discovery` module or a `/regex/` filter that yields no server, and with an empty `--servers ''` together with `--discovery`. `dtailhealth` reports it as `CRITICAL`.

`--files` takes a comma-separated list of files or globs. Blanks around each entry are removed, so a path that contains a comma cannot be read. A path with spaces works when you quote it for the shell, e.g. `--files '/var/log/my app/*.log'`.

### Aggregating logs

To aggregate the lines written from now on, add a MapReduce query. `dtail` prints the result every 5 seconds (the query's default `interval`) when it has changed. For lines written in the past, use `dmap`.

```console
% dtail --servers serverlist.txt \
    --files '/var/log/dserver/*.log' \
    --query 'from STATS select sum($goroutines),sum($cgocalls),last($time),max(lifetimeConnections)'
```

![dtail-map](images/dtail-map.gif "Tail mapreduce example")

You can leave out `--query` too. A query with `group by` and `order by`:

```console
% dtail --servers serverlist.txt \
    --files '/var/log/dserver/*.log' \
    'from STATS select $hostname,max($goroutines),max($cgocalls),$loadavg,lifetimeConnections group by $hostname order by max($cgocalls)'
```

![dtail-map](images/dtail-map2.gif "Tail mapreduce example 2")

A query only works on a log format DTail supports. See the [query language](./querylanguage.md) and the [log formats](./logformats.md).

To write the result to a CSV file, add `outfile` to the query:

```console
% dtail --servers serverlist.txt \
    --files '/var/log/dserver/*.log' \
    --query 'from STATS select ... outfile result.csv'
```

With `outfile result.csv` the file always holds the result so far. With `outfile append result.csv`, `dtail` appends the result once, when it ends or when an interactive reload replaces the query; interim results are not appended. Until then the result is only in memory, so a killed or crashed `dtail` appends nothing. The [query language](./querylanguage.md) describes `outfile` in full.

## How to use `dcat`

To print the full content of files on many servers at once:

```console
% dcat --servers serverlist.txt --files /etc/hostname
```

![dcat](images/dcat.gif "Cat example")

Again, `--files` can be left out:

```console
% dcat --servers serverlist.txt /etc/hostname
```

`--plain` prints the bare lines, without DTail's line prefix, and `--noColor` turns off terminal colors. Both work with `dtail`, `dcat`, `dgrep` and `dmap`.

By default a client prints its diagnostics (`INFO`, `WARN` and `ERROR` lines) to stdout and also writes them to the daily file `~/log/YYYYMMDD.log`. The retrieved content goes to stdout only; `--log-payload` (config: `Client.LogPayload`) writes it to the log file too. `--logger stdout` logs to stdout only, `--logger file` logs everything to the file, content included (in serverless mode the content still goes to stdout), and `--logger none` writes no log. See [Client logs](client-connections.md#client-logs).

## How to use `dgrep`

`dgrep` prints only the lines that match a regular expression. Here the server list is a single server with its port, given on the command line:

```console
% dgrep --servers server1.example.org:2223 \
    --files /etc/passwd \
    --regex nologin
```

![dgrep](images/dgrep.gif "Grep example")

`--grep` is an alias for `--regex`. Context lines and limits work as with `grep` (the animation shows them), which makes `dgrep` handy for searching old application logs:

```console
% dgrep --servers serverlist.txt --before 2 --after 2 --max 10 \
    --grep ERROR '/var/log/app/*.log'
```

## How to use `dmap`

`dmap` runs a MapReduce query over logs written in the past. It prints interim results every 5 seconds (the default `interval`) when they have changed, and the final result once all files are read.

```console
% dmap --servers serverlist.txt \
    --files '/var/log/dserver/*.log' \
    --query 'from STATS select $hostname,max($goroutines),max($cgocalls),$loadavg,lifetimeConnections group by $hostname order by max($cgocalls)'
```

![dmap](images/dmap.gif "DMap example")

Add `outfile result.csv` to the query to write the result to a CSV file.

The query needs a log format DTail supports. This example works out of the box, because DTail understands its own log format. For your own logs, use a format from `internal/mapr/logformat` or add one, see the [log formats](./logformats.md).

### The query builder

If you run `dmap` on a terminal without a query, it opens a query builder instead of failing:

```console
% dmap --servers serverlist.txt --files '/var/log/dserver/*.log'
No query given: build one and press Enter to run it. Tab guides through the query, :fields lists the tables and fields found, :help helps, :quit leaves without running.
query> from STATS select $hostname,max($goroutines) group by $hostname
```

![dmap-query-builder](images/dmap-query-builder.gif "The dmap query builder")

The builder probes the files for their tables and fields. Tab guides you through the query (`from`, the table, `select`, ...), and `:fields` lists what the probe found. Enter runs the query exactly as `--query` would have, and then `dmap` exits (with `--interactive-query` the session stays open). `:quit` leaves without running anything. In a pipe, a script or cron, and with `--no-interactive`, a missing query is still an error.

See [interactive-query.md](interactive-query.md).

## Watching the read progress of `dcat`, `dgrep` and `dmap`

Every `dserver` reports how many bytes of its files it has read, and the client adds up the reports. By default the progress is part of the `STATS` lines, which are printed every 3 seconds while something changes. `--quiet` and `--plain` turn those lines off.

With `--progress`, the client instead writes `PROGRESS` lines to stderr every second, whatever `--quiet` or `--plain` say, so that stdout holds only the data:

```console
% dgrep --servers serverlist.txt --files '/var/log/app/*.log.gz' --regex ERROR \
    --plain --progress > errors.txt
PROGRESS|bar=[######--------------]|progress%=30.0|progress=1.20GiB/4.00GiB|rate=85.30MiB/s|eta=35s|files=3/10|reporting=2/2|bytes=1288490188|total=4294967296
...
PROGRESS|bar=[####################]|progress%=100.0|progress=4.00GiB/4.00GiB|rate=86.10MiB/s|eta=0s|files=10/10|reporting=2/2|bytes=4294967296|total=4294967296
```

`journal:` units, stdin and `dtail` following files report no progress. [read-progress.md](./read-progress.md) explains the fields and what is counted after `--max` or an error.

## How to use the DTail serverless mode

If you leave out the server list, the client reads local files itself: no `dserver`, no SSH, no network. Every command works this way, and `--servers serverless` (in any case, with or without surrounding whitespace) does the same explicitly. Serverless mode logs at level `warn` unless you pass another level, e.g. `--logLevel info`.

![serverless](images/serverless.gif "Serverless mode")

### Serverless MapReduce queries

The `dmap` example from above, run on a local file:

```console
% dmap --files /var/log/dserver/dserver.log \
    --query 'from STATS select $hostname,max($goroutines),max($cgocalls),$loadavg,lifetimeConnections group by $hostname order by max($cgocalls)'
```

The same in the short form, with the query and the file as arguments:

```console
% dmap 'from STATS select $hostname,max($goroutines) group by $hostname' /var/log/dserver/dserver.log
```

And reading from a pipe:

```console
% cat /var/log/dserver/dserver.log | \
    dmap 'from STATS select $hostname,max($goroutines) group by $hostname'
```

### Aggregating CSV files

CSV files are aggregated like logs, with `logformat csv`. The first line of every CSV file must be the header. `dmap` can query CSV files on remote servers too.

```console
% cat example.csv
name,lastname,age,profession
Michael,Jordan,40,Basketball player
Michael,Jackson,100,Singer
Albert,Einstein,200,Physician
% dmap --query 'select lastname,name where age > 40 logformat csv outfile result.csv' example.csv
% cat result.csv
lastname,name
Einstein,Albert
Jackson,Michael
```

### Other serverless commands

```console
% dtail /var/log/dserver/dserver.log
% dtail --logLevel trace /var/log/dserver/dserver.log
% dcat /etc/passwd
% dgrep --regex ERROR --files /var/log/dserver/dserver.log
% dgrep --before 10 --after 10 --max 10 --grep ERROR /var/log/dserver/dserver.log
```

With `--plain`, the output is the file, byte for byte, so `diff` finds no difference here:

```console
% dcat --plain /etc/passwd > /tmp/passwd.copy
% diff /tmp/passwd.copy /etc/passwd
```

### Server warnings and log levels

A server sends warnings to the client, for example about a missing file, a glob that matches more files than the server reads, or a long line it had to split. Which log level filters them depends on the mode:

* `dserver`'s own `--logLevel` does not filter them. A `dserver` at `--logLevel error` or `none` still sends them in full; its level only decides what it writes to its own log.
* In server mode, the client's `--logLevel` does not filter them either. The client prints them as output lines, `SERVER|<host>|WARN|...` by default or the bare `WARN|...` line with `--plain`. So `dcat --plain` output redirected to a file can contain them.
* In serverless mode, the client's `--logLevel` does filter them, because the client reads the files itself and its warnings go through its own logger, which defaults to `warn` there.

## Exit statuses of `dcat` and `dgrep`

`dcat` and `dgrep` exit `0` when every server read what was asked, also when `dgrep` matched no line (unlike `grep`). They exit `1` when a connection or session failed (an unreachable server, a failed SSH handshake, another protocol version, a session cut short by a killed `dserver`) or the client could not start. They exit `2` when a server reported a failed command (a missing, denied or unreadable file, ...) or a flag on the command line was invalid. With several servers, the highest status wins.

```console
% dcat --servers serverlist.txt --files /var/log/missing.log; echo $?
...
2
```

`dtail`, `dmap` and `dtailhealth` have their own statuses. Every case is listed in [exit-statuses.md](./exit-statuses.md).

## More examples

### Journal, gzip, hosts and users

To follow the journal of a systemd unit (on Linux servers with `journalctl` on `PATH` and the capability `journal-v1`):

```console
% dtail --servers serverlist.txt journal:myapp.service
```

To follow a gzip file (`.gz`, `.gzip`), give its path. `dtail` waits at its end and prints the lines of the gzip members appended from then on, so the writer must append whole members:

```console
% dtail --servers serverlist.txt /var/log/app/app.log.gz
```

To skip the question about unknown host keys (use with care):

```console
% dcat --servers serverlist.txt --trustAllHosts /etc/hostname
```

To connect as the SSH user `paul` instead of your local user:

```console
% dtail --servers serverlist.txt --user paul --files '/var/log/dserver/*.log'
```

### Interactive mode

`dtail` on a terminal is interactive by default; `--no-interactive` turns that off. Press Enter on an empty line to pause or resume the output, type `:help` for examples, and change the filter without reconnecting:

```console
% dtail --servers serverlist.txt --files '/var/log/dserver/*.log'
:reload --grep WARN
```

The other clients need `--interactive-query`:

```console
% dgrep --servers serverlist.txt --files '/var/log/dserver/*.log' --grep ERROR --interactive-query
:reload --grep WARN
```

An interactive `dtail` can switch between following lines and a MapReduce query on the same session. Tab completes the query from the tables and fields found in the logs:

```console
% dtail --servers serverlist.txt --files '/var/log/dserver/*.log'
:query <Tab>                       # inserts "from STATS " (the table found)
:query from STATS select <Tab>     # lists the aggregations, fields, $variables
:query from STATS select $hostname,count($line) group by $hostname interval 10
:tail                              # back to following lines
:fields                            # the tables and fields the servers' logs carry
```

The servers send their first results one `interval` after the query started, and the first result table appears about a second after all of them have arrived. Alt-E opens the line in `$VISUAL` or `$EDITOR`, and `--edit-mode vi` adds vi keys. A `dtail` started without `--files` reads nothing and says so; give it files with `:reload --files PATH` (Tab lists the remote paths).

See [interactive-query.md](interactive-query.md) for the guide and [interactive-query-reference.md](interactive-query-reference.md) for every rule.

### Regular expressions

To print all lines that do not match the regex, add `--invert`:

```console
% dgrep --servers serverlist.txt --invert --grep INFO --files '/var/log/dserver/*.log'
```

A regex is matched against the line without its line terminator, for every kind of read (`dtail`, `dcat`, `dgrep`, `dmap`, journal targets).

| Pattern | Selects |
|---|---|
| `--regex 'foo$'` | The lines ending in `foo`. |
| `--regex '^$'` | The empty lines (`dgrep`). A line ending in `\r\n` is not empty. |
| `.` (the default of `dtail` and `dgrep`), `.*`, the empty pattern | Every line, empty lines included. |
| `--invert --grep '.*'` | No line. With `--invert` these patterns are matched like any other regex, as `grep -v` does. |
| `--invert --grep .`, or `--invert` without a regex | Only the empty lines. |

An empty pattern is treated differently depending on where you give it:

| Given as | Result |
|---|---|
| `--grep ''` on the command line | Ignored: the default `.` stays. |
| `dgrep --regex ''` | Rejected (`no regex specified`). |
| `dtail --regex ''`, `:reload --regex ''` (or `--regex=''`) | Used. Inverted, it prints no line, like `.*`. |
| `:reload --grep ''` | Rejected, with a hint to use `--regex ''`. |

A `:reload` keeps an earlier `--invert` (from the command line or a previous reload) unless it gives `--invert=false`. So after `--invert`, a `:reload --regex ''` prints no line. `:show` prints the current `invert=` value.

### `dtail --query` and the line filter

With `--query`, `dtail` reads the lines of the query's table, whatever `--regex` or `--grep` say; for `from .` or no table it reads every line. It ignores `--invert` with a warning, because inverting the table filter would feed the other tables' lines, or only the empty lines, into the aggregation.

An interactive `dtail --query` (the default on a terminal) prints a one-line note instead of the warning. It keeps `--regex`/`--grep`, `--invert`, `--before`, `--after` and `--max` for following lines, which its session can switch to, and sends none of them with the query. In an interactive query session (`dmap` or `dtail --query` with `--interactive-query`), `:reload --invert` is rejected for the same reason, and the current workload keeps running.

See [Reload flags](interactive-query-reference.md#reload-flags) in the interactive mode reference.

### Other client options

An option given on the command line overrides the config file, even when it names the default value (`--port 2222`, `--logLevel info`).

| Option | Effect |
|---|---|
| `--cfg FILE` | Reads another config file (default `~/.config/dtail/dtail.conf`, else `~/.dtail.conf`). |
| `--port N` | SSH port of the servers given without `:PORT` (default `2222`). |
| `--known-hosts-path FILE`, `--trustAllHosts`, `--trustChangedHostKeys` | Control the host key check, see [Host key verification](client-connections.md#host-key-verification). |
| `--auth-key-path FILE` (deprecated alias `--key`), `--no-auth-key`, `--agentKeyIndex N` | Select the SSH keys, see [SSH keys](client-connections.md#ssh-keys). |
| `--cpc N` | How many connections are dialled per CPU core at a time (default `10`); established sessions are not capped. |
| `--hostname-override NAME` | The host name the client uses in its log lines and output. |
| `--quiet` | Turns off the periodic connection `STATS` lines. |
| `--progress` | Writes the read progress to stderr, see [read-progress.md](./read-progress.md). |
| `dtail --shutdownAfter N` | Ends `dtail` after `N` seconds (default `86400`). |
| `--timeout N` (`dtail`, `dmap`) | Asks the servers to stop reading after `N` seconds (`dtail` also ends then). |
| `--interactive-query` (all clients), `--no-interactive` (`dtail`, `dmap`), `--control-tty DEV` (default `/dev/tty`), `--edit-mode emacs\|vi` | Set up the interactive control, see [interactive-query.md](interactive-query.md). |
| `--logger`, `--logDir`, `--logLevel`, `--log-payload` | Choose the client's logging, see [Client logs](client-connections.md#client-logs). |
