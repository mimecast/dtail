Client Connections
==================

This page explains how a DTail client (`dtail`, `dcat`, `dgrep`, `dmap`, `dtailhealth`) finds its config file, authenticates, checks host keys, times out and logs. For a first setup, see the [Quick Start](quickstart.md).

## Config file

Without `--cfg`, a client reads `~/.config/dtail/dtail.conf` if it exists, and `~/.dtail.conf` otherwise. Only the first file found is read; the two are not merged. `--cfg PATH` reads `PATH` instead, and `--cfg none` reads no config file at all.

The file is JSON. The `Client` keys are described on this page where they apply, and the full list with defaults is in [`examples/dtail.schema.json`](../examples/dtail.schema.json). The `Common` keys, which the clients use too, are in the [Server Configuration Guide](server-configuration.md). `dtailhealth` has no `--cfg` flag and always uses the default lookup.

## SSH keys

A client offers its keys in this order:

1. the key file given by `--auth-key-path` (default `~/.ssh/id_rsa`);
2. the keys of the SSH agent (`SSH_AUTH_SOCK`);
3. `~/.ssh/id_dsa`, `~/.ssh/id_ecdsa` and `~/.ssh/id_ed25519`.

| Setting | Meaning |
|---------|---------|
| `--auth-key-path FILE` | Private key file. `--key` is a deprecated alias. |
| `DTAIL_AUTH_KEY_PATH` | The same, as an environment variable. |
| `DTAIL_SSH_PRIVATE_KEYFILE_PATH` | Older name of that variable, used only when `DTAIL_AUTH_KEY_PATH` is unset. |
| `Client.AuthKeyPath` | The same, in the config file. |
| `--agentKeyIndex N` | Use only the agent key at the 0-based index `N` (default `-1`: all keys). |
| `--user NAME` | SSH user name (default: your system user). |
| `DTAIL_KEY_PASSPHRASE` | Passphrase of a password-protected key file. |

The flag wins over the environment variables, and they win over the config file. A client never prompts for a passphrase: for a protected key file, set `DTAIL_KEY_PASSPHRASE` or load the key into the SSH agent.

The fast reconnect with an auth key is described in [auth-key-fast-reconnect.md](auth-key-fast-reconnect.md).

## Host key verification

The client checks every server's host key against `~/.ssh/known_hosts`. To use another file, pass `--known-hosts-path FILE` or set `Client.KnownHostsPath`; a missing directory is created.

* **Unknown host.** The client asks on the terminal (`y=yes,a=all,n=no,d=details`). With `--trustAllHosts` it trusts the host and adds its key without asking.
* **Changed key.** If the key differs from the one in `known_hosts`, the client refuses to connect with `HOST KEY CHANGED`, even with `--trustAllHosts`. With `--trustChangedHostKeys` it asks instead; with both flags it replaces the entry and logs a `HOST KEY CHANGED` warning.
* **Revoked key.** A key marked `@revoked` is never trusted.

A changed key means that the server was reinstalled or that someone is in the middle. To connect again without `--trustChangedHostKeys`, remove the host's entry from `known_hosts`.

When many unknown hosts connect at about the same time, the client asks about them in one question. It asks about 2 seconds after the last of them arrived, or as soon as 50 are pending. With `--trustAllHosts`, or after you answered `a`, it collects them for only about 20 milliseconds, so scripts and CI runs are not slowed down. Writing `known_hosts` can wait up to 5 seconds while another DTail client holds its lock.

In an interactive session, the line you type while the question is open answers the question; it is not taken as a control command.

`dtailhealth` trusts all unknown hosts and accepts `--trustChangedHostKeys`. The scheduled and continuous jobs of `dserver` do not use `known_hosts`.

## Connect and handshake timeouts

| Setting | Default (ms) | Limits |
|---------|---------|--------|
| `Common.SSHConnectTimeoutMs` | `2000` | The TCP connect. |
| `Common.SSHHandshakeTimeoutMs` | `30000` | The SSH handshake after it: version and key exchange, and authentication. |

Both apply to every client, to `dtailhealth` and to the jobs of `dserver`. A host that accepts the TCP connection but never completes the handshake fails with `no handshake within 30s`.

Time spent in the host key check does not count, as the unknown host question may wait for your answer. Signing with the SSH agent does count. If your key needs a touch or a confirmation for every signature (a hardware key, or `ssh-add -c`) and you connect to many servers, confirm promptly or raise `Common.SSHHandshakeTimeoutMs`.

## Concurrent connects and retries

`--cpc N` (default 10) sets how many SSH connects may run at once per CPU core, so at most `N` times `GOMAXPROCS` in total. Within that ceiling the client adapts the limit, but never goes below `N` (at least 2):

* On a transient connect failure (EOF during the handshake, a timeout, a reset or refused connection) the client halves the limit.
* After every 8 sessions that come up, it raises the limit by one, so the client recovers slowly after a storm of failures.

A one-shot `dcat`, `dgrep` or `dmap` (without `--interactive-query`) also retries a host after a transient failure. It puts the host at the end of its connect queue and connects to the other servers first. The host is tried again after 2 seconds, and after 4 more seconds if it fails again, three attempts in all.

`dtail` in follow mode instead keeps one reconnect loop per server. With `--interactive-query`, each server is connected to once and a refused host is reported at once, so that `:probe` and the exit status see it as done.

Authentication failures, unknown or changed host keys and failed signatures of a hardware key are never retried.

## Client logs

| `--logger` | Diagnostics go to | Payload goes to |
|---------------------|-------------------|-----------------|
| `fout` (default) | stdout and the daily file | stdout; also the file with `--log-payload` |
| `fdata` (default with `--control json`) | the daily file only | stdout; also the file with `--log-payload` |
| `stdout` | stdout | stdout |
| `file` | the daily file | the daily file |
| `none` | nowhere | nowhere |

Diagnostics are the client's own `INFO`, `WARN` and `ERROR` lines; the payload is the content retrieved from the servers. The daily file is `~/log/YYYYMMDD.log`. `--logDir DIR` (or `Common.LogDir`) sets another directory, and `--logLevel` sets the level. `Client.LogPayload` is the config file form of `--log-payload`. The flags win over `Common.Logger` and `Common.LogDir` in the config file.

In serverless mode, the payload always goes straight to stdout, whatever the logger, even with `--logger none`.

`dtailhealth` ignores `Common.Logger` and `Common.LogDir` and logs nowhere unless you pass `--logger`.

More on output and exit statuses: [examples.md](examples.md).
