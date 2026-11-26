DTail Server Configuration Guide
================================

This guide lists every setting of `dserver`, the DTail server, with its default and short examples. Some topics have their own page: [read permissions](./read-permissions.md), [scheduled and continuous jobs](./scheduled-jobs.md) and [auth-key fast reconnect](./auth-key-fast-reconnect.md).

## The configuration file

`dserver` reads one JSON file:

| Started with | File read |
| --- | --- |
| `-cfg PATH` | `PATH`. The example systemd unit passes `-cfg /etc/dserver/dtail.json`. |
| no `-cfg` | `~/.config/dtail/dtail.conf` if it exists, else `~/.dtail.conf`. Never both. |
| `-cfg none` | No file. |

The file has the sections `Common`, `Server` and `Client`; `dserver` uses `Common` and `Server`. Key names are case-insensitive. Unknown keys, such as keys from older releases, are ignored.

* Example: [examples/dtail.json.example](../examples/dtail.json.example)
* JSON schema of every key: [examples/dtail.schema.json](../examples/dtail.schema.json) (a unit test keeps it in sync with the code)

`dserver` refuses to start as root (UID or GID 0). Run it as an unprivileged user such as `dserver`.

### Command-line flags

Flags override the configuration file.

| Flag | Overrides | Meaning |
| --- | --- | --- |
| `-cfg PATH` | | Configuration file (`none`: no file). |
| `-port N` | `Common.SSHPort` | SSH port (default `2222`). |
| `-bindAddress ADDR` | `Server.SSHBindAddress` | Address to listen on. |
| `-host-key-path PATH` | `Server.HostKeyPath` | Private SSH host key. |
| `-authorized-keys-path PATH` | `Server.AuthorizedKeysPath` | One `authorized_keys` file for all users. |
| `-logDir DIR` | `Common.LogDir` | Log directory. |
| `-logger NAME` | `Common.Logger` | Logger (`file`, `stdout`, `fout`, `fdata`, `none`). |
| `-logLevel LEVEL` | `Common.LogLevel` | Log level (default `info`). |
| `-hostname-override NAME` | `Common.HostnameOverride` | Hostname in logs and output (also `DTAIL_HOSTNAME_OVERRIDE`). |
| `-color` | | Colored log output. |
| `-pprof ADDR` | | Start a pprof HTTP server at this address. |
| `-shutdownAfter N` | | Shut down after N seconds (for testing). |
| `-version` | | Print the version and exit. |

## Read permissions

`Server.Permissions` controls which files each SSH user may read:

```json
"Permissions": {
  "Default": [
    "readfiles:^/var/log/.*$"
  ],
  "Users": {
    "jamesblake": [
      "readfiles:!^/var/log/secret/.*$",
      "readfiles:^/var/log/.*$"
    ]
  }
}
```

| Key | Default | Meaning |
| --- | --- | --- |
| `Permissions.Default` | `["^/.*"]` | Rules for every user without an entry of their own. The default allows every file the OS permissions allow (see [Read Permissions](read-permissions.md)), so always set it. |
| `Permissions.Users` | *(none)* | Maps a user name to a rule list, which replaces `Default` for that user. |

How the rules work:

* A rule is `[readfiles:][!]<regex>`, where the regex is a Go `regexp` that is unanchored unless it uses `^` or `$`. A leading `!` makes it a deny rule.
* Deny wins: a matching deny rule rejects the path wherever it stands in the list. A path that no allow rule matches is denied too.
* The regex is matched against the absolute path with symlinks resolved.
* A `journal:` target must be matched as a whole, for example `"readfiles:^journal:.*\\.service$"`.
* The OS file permissions apply as well: those of the user `dserver` runs as, and in a build with Linux ACL support also those of the SSH user.
* A user with an empty rule list gets no session at all.
* `dserver`'s own jobs are not subject to the rules.

[Read permissions](./read-permissions.md) covers the rest: case-insensitive file systems, paths that contain a newline, and which directories the interactive path completion lists.

## Connections and sessions

### SSH server

| Key | Default | Meaning |
| --- | --- | --- |
| `Server.SSHBindAddress` | `0.0.0.0` | Address the SSH server binds to. |
| `Common.SSHPort` | `2222` | Port the SSH server listens on, and the port clients and jobs connect to. |
| `Server.HostKeyPath` | `./cache/ssh_host_key` | Private SSH host key, generated if missing. The old key name `Server.HostKeyFile` still works. |
| `Server.HostKeyBits` | `4096` | RSA key size of a generated host key (`0` or less: `4096`). |
| `Server.AuthorizedKeysPath` | *(empty)* | One `authorized_keys` file for all users. See below for the empty value. |
| `Server.KeyExchanges`, `Server.Ciphers`, `Server.MACs` | *(empty)* | Restrict the allowed SSH algorithms. |

With an empty `AuthorizedKeysPath`, `dserver` reads a user's keys from `<CacheDir>/<user>.authorized_keys` if that file exists (see `examples/update_key_cache.sh.example`), and otherwise from the user's `~/.ssh/authorized_keys`. A relative `CacheDir` is relative to the working directory.

A client must complete the SSH handshake within 10 seconds. This limit is fixed.

### Limits

| Key | Default | Meaning |
| --- | --- | --- |
| `Server.MaxConnections` | `10` | Concurrent connections, including those still in their SSH handshake. |
| `Server.MaxConcurrentCats` | `2` | Concurrent one-shot reads (`dcat`, `dgrep`, `dmap`); further reads wait. Must be at least `1`. |
| `Server.MaxConcurrentTails` | `50` | Concurrent follow reads (`dtail`, continuous jobs); further reads wait. Must be at least `1`. |
| `Server.IdleSessionTimeoutS` | `900` | Seconds without SSH activity after which a connection is closed (`0` or less: `900`). |
| `Server.MaxLineLength` | `1048576` | Bytes after which a line, or a journal entry, is split into several. |
| `Server.MaxGlobTargets` | `1000` | Files one glob may expand to (`0` or less: `1000`). |
| `Server.MaxCommandFrameSize` | `1048576` | Bytes of one command frame (`0` or less: no limit). |
| `Server.ReadGlobRetryIntervalMs` | `5000` | Retry interval while a glob matches no file yet. |
| `Server.ReadRetryIntervalMs` | `2000` | Retry interval for reading a file again in tail and cat loops. |

`MaxConcurrentCats` also limits how many scheduled jobs run together (see [Shared reads](#shared-reads)).

`IdleSessionTimeoutS` is a rolling timeout. Every read or write counts as activity, so active follow sessions stay connected. With the default, an idle connection is closed 960 to 990 seconds after its last activity. Values below about a minute are not useful.

When a glob matches more than `MaxGlobTargets` files, the extra paths are dropped and the client gets the warning `read: more files than the server reads`.

A command frame larger than `MaxCommandFrameSize` is rejected and the session is closed. With `0` or less, health-check sessions still keep the 1 MiB limit.

### Line length and memory

`MaxLineLength` counts a line's bytes without its `\n`, but with the `\r` of a CRLF line ending.

A line up to the limit is read whole. A longer line is cut into pieces of exactly the limit, and the client gets a long-line warning. This is the same for follow and one-shot reads, and for files and `journal:` entries. A long journal entry does not end the read; only an unterminated last entry, which a stopped `journalctl` can leave behind, is dropped.

Memory per concurrent read:

| Read | Buffers held |
| --- | --- |
| One-shot file read | One pooled buffer of 1 MiB + 1 byte. |
| `journal:` read | Two such buffers (stdout and stderr) for the whole `journalctl` run. |
| Follow file read | The unfinished line, up to `MaxLineLength`, in a growing buffer. |
| Any read of a line over 1 MiB (only with a limit above 1 MiB) | An extra buffer beside the pooled one. It grows by doubling to about twice the longest line, capped at `MaxLineLength` + 1 bytes. While it grows, the old and the new buffer exist together (up to about 1.5 times the final size). |

A `journalctl` stderr line over 1 MiB reaches the client cut to 1 MiB, with a note.

## Output to slow clients

These settings bound the memory that one session's pending output may use, and how long `dserver` waits for a slow client:

| Key | Default | Meaning |
| --- | --- | --- |
| `Server.OutputBufferMaxBytes` | `2097152` (2 MiB) | Output kept in memory per session while the client is slow; at the cap the readers are slowed down. |
| `Server.OutputFlushTimeoutMs` | `2000` | How long the client may take nothing while output is drained. |
| `Server.OutputReadRetryIntervalMs` | `1` | Compatibility fallback interval; values that are too small are clamped. Leave it alone. |
| `Server.OutputEOFAckTimeoutMs` | `2000` | How long to wait for the client to acknowledge the end of the output. |

`OutputBufferMaxBytes` must be at least `MaxLineLength` + 131072 (128 KiB), or `dserver` refuses to start. Each session raises its own cap to at least 2 × `MaxLineLength` + 131072 (2228224 bytes with the defaults), because escaping can almost double a line on the wire; the configured value does not need to cover that.

`OutputFlushTimeoutMs` is a stall timeout. `dserver` keeps waiting for a client that still reads, however slowly, and for one that paused while `dserver` is still writing to it (a pager, a stopped pipeline). `IdleSessionTimeoutS` ends a client that never comes back.

## Other server settings

| Key | Default | Meaning |
| --- | --- | --- |
| `Server.MapreduceLogFormat` | `default` | Log format of MapReduce queries that have a `from` clause but no `logformat` clause. Queries without `from` use `generic` (see [Log formats](./logformats.md)). |
| `Server.SharedReadsDisable` | `false` | Turn shared reads off (see [Shared reads](#shared-reads)). |
| `Server.PathCompletionDisable` | `false` | Stop listing paths for the clients' interactive path completion; such requests are answered with `probe: path listing disabled`. |

## Common settings and logging

| Key | Default | Meaning |
| --- | --- | --- |
| `Common.LogDir` | `log` | Log directory, relative to the working directory unless absolute; `~/` is expanded. (Clients: `~/log`.) |
| `Common.Logger` | `file` | `file`, `stdout`, `fout` (file and stdout), `fdata` (payload to stdout, diagnostics to the file) or `none`, case-insensitive. (Clients: `fout`.) |
| `Common.LogLevel` | `info` | `none`, `fatal`, `error`, `warn`, `info`, `default`, `verbose`, `debug`, `devel`, `trace` or `all`, case-insensitive. |
| `Common.LogRotation` | `daily` | `daily` writes `<LogDir>/YYYYMMDD.log`. Any other value (for example `signal`) writes `<LogDir>/dserver.log`. |
| `Common.CacheDir` | `cache` | Directory of the per-user `<user>.authorized_keys` key cache. |
| `Common.HostnameOverride` | *(empty)* | Hostname to use in logs and output instead of the system's. |
| `Common.SSHConnectTimeoutMs` | `2000` | TCP connect timeout of the connections that `dserver`'s jobs (and the clients) open. |
| `Common.SSHHandshakeTimeoutMs` | `30000` | SSH handshake timeout after the TCP connect, for the same connections. |
| `Common.ExperimentalFeaturesEnable` | `false` | Experimental features, for development only. |

`Common.SSHPort` is described under [SSH server](#ssh-server).

On SIGHUP `dserver` reopens its log file, whatever the rotation setting. So with a value other than `daily`, an external tool such as `logrotate` can rotate `dserver.log`. `dserver` never deletes old log files; see `examples/prune_dserver_logs.sh.example`.

The log level only decides what `dserver` writes to its own log. The warnings and errors it sends to clients (a missing file, a glob that matches too many files, a split long line) are sent at every level, even `none`. [Examples](./examples.md) shows how clients display them.

Control and format characters in logged text, such as a path, glob or error that a client sent, are written as Go escapes (`\n`, `\t`, `\x1b`, `\u202e`, ...). Each log entry therefore stays on one line, and a client can forge neither log lines nor terminal escape sequences. Other text, including non-ASCII names, is written unchanged. The client logs and the warnings sent to clients are escaped the same way.

## Auth-key fast reconnect

A client can register a public key with `dserver` over an authenticated session. Later connections then authenticate against that key, which `dserver` keeps in memory, without `authorized_keys` or a YubiKey touch.

| Key | Default | Meaning |
| --- | --- | --- |
| `Server.AuthKeyEnabled` | `true` | Accept key registrations and cached keys. |
| `Server.AuthKeyTTLSeconds` | `86400` | Lifetime of a cached key in seconds (`0` or less: the default). |
| `Server.AuthKeyMaxPerUser` | `5` | Cached keys per user (`0` or less: the default). |

Usage and security notes are in [Auth-Key Fast Reconnect](./auth-key-fast-reconnect.md).

## Journal reads

On Linux hosts with systemd, clients can read a unit's journal instead of a file:

```console
% dcat --servers server1 --files 'journal:nginx.service'
```

* Journal reads work only on Linux with `journalctl` in the `PATH`. `dserver` then advertises the capability `journal-v1`, and clients refuse journal targets on servers without it.
* A one-shot read (`dcat`, `dgrep`, `dmap`) reads the current journal once. A follow read (`dtail`) runs `journalctl -f -n 0` and restarts it until the client disconnects.
* Each journal entry is one line, cut at `Server.MaxLineLength` like a line of a file.
* The target must name one literal unit with its type: `journal:sshd.service`, not `journal:sshd`, a glob, a slice or a template. Other targets fail with `read: unable to read file`, also in a job's `Files`.
* A permission rule must match the whole target, for example `"readfiles:^journal:.*\\.service$"`.

[Read permissions](./read-permissions.md#journal-targets) explains exactly what is refused, and what a deny rule on a unit does not cover (messages about it from other units, aliases).

## Shared reads

Shared reads are on by default; `Server.SharedReadsDisable: true` turns them off.

Sessions that follow (tail) the same uncompressed file share one reader of it. Each session still passes its own permission check, and filters and numbers its lines itself. A session that falls too far behind gets a reader of its own and rejoins the shared one once it has caught up.

Scheduled jobs that the scheduler starts together on the same files of the same `dserver` share a one-shot read in the same way. With shared reads off, the scheduler runs its jobs one at a time.

## Scheduled and continuous jobs

`dserver` can run MapReduce jobs by itself. Both job lists are in the `Server` section:

```json
"Schedule": [
  {
    "Name": "daily-errors",
    "Enable": true,
    "Files": "/var/log/app/app-$today.log",
    "Query": "select count(*)",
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

| Field | Applies to | Meaning |
| --- | --- | --- |
| `Name` | both | Job name. It is also the job's password, so make it hard to guess. |
| `Enable` | both | `true` to run the job. |
| `Files` | both | Comma-separated files or globs. Date placeholders allowed. |
| `Query` | both | MapReduce [query](./querylanguage.md) without an `outfile` clause. |
| `Outfile` | both | Result file (CSV). Date placeholders allowed. A scheduled job does not run while this file exists. |
| `Servers` | both | Servers to query, or one server list file. Empty: this `dserver`. |
| `Discovery` | both | Optional: `COMMA` or `FILE`, how `Servers` is read. |
| `AllowFrom` | both | Addresses the job's connections are accepted from. Empty accepts none. |
| `TimeRange` | `Schedule` | `[startHour, endHour]`: the job runs while `startHour <= hour < endHour`. `[0, 24]` is the whole day; without `TimeRange` the job never runs. |
| `RestartOnDayChange` | `Continuous` | Restart at midnight with the new dates. |

The date placeholders `$today`, `$tomorrow`, `$yesterday`, `$yyesterday` and `$yyyesterday` are replaced with the date as `YYYYMMDD`, in local time.

How the jobs run:

* Every `dserver` a job connects to needs the same job entry (same type and `Name`) with the scheduling server's address in `AllowFrom`.
* The scheduler checks its jobs every minute.
* A scheduled job writes its outfile only when its run has completed. A failed run writes nothing and is retried with a growing backoff, from 1 minute up to 1 hour.
* If a job failed only because files could not be read, it writes what it could read once its `TimeRange` has ended. The scheduler gives up 24 hours after that.
* A continuous job follows its files like `dtail`, writes a result every query `interval`, and is started again a minute after it has exited.

[Scheduled and continuous jobs](./scheduled-jobs.md) covers server lists, authentication, the kinds of failure, final runs and the log lines.

## A minimal example configuration

```json
{
  "Common": {
    "SSHPort": 2222,
    "LogDir": "log",
    "CacheDir": "cache"
  },
  "Server": {
    "SSHBindAddress": "0.0.0.0",
    "HostKeyPath": "cache/ssh_host_key",
    "MaxConnections": 50,
    "MaxConcurrentCats": 8,
    "MaxConcurrentTails": 100,
    "IdleSessionTimeoutS": 900,
    "MapreduceLogFormat": "default",
    "AuthKeyEnabled": true,
    "AuthKeyTTLSeconds": 86400,
    "AuthKeyMaxPerUser": 5,
    "Permissions": {
      "Default": [
        "readfiles:^/var/log/.*$",
        "readfiles:!^/var/log/secret/.*$"
      ],
      "Users": {
        "alice": [
          "readfiles:^/var/log/.*$",
          "readfiles:^journal:.*\\.service$"
        ]
      }
    },
    "Schedule": [
      {
        "Name": "daily-nginx-errors",
        "Enable": true,
        "Files": "/var/log/nginx/access.log-$today",
        "Query": "select count(*)",
        "Outfile": "out/nginx-errors-$today.map",
        "AllowFrom": ["localhost"],
        "TimeRange": [0, 24]
      }
    ]
  }
}
```
