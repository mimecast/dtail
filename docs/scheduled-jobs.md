DTail Scheduled and Continuous Jobs
===================================

`dserver` can run MapReduce jobs on its own. A scheduled job (`Server.Schedule`) runs once per period and writes one result. A continuous job (`Server.Continuous`) follows its files and keeps writing results. This page has the details; the [Server Configuration Guide](./server-configuration.md) has the short version.

## Example

```json
"Schedule": [
  {
    "Name": "daily-errors",
    "Enable": true,
    "Files": "/var/log/app/app-$today.log",
    "Query": "select count(*) where $line contains \"ERROR\"",
    "Outfile": "out/daily-errors-$today.map",
    "Servers": ["localhost"],
    "AllowFrom": ["localhost"],
    "TimeRange": [9, 17]
  }
],
"Continuous": [
  {
    "Name": "live-errors",
    "Enable": true,
    "Files": "/var/log/app/errors.log",
    "Query": "select count(*)",
    "Outfile": "out/live-errors.map",
    "AllowFrom": ["localhost"],
    "RestartOnDayChange": true
  }
]
```

## Job fields

| Field | Applies to | Meaning |
| --- | --- | --- |
| `Name` | both | The job name, which is also the job's password (see below). |
| `Enable` | both | `true` to run the job (default `false`). |
| `Files` | both | Comma-separated files or globs to read. Date placeholders allowed. |
| `Query` | both | A MapReduce [query](./querylanguage.md) without an `outfile` clause; the job adds `outfile <Outfile>`. |
| `Outfile` | both | The result file (CSV). Date placeholders allowed. |
| `Servers` | both | The servers to query. Empty means this `dserver`. |
| `Discovery` | both | Optional: how `Servers` is read, `COMMA` or `FILE`. |
| `AllowFrom` | both | The addresses the job's connections are accepted from. Required in practice. |
| `TimeRange` | `Schedule` | `[startHour, endHour]`: the job runs while `startHour <= hour < endHour`. |
| `RestartOnDayChange` | `Continuous` | Restart the job at midnight with the new dates. |

Both kinds of jobs start 2 seconds after `dserver` started. From then on the scheduler checks its jobs every minute.

### Date placeholders

These placeholders in `Files` and `Outfile` are replaced by a date in the form `YYYYMMDD`:

| Placeholder | Date |
| --- | --- |
| `$today` | today |
| `$tomorrow` | tomorrow |
| `$yesterday` | 1 day ago |
| `$yyesterday` | 2 days ago |
| `$yyyesterday` | 3 days ago |

The dates are calendar days in the local time zone of the dserver running the job, also across daylight saving time changes. Both fields are filled in from the same moment, taken once per run.

### Outfile

The result is written to a `.tmp` file and then renamed. A second file, `<Outfile>.query`, holds the query.

A scheduled job does not run while its outfile exists. A job whose `Outfile` has no date placeholder therefore runs only once, until someone removes the file.

### TimeRange

`[0, 24]` is the whole day. A job without `TimeRange` (that is, `[0, 0]`) never runs.

### Servers and Discovery

The entries of `Servers` are joined with commas into the client's `--servers` value. Whitespace around entries and empty entries are ignored.

| `Discovery` | `Servers` | Servers queried |
| --- | --- | --- |
| *(none)* | a list of servers | Those servers. |
| *(none)* | one entry naming an existing file | The servers listed in that file. |
| *(none)* or `COMMA` | empty, or only blank entries | This `dserver` itself. |
| `COMMA` | a list of servers | Those servers. |
| `FILE` | the path of a server list file | The servers listed in that file. |
| `FILE` | empty | None: the job fails, as `FILE` looks for a file named after this `dserver`'s address. |

* A server list file has one server per line. Blank lines, lines starting with `#` and a leading UTF-8 byte order mark are ignored.
* "This `dserver`" means its `Server.SSHBindAddress` at `Common.SSHPort`. When it listens on every address (`""`, `0.0.0.0`, `::ffff:0.0.0.0` or `::`), the job connects to the loopback address instead: `127.0.0.1`, or `::1` for `::`.
* `Discovery` is case insensitive and is passed to the client as `--discovery`. Builds can add more discovery modules; only those take options as `MODULE:options`.
* `COMMA` and `FILE` take no options. With `comma:server1,server2` or `file:/path/to/serverlist` the job's client fails with `discovery module "comma" takes no options; put the servers in Servers/--servers`. A scheduled job then writes no outfile and tries again after its backoff; a continuous job logs the error and tries again a minute later. Put the servers, or the server list file, in `Servers` instead:

```json
"Discovery": "file",
"Servers": ["/etc/dserver/serverlist"]
```

### Authentication: Name and AllowFrom

A job connects as the user `DTAIL-SCHEDULE` (scheduled jobs) or `DTAIL-CONTINUOUS` (continuous jobs), with its `Name` as the password. The name is a shared secret: make it hard to guess, and keep the configuration file unreadable for other users.

A `dserver` accepts a job's connection only when:

* its own configuration has a job of the same kind with the same `Name` (enabled or not), and
* that job's `AllowFrom` contains the address the connection comes from. Hostnames are resolved. An empty `AllowFrom` accepts nothing.

So every `dserver` listed in `Servers` needs the job entry too, with the address of the `dserver` running the job in `AllowFrom`.

A job with empty `Servers` (or `localhost`) on a `dserver` that listens on every address connects from the loopback address. Its `AllowFrom` must resolve to `127.0.0.1` or `::1`; `localhost` does.

The [read permissions](./read-permissions.md) do not apply to job connections. A `journal:` target in `Files` must still name one literal unit with its type, such as `journal:nginx.service`. `journal:nginx`, `journal:*.service` and `journal:system.slice`, which older releases accepted, make every run fail.

## Scheduled jobs: failures and retries

A scheduled job writes its outfile only after a complete run. It writes no interim results.

### Within the TimeRange

Any failure means no outfile. The job:

* writes nothing, and leaves the outfile of an earlier run as it is;
* logs `Job <name> failed and wrote no outfile <path> (failure <n> in a row), it runs again from about <time>`;
* runs again after a backoff of 1, 2, 4, 8, 16 and 32 minutes, and then every 60 minutes. The backoff counts from the start of the failed run, but the next run comes at least half the backoff after the failed run ended.

### Two kinds of failure

| Kind | Examples | Client log line |
| --- | --- | --- |
| File read failure | `read: no file to read`, `read: no permission to read file`, `read: unable to create file reader`, `read: unable to read file`, `read: more files than the server reads` | `Not writing the mapreduce result as files could not be read ...` |
| Transport failure | No connection, a failed SSH handshake, a rejected session, a session cut short without the server's close handshake, a server without journal support for a `journal:` target, or another failed command such as `map: invalid query` | `Not writing the mapreduce result as the query did not complete` |

File read failures include a file that does not exist yet (e.g. the log of `$today`), a `Files` entry that never appears, a glob that matches no file, and a file that is missing on one of several servers.

### After the TimeRange ended: final runs

When the `TimeRange` of a failed run has ended (at its end hour on the day of the run, or at the next midnight for `[0, 24]`), the scheduler keeps trying with *final runs* for the same files and outfile:

| The final run had | Result |
| --- | --- |
| No failure | The complete outfile. |
| Only file read failures | An outfile with what could be read. The client logs `Writing partial mapreduce result after the job's TimeRange ended`. |
| A transport failure | No outfile, and another final run after the backoff. |

* The first final run starts with the first scheduler check after the range ended. Later ones follow the backoff, which keeps counting.
* A final run logs `Starting final run of job <name> for outfile <path> after its TimeRange ended at <time>, ...`.
* 24 hours after the `TimeRange` ended, the scheduler gives up and logs `Giving up job <name> after <n> failures in a row: it wrote no outfile <path> within 24h0m0s after its TimeRange ended at <time>`.
* For an outfile without a date, the next day's `TimeRange` takes over: runs within it must again read every file, and the failure count starts over.

### After a restart

The scheduler keeps the failures in memory only. If `dserver` restarts within the `TimeRange`, the job simply runs again and must read every file. A `dserver` restarted after the range ended does not know about the failed run and writes no outfile for that period.

### Jobs that run together

Due jobs that read the same files from the same servers, all of which are this `dserver`, run together and share one read of each file (see "Shared reads" in the [Server Configuration Guide](./server-configuration.md)). Such a group runs in waves of at most `min(MaxConnections / 4, MaxConcurrentCats)` jobs divided by the number of servers, and at least one job. All other jobs, and every job when `Server.SharedReadsDisable` is set, run one at a time.

## Continuous jobs

A continuous job follows its files from their current end, as `dtail` does, and writes the result of every query `interval` to its outfile.

* It writes interim and final results whatever its exit status, as `dmap` with an outfile does.
* When the job exits, it is started again a minute later, without a backoff.
* With `RestartOnDayChange`, it is restarted right away at midnight, with the new dates filled in.

## A job without any server

When a job's servers resolve to no server at all, e.g. a server list file with only blank and comment lines, the job fails before it connects with `no server to connect to`, logged at `WARN` as `Unable to create job <name>`.

* A scheduled job counts this as a failed run, with the backoff above.
* A continuous job writes no outfile, so an earlier outfile is not overwritten with an empty result, and tries again a minute later.
