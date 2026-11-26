Quick Start
===========

This guide installs DTail, starts a server and runs the first commands. For a permanent setup with a `systemd` service, a key cache and monitoring, follow the [Installation Guide](installation.md).

You need Go, a C compiler and an SSH key pair. The C compiler is for the zstd support, which uses cgo; the [Installation Guide](installation.md) shows how to build without it.

# Install it

```console
% git clone https://github.com/mimecast/dtail.git
% cd dtail
% make install
```

`make install` puts these binaries into `$GOBIN` (by default `$HOME/go/bin`):

| Binary | Purpose |
|--------|---------|
| `dserver` | The DTail server |
| `dtail` | Follow log files (distributed tail) |
| `dcat` | Print whole files (distributed cat) |
| `dgrep` | Search files with a regex (distributed grep) |
| `dmap` | Run distributed MapReduce queries |
| `dtailhealth` | Check the health of a `dserver` |

`make build` compiles the same binaries, plus the developer tool `dtail-tools`, into the repository root instead. Without `make`, run `go install ./cmd/dcat ./cmd/dgrep ./cmd/dmap ./cmd/dtail ./cmd/dserver ./cmd/dtailhealth`. Do not use `go install github.com/mimecast/dtail/cmd/...@latest`: `@latest` resolves to the old v1.1.0.

Clients and servers must both be DTail 5.x (protocol 5). `--version` shows which one you have.

# Start the server

Copy `dserver` to every server machine (for example `serv-001.lan.example.org`) and start it there as a normal user; `dserver` refuses to run as root:

```console
% mkdir -p cache
% ./dserver --cfg none --logger stdout --port 2222
DTail 5.0.0 Protocol 5.0 Have a lot of fun!
INFO|1125-181549|Starting server|DTail 5.0.0 Protocol 5.0 Have a lot of fun!
INFO|1125-181549|Generating private server RSA host key
INFO|1125-181550|Starting server
INFO|1125-181550|Binding server|0.0.0.0:2222
INFO|1125-181550|Starting scheduled job runner after 2s
INFO|1125-181550|Starting continuous job runner after 2s
```

`dserver` now listens on TCP port 2222 on all addresses; `--bindAddress` limits it to one. Without `--logger stdout` it logs to daily files in `./log`.

On the first start `dserver` generates its host key and stores it in `./cache/ssh_host_key`. Create the `cache` directory first: without it the key is not saved, and clients see a changed host key after every restart.

A user can connect with any SSH key listed in their `~/.ssh/authorized_keys` on that machine, and can then read every file the `dserver` process can read. To restrict that, set `Server.Permissions` as described in the [Server Configuration Guide](server-configuration.md).

# Set up the client

## Set up SSH

Put your public SSH key into `~/.ssh/authorized_keys` on every server machine. The private key stays on your workstation.

The client offers the key given with `--auth-key-path` (default `~/.ssh/id_rsa`), then the keys of a running SSH agent, then `~/.ssh/id_dsa`, `~/.ssh/id_ecdsa` and `~/.ssh/id_ed25519`. To use an agent:

```console
% ssh-add ~/.ssh/id_ed25519
```

If the machines also run OpenSSH, `ssh serv-001.lan.example.org` logging you in without a password prompt shows that the key works. DTail itself does not need OpenSSH.

Other key files, `--user` and password-protected keys are covered in [Client Connections](client-connections.md#ssh-keys).

## Run the client

```console
% dtail --servers serv-001.lan.example.org,serv-002.lan.example.org --files "/var/log/service/*.log"
Encountered 2 unknown hosts: 'serv-001.lan.example.org:2222,serv-002.lan.example.org:2222'
Do you want to trust these hosts?? (y=yes,a=all,n=no,d=details): y
CLIENT|workstation01|INFO|Added hosts to known hosts file|/home/user/.ssh/known_hosts
REMOTE|serv-001|100|1|service.log|2025-09-23T22:25:01|INFO|Service started
REMOTE|serv-002|100|1|service.log|2025-09-23T22:25:01|INFO|Service started
CLIENT|workstation01|INFO|STATS:STATS|cgocalls=7|connected=2|connected%=100|cpu=8|goroutines=37|new=2|servers=2|throttle=0
```

The client asks once about each unknown host and stores the answer in `~/.ssh/known_hosts`; `--trustAllHosts` skips the question. A host whose key has changed is refused with `HOST KEY CHANGED`. The `STATS` lines show how many servers are connected.

On a terminal `dtail` is interactive: type `:help` for the commands and `:quit` to leave. `--no-interactive` turns this off.

The other clients take the same `--servers` and `--files` flags:

```console
% dcat --servers serv-001.lan.example.org --files /etc/hostname
% dgrep --servers serv-001.lan.example.org --regex ERROR --files "/var/log/service/*.log"
% dmap --servers serv-001.lan.example.org --files "/var/log/service/*.log" \
    --query 'from STATS select count($line) group by $hostname'
```

For these, the `STATS` lines also show how much of the files has been read; `--progress` writes the same as `PROGRESS` lines to stderr. More commands are in [Examples](examples.md).

[Client Connections](client-connections.md) covers host key verification, the config file (`~/.config/dtail/dtail.conf`), timeouts and the client log file (`~/log/YYYYMMDD.log`).

# What else can it do?

| Feature | What it does | Details |
|---------|--------------|---------|
| Serverless mode | Without `--servers` (or with `--servers serverless`) a client reads local files, no `dserver` needed | [examples.md](examples.md) |
| Journal reads | On Linux servers with `journalctl`, the file name `journal:unit.service` reads that unit's systemd journal | [server-configuration.md](server-configuration.md#journal-reads) |
| Auth-key fast reconnect | On by default: the client registers a key with `dserver`, so later connections authenticate faster | [auth-key-fast-reconnect.md](auth-key-fast-reconnect.md) |
| Interactive mode | Change the filter, files or query of a running session (`:reload`, `:query`, `:tail`), with Tab completion. On by default for `dtail` on a terminal; `--interactive-query` for the other clients | [interactive-query.md](interactive-query.md), [reference](interactive-query-reference.md) |
| Query builder | `dmap` without a query, on a terminal, probes the files and helps you build the query with Tab | [interactive-query.md](interactive-query.md) |
| MapReduce queries | SQL-like aggregation of log lines | [querylanguage.md](querylanguage.md), [logformats.md](logformats.md) |

An interactive `dtail` switching between a filter and a query, and the `dmap` query builder:

![dtail-interactive](images/dtail-interactive.gif "Interactive dtail")

![dmap-query-builder](images/dmap-query-builder.gif "The dmap query builder")
