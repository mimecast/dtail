# Interactive mode: reference

This is the full set of rules for DTail's interactive mode. Read the short [interactive mode guide](./interactive-query.md) first and come here to look up a detail.

Every DTail client (`dtail`, `dgrep`, `dcat` and `dmap`) accepts `--interactive-query`. The client then keeps its SSH sessions open after the initial workload has finished and reads control commands from the control terminal. You can change a running workload without paying for a new SSH handshake on every change.

In the animation, an interactive `dtail` follows a log on six servers. `:reload` changes the regex of the running session, `:query` switches it to a MapReduce query and `:tail` switches it back to following lines, all without reconnecting:

![dtail-interactive](images/dtail-interactive.gif "Interactive dtail: reload, query and tail")

## Default: on for `dtail` in a terminal

`dtail` is interactive by default. If neither `--interactive-query` nor `--no-interactive` is given, interactive control is on when stdin and stdout are both a terminal and the control TTY (`--control-tty`, default `/dev/tty`) can be opened. A follow never ends by itself, so keeping the session open costs nothing. In every other case `dtail` behaves as it always did: in a pipe (`dtail ... | grep x`), with a redirection (also `< /dev/null`), from cron or CI, over ssh without a TTY and in scripts.

* `--no-interactive` turns interactive control off and wins over `--interactive-query`. Only `dtail` and `dmap` have this flag. `dcat` and `dgrep` are never interactive without `--interactive-query` and reject `--no-interactive` as an unknown flag.
* `--interactive-query` and `--interactive-query=false` are used as given, on a terminal or not.
* `--control json` always makes the session interactive, terminal or not (see [Control channel for programs and agents](./agent-control.md)).

`dcat`, `dgrep` and `dmap` stay one-shot by default: interactive control would keep their session open after the workload finished, so they would no longer exit by themselves. Give them `--interactive-query` to make them interactive. The exception is `dmap` without a query, which opens the query builder on a terminal (next section). The scheduled and continuous MapReduce jobs of `dserver` never run interactively, whatever their arguments say (`NewMaprClient` turns it off for every job mode).

When interactive control starts, the client prints:

```
Interactive query control enabled. Press Enter to pause the output. Type :help
for examples of changing the filter or query on the fly (Tab completes), :quit
to end.
```

Without the line editor (the control TTY is not a terminal) the "(Tab completes)" is left out.

## The `dmap` query builder

![dmap-query-builder](images/dmap-query-builder.gif "The dmap query builder")

Outside a terminal, `dmap --servers app01 --files /var/log/app.log` without a query fails with `no mapreduce query specified`. When stdin and stdout are a terminal and the control TTY can be opened (the same rule as for `dtail`), it opens a query builder instead:

```
No query given: build one and press Enter to run it. Tab guides through the
query, :fields lists the tables and fields found, :help helps, :quit leaves
without running.
query>
```

### Building and running the query

The line you type is the query, without `:query ` in front and without shell quoting (`:query <query>` works too). Tab guides through it as after `:query ` in `dtail` (see [Completing a query](#completing-a-query)), and Up/Down, Alt-E and `--edit-mode vi` work as in `dtail`.

The builder probes the files as an interactive `dtail` does: once at the start, on a Tab after a typed `from TABLE`, for `:fields TABLE` (a table probe) and for path completion. Nothing is read or printed before the query runs.

Enter runs the query as `dmap --query` would: the servers read the files, `dmap` prints the result table (or writes the outfile) and exits with its usual exit status. A query that does not parse is answered with the parse error (`query builder: invalid query: ...`), and the builder stays open.

Every line has the prompt `query> `. The builder shows no typing hint and prints no periodic connection statistics.

### Commands in the builder

Lines starting with `:` are commands:

* `:fields [table]`, `:probe` and `:help` work as in `dtail`.
* `:show` prints the files and `workload=builder`.
* `:reload --files PATH` names or changes the files (Tab lists paths). `--files` is the only flag here.
* `:quit` leaves without running anything.

Without `--files` the builder says `the session reads no files: :reload --files PATH` and does not run a query until files are named.

A command word typed without its colon (`quit`, `exit`, `q`, `help`, `show`, `fields`, `probe`, `reload`, `query`) is answered with the command you probably meant, for example `"quit" is no query: type :quit`, instead of a parse error. An empty line is answered with what to type, as there is no output to pause. `:tail` is rejected, as in `dmap`.

### A query given as an argument

A query given as a positional argument must contain `select ` to be taken as the query (`dmap 'from STATS select ...' FILE`). Otherwise `dmap` takes the argument for a file name and, having no query, opens the builder. If the files then look like a query (they start with `from`, `select`, `where`, ...), the builder says so below its banner: type the query there and name the files with `:reload --files PATH`.

### `--interactive-query` and `--no-interactive`

* `--interactive-query`, given explicitly, keeps the session open after the query ran, as interactive `dmap` always did: `:query <query>` then replaces the query, `:reload` changes it or the files, and `:quit` ends. Up recalls the query you built (as `:query <query>`) and the other lines the builder accepted (not the rejected ones). With `--interactive-query` the builder also opens when stdin and stdout are not a terminal.
* `--no-interactive` never opens the builder and wins over `--interactive-query`. Without a terminal (a pipe, a script, cron) or with `--interactive-query=false`, a missing query stays an error with exit status 1. With a query, `dmap` runs as before.

## Control commands

`:query` exists only in `dtail` and `dmap`, `:tail` only in `dtail`. A rejected command is answered with `interactive query error: ...`, and the running workload goes on unchanged.

### `:reload <flags>`

Applies a new workload on the current sessions. See [Reload flags](#reload-flags) and [Quoting](#quoting).

### `:query [query]`

Runs a MapReduce query. In `dtail` the session switches from following lines to the query, or a running query is replaced. In `dmap` the query is replaced, as with `:reload --query`. The query is the rest of the line as typed, without shell quoting, so `:query from STATS select count($line) where $hostname eq "web1"` needs no outer quotes; only the blanks around it are dropped. A query that does not parse is rejected. On success the client prints `query applied` and the query.

`:query` alone prints the running query, or says that the session follows lines.

### `:tail [regex]`

`dtail` only. `:tail` switches the session from the query back to following lines, with the regex (and `--invert`, context lines and `--max`) it followed before the query. `:tail <regex>` follows the lines matching `<regex>` instead and clears `--invert`; this also works while the session already follows lines. The regex is the rest of the line as typed, without the blanks around it (write `foo[ ]` for a regex that ends in a blank). `:tail` alone is rejected while the session already follows lines. On success the client prints `following lines` and the regex. When the session leaves the query, the query's last result is reported once more, see [Switching between following lines and a query](#switching-between-following-lines-and-a-query).

### `:show`

Prints the current state: `mode`, `workload` (`query` while a query runs, otherwise the mode), `files`, `query`, `regex`, `invert`, `options`, `timeout`, the number of servers (`servers`) and how many of them have an active session (`sessions`, the ones a `:reload` updates).

### `:help`

Prints the commands and examples of changing the workload for the client's mode: the grep filter for `dtail` and `dgrep` (`--grep`, `--regex`, `--before`/`--after`, `--invert`, `--files`), the MapReduce query for `dmap` and for `dtail` while it runs a query, the files for `dcat`, and `:query` and `:tail` examples where the mode has them. Every example is a valid line in that mode. The output stays paused after `:help` (see [Pausing the output](#pausing-the-output)).

### `:fields [table]`

Prints what the background field probe of the servers found (see [Background field probe](#background-field-probe)). For each log format, the server's default format first, it lists the tables with their fields and up to five sample values each, the format's `$variables` and the notes of its probe. It also shows which servers answered, how old the data is, the default log format, the servers' probe errors (for example a file that could not be read) and whether an answer was cut at its size limit. Names and values a server sent are printed in Go quoting where they are not plain printable text. Until a probe has answered, `:fields` says so.

With a table name (any case, as in a query's `from` clause), only that table is printed, with the `$variables` its lines carry. The client first asks the servers to probe that table on its own: a table probe searches up to 4 MiB at the end of each file for the table's lines, so a table that logs rarely gets fields and samples too. The client waits up to 2 seconds for the answer, printing no output meanwhile, and asks again for the same table only after a minute. A line such as `table ORDERS probed on its own: 3 lines of it sampled` tells what was found.

A session that reads no files can never get field data. That is a session started without `--files` or a path, and also a serverless session whose stdin is a terminal. There `:fields` answers `the session reads no files: :reload --files PATH (Tab lists remote paths)` (local paths in serverless mode), and the same line follows the start banner.

The output stays paused after `:fields`, as after `:help`.

### `:probe`

Probes the servers now instead of waiting for the next round. The answer names the servers that answered (`probe answered by srv1, srv2; :fields shows what was found`), were busy with another probe or did not answer. `:probe` waits up to 5 seconds; a probe still running after that is reported as such, and its answers are stored once they arrive. A session that reads only stdin has nothing to probe. One that reads no files at all answers `nothing to probe: the session reads no files: :reload --files PATH`.

### `:quit`

Ends the interactive session.

## Line editing and completion

When the control TTY is a terminal, control lines are edited in a small line editor (golang.org/x/term, no other dependency). The animation shows Tab completing a remote path inside `--files`, `:fields` listing the fields of a table, and Tab guiding through a query after `:query `:

![interactive-completion](images/interactive-completion.gif "Tab completion of paths and queries")

| Key | Effect |
| --- | --- |
| Tab | Completes the word before the cursor (see below). With several candidates it extends their common prefix, and a second Tab lists them. |
| Up, Down | Recall earlier control lines: the last 100, without blank lines and without repeating the latest line. |
| Ctrl-A, Ctrl-E, Ctrl-U, Ctrl-W, Ctrl-K, Left, Right | The usual editing keys. |
| Ctrl-D | On an empty line, ends the input like closing the terminal. |
| Alt-E, Alt-V | Edit the line in an external editor. |
| Enter | Runs the line. On an empty line, pauses or resumes the output. |

Tab always completes, so you cannot type a literal tab into a value; use `\t` in a regex instead.

### What Tab completes

* The command: `:re<Tab>` gives `:reload `, and `:<Tab>` lists the commands of the client (with `:query` in `dtail` and `dmap`, `:tail` in `dtail`).
* After `:query `, the query (see [Completing a query](#completing-a-query)). Candidates are inserted as they are, without shell escaping: `:query from ST<Tab>` gives `:query from STATS `, and a sample value is inserted in the query's own double quotes (`eq "web1" `).
* After `:fields`, the tables the probe found (`:fields st<Tab>` gives `:fields STATS`).
* After `:reload`, the flags of the client's mode. They come from the same definition the `:reload` parser uses, so only accepted flags are offered: `--gr<Tab>` gives `--grep ` in `dtail` and `dgrep`, and nothing in `dmap`. Boolean flags are also offered as `--invert=false`.
* Right after `--grep`, `--regex`, `--query` or `--files` and a blank, the flag's current value, quoted for `:reload`, so you can edit a long query instead of typing it again: `:reload --query <Tab>` inserts `'from STATS select ...'`. In a session that reads no files (none, or only the `-` of serverless mode), `:reload --files <Tab>` has no value to insert and lists the working directory's paths instead, like `--files=<Tab>`. A current value that holds a control or format character (a tab or line break given on the command line, as in `--regex $'a\tb'`) is not inserted, because the edit line cannot show it. Tab says so, and you type the new value.
* Inside a `--query` value (in `dmap` and in `dtail` while it runs a query; in single or double quotes, escaped, or as `--query=...`), the query, as after `:query `.
* Inside a `--files` value, remote file paths (see [Completing file paths](#completing-file-paths)).

### Completing a query

Tab offers the query language: clause keywords, aggregations (`count(`), where operators, `and`, `by`, `append`, set functions, log format names and the select items for `order by`. It also offers what the servers' background field probe found: tables, the fields of the query's table (of every table while none is named), `$variables` and, after a where operator, sample values (`"web1"` after a string operator, bare numbers after a numeric one).

Tab guides you one step at a time, in the order `from` -> table -> `select` -> items -> `where` -> `group by` -> `order by` -> `limit`. When only one next step is possible, Tab inserts it right away. A query begun with Tab (`:query <Tab>`, or an empty `--query` value) always starts with `from`. Tab adds the table too when the servers reported only one table of the log format. Otherwise it inserts `from` and lists the tables in the same Tab, or, while no server has answered the field probe yet, inserts `from` with a hint that a table name follows:

```
:query <Tab>                         -> :query from STATS
:query <Tab>                         -> :query from   (several tables)
  table: ORDERS  STATS
:query from STATS <Tab>              -> :query from STATS select
:query from STATS select <Tab>
  select item
  aggregation: count  sum  min  max  avg  last  len  percentage  percentile
  field:       currentConnections  lifetimeConnections
  variable:    $hostname  $time ...   (those seen in STATS lines)
:query from STATS select count(<Tab>
  field to count
  field:    currentConnections  lifetimeConnections
  variable: $hostname  $time ...
:query from STATS select count(currentConnections) <Tab>
  next: where  group by  order by  limit
  (, adds another item)
```

Inside an aggregation, Tab inserts the `)` after a field without a blank, so that a comma for another item can follow directly. A Tab right after the `)` of a finished item lists the next step with the comma hint, as above, even when only one next clause is possible. This also applies after a set function (`md5sum($x)`), an `order by` item or a where value that ends in `)`. When the item ends the query, Tab inserts the blank, and a comma typed right after that blank (cursor not moved, no other key in between) replaces it, so `count(x)` Tab `,` gives `count(x),`. With text after the cursor (a blank, a comma, more of a word), Tab inserts nothing and only lists. Tab after a typed blank inserts a single next clause directly. A whole session built this way is under [Examples](#examples).

#### Listings

A listing starts with a heading that says what is expected at the cursor: `select item`, `field to count`, `field to filter on`, `operator`, `value for currentConnections`, `to order by` and so on. The heading is left out where a group label already says it (`next:`, `table:`), before the first clause (whose group is `clause:`), and where the next clauses are offered beside other words. The candidates follow in labelled groups, one group per line; `and` and the next clauses share one `next:` line, and the fields of the log come before the `$variables`.

Names are listed bare. The `(` after an aggregation, the `)` after a field inside it, the quotes around a value and the trailing blank are added only when Tab inserts the candidate. A field named like a keyword keeps the backticks it must be written in (`` `from` ``). A group wider than the terminal wraps, with its rows aligned, and is cut after three rows with `... (N more, type to narrow)`. Hints (no field data yet, a comma adds another item, a table probe is running) are on a line of their own.

### Completing file paths

Inside a `--files` value (started, quoted or not, or as `--files=...`), Tab completes remote file paths: the last comma-separated entry is completed from a listing of its directory on the first server that is up. The listing holds only the files the session user may read and the directories beneath which something may be readable (see [probe.md, "Path listing"](./dev/probe.md#path-listing)). Directories get a trailing `/`, so a further Tab descends. A `journal:` prefix completes the systemd units.

Names with a blank or a quote are inserted escaped for the quote they are typed in: `:reload --files /var/log/my<Tab>` gives `/var/log/my\ app.log`, and inside single quotes `'/var/log/my app.log`. Names with a comma, blanks at either end, control characters or invisible format characters (such as a bidirectional override) are not offered: `--files` could not read the former, and the latter could disguise a name. Names starting with `.` are offered once the typed name starts with `.`.

The directories of the files being read are listed in the background with the probe at the start, after a `:reload` and on `:probe`, so their siblings (rotated logs) complete at once. For another directory, Tab asks the server and waits up to one second; if the listing does not come in time, a hint says so, and the next Tab uses it once it has arrived. Listings are cached for two minutes, one that timed out or failed for five seconds. The units of a `journal:` target are listed only when Tab asks for them. With several servers, a listing is headed with the server it comes from, as it is that one server's view. `Server.PathCompletionDisable` on the server turns path listing off, and a hint line says so.

While Tab waits for a listing or a table probe, the client goes on reading the output but does not print it. It keeps up to 4 MiB in memory and prints it, complete and in order, once the output resumes. Beyond that it stops reading, as while paused, and Tab says that the held output is full and that you must let the output run first (enter the line, or an empty one).

### External editor

Alt-E (or Alt-V, the keys of fish's `edit_command_buffer`) opens the line in an external editor: `$VISUAL`, else `$EDITOR`, else `vi`. The editor is run by `/bin/sh`, so `EDITOR="code -w"` works. Save and quit, and the edited text replaces the line. You can then check it, complete it with Tab and run it with Enter; nothing runs on its own. Line breaks, tabs and other control characters in the text become blanks, which suits a long `:query` written over several lines.

### vi mode

With `--edit-mode vi` (or `"EditMode": "vi"` in the `Client` section of the config file), the line editor gets a vi normal mode. A value other than `emacs` (the default) or `vi` stops the client with an error; `dserver` and `dtailhealth` do not check it, so a typo in a shared config file does not stop them. Every line starts in insert mode, where the keys above work. Esc switches to normal mode. Where the terminal supports cursor shapes, the cursor turns into a block in normal mode and back into a bar in insert mode. Normal mode has:

* motions `h` `l` `w` `b` `e` `W` `B` `E` `0` `^` `$`, and `f` `F` `t` `T` with a character, repeated with `;` and `,`; all of them take a count (`3w`);
* the operators `d` `c` `y` with a motion (`dw`, `c2w`, `dt,`, `y$`) or doubled for the whole line (`dd` `cc` `yy`), and `x` `X` `D` `C` `s` `S` `Y`; `D` deletes from the cursor to the end of the line;
* `i` `a` `I` `A` to insert, `r` to replace, `~` to switch case, and `p` `P` to put what was deleted or yanked;
* `u` to undo and Ctrl-R to redo (per line), and `k` and `j` for earlier and later lines of the history.

`k`, `j`, Up and Down (and Ctrl-P and Ctrl-N, in either mode) share one history position: `k` and then Up goes on to the next older line, and `j` or Down past the newest line gives back the line you were typing. `k` and `j` put the cursor at the start of the line, Up and Down at its end.

Enter runs the line in either mode. Keys that the editor itself handles work in normal mode as in insert mode: Backspace, the arrows, Home/End and the Ctrl keys (so Backspace in normal mode deletes rather than moves). A terminal sends Esc as a single byte. On a slow link (ssh over a bad line), a key sequence that arrives split may be taken for Esc plus keys. An Esc that reaches `dtail` together with the next key (typed ahead while it was busy) is read as Alt plus that key, so Esc `e` opens the external editor.

### The prompt

With the line editor, a line started while the output is paused shows the prompt `dtail> `: after an explicit pause, and when `:help` or `:fields` kept the output paused. A line started while the output runs has no prompt, as streaming lines and a prompt would overwrite each other. The prompt of a line does not change while you type it, so a pause for typing, which starts with the line's first key, shows the hint line instead. With colors, the prompt is painted unless the terminal is narrower than the painted prompt has characters, escape sequences included (25 with the default theme). The line editor would then count the cursor one column off, so such a terminal shows the prompt without color.

## Pausing the output

Press Enter on an empty line to pause the output, so that you can type a command without log lines scrolling over it. The client prints `output paused, press Enter to resume or type a command` and the help text. Press Enter on an empty line again to resume; nothing else has to be typed.

With the line editor, typing pauses the output by itself: the first key that puts text on the line, Tab, or recalling a line with Up/Down pauses it, and entering the line resumes it silently after its answer. A hint line says so: `(output paused while you type: Tab completes, :help shows commands and examples, Enter runs the line)`. Keys that change nothing (PageUp, function keys, unbound Ctrl keys) do not pause.

While the client asks whether to trust unknown hosts, the line you type is the answer: its keys pause the output too, but no hint line is printed, Tab completes nothing, and the answer is not added to the history. Statistics printed with Ctrl-C go through the line editor, which draws the line being typed again below them, so with stdout redirected they go to the control terminal, not into the redirected output.

`:help` and `:fields` keep the output paused, so that their answer does not scroll away; the next empty line resumes it. Typed while the output runs or is paused only for typing, they pause it as Enter does, and the client prints `output paused, press Enter to resume or type a command` after their answer.

### While explicitly paused

* `:show`, `:help`, `:fields` and rejected commands are answered, and the output stays paused. This includes a `:reload`, `:probe`, `:query` or `:tail` line that is rejected (an unknown flag, an unterminated quote, a blank `--files`, a query that does not parse, a regex that does not compile, `:probe` with arguments): the client checks the whole line before it resumes anything.
* `:reload <flags>` resumes the output first and then applies the reload, because the servers acknowledge an update over the same connection that carries the output, which the client does not read while paused. A reload that passed the checks but then fails (no server with an active session, a server lacking `journal-v1` for a `journal:` target, no acknowledgement) has already resumed the output.
* `:query <query>` and `:tail` switch the session with an update as `:reload` does, so they resume the output first too.
* `:probe` resumes the output first as well, as a server's probe answer arrives over that connection.
* `:quit`, closing the control terminal and Ctrl-C (twice) end the session as usual; the held-back output is released for the shutdown.

Typed into a pause for typing, all of these resume the output before they run, without the `output resumed` message.

### What the pause holds back

The pause holds back everything the client writes to the terminal (payload, `dmap` result tables and the client's own log lines) and, in serverless mode, the payload written directly to stdout. Nothing is dropped and nothing is buffered without bound: the client stops reading, so the servers wait, as for a paused pager, and send the held-back output once it resumes. The one bounded exception is the wait of Tab (or `:fields TABLE`) for a server's answer, see [Completing file paths](#completing-file-paths). Output redirected to a file or pipe is held the same way.

A pause right at the start of a session, before the client has read a server's acknowledgement of the session start, does not fail that start: the client waits for 2 seconds of the acknowledgement not being held back, and the time the pause holds it back does not count. A `:reload` (and `:query`, `:tail`) waits like that too, but never longer than 10 seconds in all for one server. A `dserver` closes a connection without any network activity after its `IdleSessionTimeoutS` (default 900 seconds), so keep pauses shorter than that.

## Colors

With the line editor and terminal colors enabled (the default; `--noColor`, `--plain` and `Client.TermColorsEnable: false` turn them off), the control output is colored: messages, the headings, commands and examples of `:help`, the keys and values of `:show`, the headings, fields and sample values of `:fields`, the prompt and the Tab listings, whose names are painted by kind (keywords, fields, `$variables`, functions, operators, values, tables, paths, directories).

MapReduce queries are highlighted with the same styles, by what the query parser reads each word as: the query of `:show`, the query echoed after an applied `:reload` or `:query`, and the query printed above every MapReduce result table (also outside interactive mode). That last one is highlighted only when stdout is a terminal and no payload goes to a log file; piped output and log files get it as one run of text in the `Client.TermColors.MaprTable.RawQuery*` colors, so that `grep 'from STATS select' out` finds it. A word the parser rejects stays unpainted.

A failure message (`reload failed:`, `query failed:`, `tail failed:`, `interactive query error:`) can end in text a server sent. Control and format characters in it are shown as escapes (`\x1b`, `\r`, `\t`, `‮`), with and without colors, and a line break as `\n`, so that such text can neither drive the terminal nor start a line that looks like DTail's own output.

Every style is a foreground color and an attribute (no background, so it reads on dark and light terminals) in the client config section `Client.TermColors.Interactive`, for example:

```json
{
  "Client": {
    "TermColors": {
      "Interactive": {
        "Prompt": { "Fg": "Green", "Attr": "Bold" },
        "CandidateField": { "Fg": "Cyan", "Attr": "None" }
      }
    }
  }
}
```

Keys left out keep their defaults. `examples/dtail.json.example` lists every key with its default, and `examples/dtail.schema.json` describes them. Where the control TTY is not a terminal, the control output is never colored. The line being edited is not colored.

## Reload flags

Which flags `:reload` accepts depends on the mode the client runs in:

| Mode | Flags |
| --- | --- |
| every client | `--files`, `--plain`, `--quiet`, `--timeout` |
| `dtail` following lines, `dgrep` | also `--grep`/`--regex`, `--before`, `--after`, `--max`, `--invert` |
| `dmap`, `dtail` running a query (started with `--query`, or switched with `:query`) | also `--query` |
| `dcat` | only the flags every client has |
| the `dmap` query builder | only `--files` |

`--files` names the files to read, `--plain` and `--quiet` select the output mode, and `--timeout` is the maximum time `dserver` collects data before it disconnects.

Flags you do not give keep their current value (`:show` prints them). A reload needs at least one flag. A rejected reload keeps the current workload running unchanged.

A reload must leave the session something to do. `--files` needs at least one non-blank file: `--files ''`, `--files ' '` and `--files ,` are rejected. In `dmap` and in `dtail` running a query, a blank `--query` is rejected.

In a query, `--invert` is rejected with a reason: a query selects the lines of its table itself, so its filter is never inverted. `--invert=false` is accepted and changes nothing. While `dtail` runs a query, `--grep`, `--regex`, `--before`, `--after` and `--max` are unknown to `:reload`; go back to following lines with `:tail` (or `:tail <regex>`) first.

`--grep` is an alias of `--regex` and behaves as on the `dgrep` and `dtail` command lines: a non-empty `--grep` wins over `--regex`, whatever their order. The command lines ignore `--grep ''`, but a reload rejects it with an error instead of restarting the unchanged workload. Use `--regex ''` to clear the regex.

`--invert` carries over between reloads like the other flags: a reload that does not give it keeps the current value (`:show` prints it as `invert=`). Inverted, the cleared regex `''` matches no line, and `.` matches only empty lines. Give `--invert=false` together with the new regex to match it positively again, for example `:reload --regex '' --invert=false` for every line.

To read several files, list them comma-separated, for example `:reload --files /var/log/a.log,/var/log/b.log`. A comma always separates two files, so paths that contain a comma cannot be read, and blanks around each path are removed. A reload to a `journal:` target needs servers with journal support (capability `journal-v1`, Linux with `journalctl`). Otherwise it is rejected with `journal file targets require server capability journal-v1: <servers>` before any server switches, and the current workload keeps running.

## Quoting

The flags of a `:reload` line are split into arguments as a POSIX shell splits a command line, without any variable, command or glob expansion (`$line` and `*` stay as typed). The query of `:query` and the regex of `:tail` are not split: they are the rest of the line as typed.

* Spaces and tabs separate arguments; quote a value to keep its blanks. A `--regex` (or `--grep`) value reaches the servers with its blanks exactly as typed, so `:reload --regex 'x  y'` matches `x  y` but not `x y`. Each comma-separated `--files` entry loses the blanks at its ends, and so does the whole `--query`.
* Single quotes keep everything up to the closing quote literally, backslashes included. Use them for regular expressions: `:reload --regex '\d+ ms'` matches the regex `\d+ ms`.
* Double quotes also keep backslashes, except that `\\`, `\"`, `\$` and ``\` `` stand for a backslash, a double quote, a dollar sign and a backtick, as in a POSIX shell: `:reload --regex "a\.b"` is the regex `a\.b`, and `"\$"` is `$`.
* Outside quotes, a backslash makes the next character literal, so `\d` becomes `d` there, and `foo\ bar` is the one argument `foo bar`. Only leading blanks and the line ending are removed before splitting, so `--regex foo\ ` (with a blank after the backslash) is the regex `foo ` with its trailing blank.
* An empty quoted string is an empty value: `:reload --regex ''` clears the regex.
* Quoted and unquoted parts next to each other form one argument. An unterminated quote or a trailing backslash rejects the whole line, and the current workload stays unchanged.
* Non-ASCII text is passed through byte for byte. A `:reload` line that is not valid UTF-8 is rejected, as the update sent to the servers is JSON, which cannot carry invalid UTF-8 unchanged.
* A file path that contains blanks is quoted or escaped like any other value: `:reload --files '/var/log/my app/a.log'`.

## Examples

Lines starting with `%` are typed at the shell, all other lines into the running client.

Change the grep pattern of a running `dtail`:

```console
% dtail --servers app01 --files /var/log/app.log --grep ERROR
:reload --grep WARN
```

Switch a running `dtail` to a MapReduce query and back to following lines, on the same session:

```console
% dtail --servers app01 --files /var/log/app.log --grep ERROR
:query from STATS select count($line) group by $hostname
:tail
:tail WARN
```

Build a `dmap` query from scratch (no `--query`). The builder opens; press Tab, which inserts `from STATS ` when the log has one table, type or Tab the rest and press Enter. `dmap` runs the query and exits with the result:

```console
% dmap --servers app01 --files /var/log/app.log
from STATS select count($line) group by $hostname
```

Build a query with Tab in a running `dtail` whose log has two tables, `STATS` and `ORDERS` (`item=apple|price=3`, `item=pear|price=5`). Each `<Tab>` below completes one step or lists what can come next (shown indented). Only the letters before a `<Tab>` are typed:

```
:query <Tab>                          -> :query from
  table: ORDERS  STATS
:query from OR<Tab>                   -> :query from ORDERS
:query from ORDERS <Tab>              -> :query from ORDERS select
:query from ORDERS select <Tab>
  select item
  aggregation: count  sum  min  max  avg  last  len  percentage  percentile
  field:       item  price
  variable:    $caller  $cgocalls  $cpus  $empty  $goroutines  $hostname  ...
:query from ORDERS select ma<Tab>     -> :query from ORDERS select max(
:query from ORDERS select max(pr<Tab> -> :query from ORDERS select max(price)
:query from ORDERS select max(price) <Tab>
  next: where  group by  order by  limit
  (, adds another item)
:query from ORDERS select max(price) gr<Tab>
                                      -> ... max(price) group by
:query from ORDERS select max(price) group by it<Tab>
                                      -> ... max(price) group by item
```

Change the match and its context in a running `dgrep`:

```console
% dgrep --servers app01 --files /var/log/app.log --grep ERROR --interactive-query
:reload --grep WARN --before 2 --after 3
```

Change a distributed MapReduce query without reconnecting:

```console
% dmap --servers app01 --files /var/log/app.log \
    --query 'from STATS select count($line) group by $hostname' \
    --interactive-query
:reload --query "from STATS select count($line),avg(latency) group by $hostname"
:query from STATS select count($line),avg(latency) group by $hostname
```

The last two lines do the same; `:query` needs no quoting.

## How it works

### Sessions and reloads

On startup, an interactive client starts its workload with a `SESSION START` handshake. Every `dserver` of protocol 5 supports it. A server of another protocol version is rejected, and a server that rejects or does not acknowledge the `SESSION START` fails that connection (exit status 1 for `dcat` and `dgrep`). There is no fallback to the plain command stream that non-interactive clients use.

A `:reload` reuses the existing SSH session of every server and sends `SESSION UPDATE` messages instead of reconnecting. If a server rejects the update, the servers already updated are rolled back and the current workload keeps running.

This all-or-nothing rule covers the servers whose session is up. A server without an active session (down, unreachable, or its session ended) does not fail the reload: the reload is applied to the others, and the answer names the servers that were not updated (`servers without an active session were not updated: ...`). `dtail` reconnects such a server with the reloaded workload; `dcat`, `dgrep` and `dmap` do not reconnect. A server still connecting starts with the reloaded workload (`servers still connecting start with it: ...`). Only when no server has an active session is the reload rejected (`no server has an active session`).

A reload changes the servers one after the other and waits at most 10 seconds for each, and as long again for each rollback, so with servers that all stall, a failed reload can take about 20 seconds per server before it is answered. Every successful reload advances a generation boundary: late output of the previous workload is dropped, so that stale matches do not leak into the new results.

### Switching between following lines and a query

An interactive `dtail` runs, with or without `--query`, on one client that can hold both workloads on the same session. `:query` and `:tail` switch the session from one to the other with a `SESSION UPDATE`, without a new connection; every protocol 5 `dserver` and the serverless runtime accept it.

Query results are printed (or written to the query's outfile) only while a query runs. When the session goes back to following lines, the query's last result is reported once more and its state is dropped, so a query started later begins with an empty result. With an outfile, that last result is always written; with `outfile append` it is the only result of the query that is appended. Without an outfile it is printed only if it has rows and differs from the table printed last. Either way it can lack up to one `interval` of the query, as the servers drop what they aggregated since their last report when the query is replaced.

A query reads the lines of its table only, so the `--grep`/`--regex`, `--invert`, `--before`, `--after` and `--max` of following lines do not apply to it. They are set aside and apply again once the session follows lines. This holds for `dtail --query` started interactively too. A non-interactive `dtail` keeps the client it always had: the tail client, or the MapReduce client with `--query`.

### Background field probe

In the background, the client asks up to three of the servers which MapReduce tables, fields and `$variables` the lines of the session's files carry (a probe: a bounded sample of the last lines of each file, see [probe.md](./dev/probe.md)) and caches the answers for `:fields` and the query completion. It probes right after the session started, after every applied `:reload`, on `:probe`, and every 60 seconds while the output is not paused. A probe neither changes the workload nor prints anything, nor does it affect the exit status.

A probe's answer arrives over the same connection that carries the output, so while the output is paused no answer arrives, and the completion uses only what arrived before (except for the short waits of Tab and `:fields TABLE`, see [Completing file paths](#completing-file-paths)). After a `:reload` to other files, only answers about the new files count. Every interactive session probes right away, `dcat` and `dgrep --interactive-query` included; the probe does not change how long a session lasts. A reconnected server is probed again by the next round.

## See also

* The [DTail Query Language](./querylanguage.md) for the `--query` syntax.
* [Log formats](./logformats.md#custom-probes), "Custom probes", for how a log format describes its tables and fields to the probe behind `:fields` and the query completion.
* [probe.md](./dev/probe.md) for the probe command, its answer frame and the client's background prober.
* The [Server Configuration Guide](./server-configuration.md) for the server-side settings.
