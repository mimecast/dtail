Exit statuses of `dcat` and `dgrep`
===================================

`dcat` and `dgrep` exit with one of three statuses, in server mode and in serverless mode alike:

| Status | Meaning |
|---|---|
| `0` | Every server read what was asked. |
| `1` | A connection or session failed, or the client could not start. See [Status 1](#status-1-connection-and-session-failures). |
| `2` | A server reported a failed command, or the command line had an invalid flag. See [Status 2](#status-2-failed-commands). |

Unlike `grep`, which exits `1` when nothing matched, `dgrep` exits `0` then.

With several servers, the client exits with the highest status of them all. So a read failure on one server (`2`) outweighs a connection failure on another (`1`).

```console
% dcat --servers serverlist.txt --files /var/log/missing.log; echo $?
...
2
```

## Status 1: connection and session failures

The client exits `1` when:

* it could not connect to a server (refused or unreachable);
* the SSH handshake failed, or no SSH session could be opened;
* the server rejected or did not acknowledge the start of an `--interactive-query` session, or the commands could not be sent;
* a server does not support a requested `journal:` target (capability `journal-v1`);
* the server speaks another protocol version (see [Protocol versions](#protocol-versions));
* a serverless session failed;
* a session was cut short in the middle of a read (see [Sessions cut short](#sessions-cut-short));
* the client could not start, e.g. because of a configuration error or because there is no server to connect to.

## Status 2: failed commands

The client exits `2` when a server reports that a command failed:

* a file is missing, including a glob that still matched no file after its retries;
* the read permissions deny a file;
* a file could not be opened or read;
* a glob matched more files than the server reads (`Server.MaxGlobTargets`);
* the server could not decode, parse or accept a command;
* a read produced more output than the session output buffer holds (`Server.OutputBufferMaxBytes`).

The output of the other files and servers is still printed. The server's warnings name the reason, and its log has the details. Both settings are described in the [Server Configuration Guide](./server-configuration.md).

### In an `--interactive-query` session

A failure that reached the client counts for the whole session, even if it belonged to an earlier workload that a `:reload` has replaced since. A failure that `dserver` still had queued for the replaced workload when the reload took effect is dropped along with that workload's other output, and does not count. A workload cancelled by a reload reports no further failures.

## Sessions cut short

A session is cut short when it ends without the server's close handshake, because `dserver` was killed, crashed or shut down, or the network failed. Every protocol 5 `dserver` ends a completed session with that handshake, so a missing handshake means the output may be incomplete. The client then logs `Session ended without the server's close handshake, the output may be incomplete` for that server and exits `1`. A failed command the server reported earlier (`2`) still outweighs it.

If you stop the read yourself, the status does not change: Ctrl-C twice, `SIGTERM`, or `:quit` in an `--interactive-query` session.

## Protocol versions

Client and server must both speak protocol 5.0. `--version` prints the protocol version.

**An older server.** The client reports `unsupported DTail server: not a protocol 5.0 server (no capabilities frame first); please update DTail server` and exits `1`. Without this check some protocol 4.1 servers, which close the session on the client's control commands before reading any file, would look like a successful empty result.

**An older client** (protocol 4.x or lower) talking to a protocol 5 `dserver` gets `... does not match client protocol version '...', please update DTail client`, possibly after some unreadable output. `dserver` keeps the session open so that an older `dtail` does not reconnect in a loop. The old client therefore waits until you stop it (Ctrl-C) or until the server's `Server.IdleSessionTimeoutS` ends the session.

## Log lines that look like control messages

In `--plain` server mode, a log line that starts with `.syn command failed`, or that reads `.syn close connection`, is printed like any other line. It neither changes the exit status nor ends the read, because the server marks its own control messages and no log line can be mistaken for one.

## The other clients

These statuses apply to `dcat` and `dgrep` only:

* `dtail` follows files and reconnects, so failed reads and sessions cut short do not change its exit status.
* `dmap` keeps its exit status too. It logs a `WARN` line that the result may lack data and still prints and writes what it received. The scheduled and continuous jobs of `dserver` handle failures themselves, see [scheduled-jobs.md](./scheduled-jobs.md#scheduled-jobs-failures-and-retries).
* `dtailhealth` has its own exit statuses.

More examples: [examples.md](./examples.md).
