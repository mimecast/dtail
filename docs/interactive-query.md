# Interactive mode

In interactive mode a client keeps its SSH sessions open and reads commands from the terminal, so you can change a running filter or query without reconnecting. This guide covers the essentials; the [reference](./interactive-query-reference.md) has every detail.

![dtail-interactive](images/dtail-interactive.gif "Interactive dtail: reload, query and tail")

## When it is on

| Client | Interactive |
| --- | --- |
| `dtail` | By default on a terminal. `--no-interactive` turns it off. |
| `dmap` without a query | On a terminal it opens the [query builder](#the-dmap-query-builder). |
| `dcat`, `dgrep`, `dmap` with a query | Only with `--interactive-query`. The session then stays open after the workload has finished. |

Pipes, redirections, cron and scripts are never interactive unless you give `--interactive-query` (or `--control json`, see [Control channel for programs and agents](./agent-control.md)). Details: [reference, "Default"](./interactive-query-reference.md#default-on-for-dtail-in-a-terminal).

## Commands

| Command | What it does |
| --- | --- |
| `:reload <flags>` | Changes the workload with the client's flags, e.g. `:reload --grep WARN`. |
| `:query <query>` | `dtail` and `dmap`: runs a MapReduce query on the session. Type the query without shell quoting. `:query` alone shows the running query. |
| `:tail [regex]` | `dtail`: goes back from a query to following lines, optionally with a new regex. |
| `:show` | Prints the current workload, files, regex or query, servers and sessions. |
| `:fields [table]` | Prints the tables, fields and sample values the servers found in the files. |
| `:probe` | Asks the servers for those fields now. |
| `:help` | Prints the commands, with examples for the client's mode. |
| `:quit` | Ends the session. |

If a command is rejected (an unknown flag, a query that does not parse), the running workload goes on unchanged. Details: [reference, "Control commands"](./interactive-query-reference.md#control-commands).

## Keys

| Key | What it does |
| --- | --- |
| Enter on an empty line | Pauses the output, and resumes it on the next empty line. Typing also pauses the output until you enter the line. |
| Tab | Completes commands, flags, remote file paths inside `--files`, and queries. In a query it guides you through `from`, the table, `select`, `where`, `group by`, `order by` and `limit`, with the tables and fields of your logs. |
| Up, Down | Recall earlier lines. |
| Alt-E | Opens the line in your editor (`$VISUAL`, else `$EDITOR`). |

`--edit-mode vi` adds vi keys. Details: [line editing and completion](./interactive-query-reference.md#line-editing-and-completion), [pausing](./interactive-query-reference.md#pausing-the-output), [colors](./interactive-query-reference.md#colors).

## `:reload` flags

| Client | Flags |
| --- | --- |
| all | `--files`, `--plain`, `--quiet`, `--timeout` |
| `dtail` following lines, `dgrep` | also `--grep`/`--regex`, `--before`, `--after`, `--max`, `--invert` |
| `dmap`, `dtail` running a query | also `--query` |
| `dmap` query builder | only `--files` |

Flags you do not give keep their value. Quote values as in a shell; nothing is expanded: `:reload --regex '\d+ ms'`. `--regex ''` clears the regex. Details: [reload flags](./interactive-query-reference.md#reload-flags), [quoting](./interactive-query-reference.md#quoting).

## Examples

Lines starting with `%` are typed at the shell, all other lines into the running client.

Change the filter of a running `dtail`, switch it to a query and back:

```console
% dtail --servers app01 --files /var/log/app.log --grep ERROR
:reload --grep WARN
:query from STATS select count($line) group by $hostname
:tail
```

Replace the query of a `dmap` that stays open:

```console
% dmap --servers app01 --files /var/log/app.log --interactive-query \
    --query 'from STATS select count($line) group by $hostname'
:query from STATS select count($line),avg(latency) group by $hostname
```

More examples, including a query built step by step with Tab: [reference, "Examples"](./interactive-query-reference.md#examples).

## The `dmap` query builder

![dmap-query-builder](images/dmap-query-builder.gif "The dmap query builder")

If you start `dmap` without a query on a terminal, it opens a query builder instead of failing:

```console
% dmap --servers app01 --files /var/log/app.log
No query given: build one and press Enter to run it. Tab guides through the
query, :fields lists the tables and fields found, :help helps, :quit leaves
without running.
query>
```

The line you type is the query. Tab guides you through it, and `:fields` lists what the files hold. Enter runs the query, and `dmap` exits with the result, as with `dmap --query`. `:quit` leaves without running anything. With `--no-interactive`, a missing query stays an error. Details: [reference, "The dmap query builder"](./interactive-query-reference.md#the-dmap-query-builder).

## See also

* [Reference](./interactive-query-reference.md): all rules and limits, and how it works (sessions, acknowledgements, compatibility).
* [Control channel for programs and agents](./agent-control.md): the same features as JSON requests, without a terminal.
* [DTail Query Language](./querylanguage.md) for the query syntax.
