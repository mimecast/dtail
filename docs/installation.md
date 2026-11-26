DTail Installation Guide
========================

This guide sets up `dserver` as a `systemd` service on a Linux host. The package commands use `dnf` (RHEL, Rocky Linux, Fedora); adapt them to your platform. To just try DTail out, the [Quick Start](quickstart.md) is enough.

# Compile it

You need the Go version declared in [`go.mod`](../go.mod) (currently Go 1.26.6) or newer, and a C compiler for the zstd support, which uses cgo. In a clone of the repository, run:

```console
% make build
```

This compiles `dserver`, `dcat`, `dgrep`, `dmap`, `dtail`, `dtailhealth` and the developer tool `dtail-tools` into the repository root. `make install` instead runs `go install` for the six product binaries (without `dtail-tools`) and puts them into `$GOBIN`. To deploy to many hosts, build a package (.rpm, .deb, ...) in your build pipeline.

The build options below are environment variables read by the Makefile. Any non-empty value turns an option on, even `no`.

## Linux ACL support

With ACL support, `dserver` also honours the file system access control lists on Linux when it checks whether a user may read a file:

```console
% sudo dnf install libacl-devel -y
% DTAIL_USE_ACL=yes make build
```

Without the Makefile, pass `-tags linuxacl` to `go build`.

## Build without zstd

Where cgo is not available, for example when you cross-compile `dserver` for another architecture, build without zstd. Such a binary cannot read `.zst` files.

```console
% DTAIL_NO_ZSTD=yes make build
```

Without the Makefile, pass `-tags nozstd` to `go build`.

## Proprietary features

`DTAIL_USE_PROPRIETARY=yes make build` (build tag `proprietary`) needs proprietary source files that are not in this repository, so the build fails without them. Leave it off for the open-source build.

# Install it

In production, automate these steps with your configuration management (Puppet, Chef, Ansible, ...). The commands copy the example files from the [`examples`](../examples) directory of the clone.

1. Install `dserver` on every server, together with `dtailhealth` for the [monitoring check](#monitor-it):

   ```console
   % sudo install -o root -g root -m 0755 dserver dtailhealth /usr/local/bin/
   ```

2. Create the user and group `dserver` runs as (it refuses to run as root):

   ```console
   % sudo adduser dserver
   ```

3. Create the directories. `dserver` creates its log directory itself, but not the cache directory, which holds its SSH host key and the key cache:

   ```console
   % sudo mkdir -p /etc/dserver /var/run/dserver/cache
   % sudo chown -R dserver:dserver /var/run/dserver
   ```

4. Install the [example config](../examples/dtail.json.example) as `/etc/dserver/dtail.json`:

   ```console
   % sudo install -m 0644 examples/dtail.json.example /etc/dserver/dtail.json
   ```

5. Install the [example unit](../examples/dserver.service.example):

   ```console
   % sudo install -m 0644 examples/dserver.service.example /etc/systemd/system/dserver.service
   % sudo systemctl daemon-reload
   ```

The unit runs `/usr/local/bin/dserver -cfg /etc/dserver/dtail.json` as user `dserver` in the working directory `/var/run/dserver`. The relative paths of the example config, `LogDir` (`log`), `CacheDir` (`cache`) and `HostKeyPath` (`cache/ssh_host_key`), are resolved from there.

## Persistent locations

`/var/run` (usually `/run`) is a `tmpfs`, so everything below `/var/run/dserver` is lost on reboot: the directory itself (the unit's `WorkingDirectory`), the SSH host key, the key cache, the logs and the helper scripts installed further down. This has three consequences:

* Without its working directory the service does not start. Create the directories at boot (for example with `systemd-tmpfiles`), or use a persistent directory such as `/var/lib/dserver`.
* A newly generated host key makes clients refuse the server with `HOST KEY CHANGED`. Keep the key on persistent storage by setting an absolute `Server.HostKeyPath`.
* If you move the directory or the scripts, change `WorkingDirectory=` and the `ExecStart=` paths in the units, and the paths inside the scripts, to match.

# Configure it

Review these settings in `/etc/dserver/dtail.json` before the first start. The [Server Configuration Guide](server-configuration.md) describes every key, its default and the command-line flag that overrides it; the JSON schema is [`examples/dtail.schema.json`](../examples/dtail.schema.json).

| Key | Example config | What to decide |
| --- | --- | --- |
| `Server.SSHBindAddress` | `0.0.0.0` | Listens on every local IPv4 address. Set one address of the host to listen only there (or start with `-bindAddress ADDR`). |
| `Common.SSHPort` | `2222` | The port clients connect to. |
| `Server.Permissions` | everything readable | Which files each user may read. The example lists sample users; replace them. |
| `Server.MaxConnections` | `50` | Concurrent connections (built-in default `10`). |
| `Server.Schedule`, `Server.Continuous` | one disabled scheduled job, no continuous job | MapReduce jobs that `dserver` runs by itself. |

`dserver` reads `/etc/dserver/dtail.json` only because the unit passes `-cfg`. Without `-cfg`, every DTail binary reads `~/.config/dtail/dtail.conf` or, if that does not exist, `~/.dtail.conf`.

[Auth-key fast reconnect](auth-key-fast-reconnect.md) is on by default. Reading `journal:unit.service` targets needs `journalctl` in the server's `PATH`.

# Start it

The steps above do not enable the unit. Start it, and enable it if it should also start at boot:

```console
% sudo systemctl start dserver
% sudo systemctl enable dserver
% sudo systemctl status dserver
● dserver.service - DTail server
   Loaded: loaded (/etc/systemd/system/dserver.service; enabled; ...)
   Active: active (running) ...
     └─12296 /usr/local/bin/dserver -cfg /etc/dserver/dtail.json

    ... dserver[12296]: DTail 5.0.0 Protocol 5.0 Have a lot of fun!
```

With the example config, only this version line goes to the journal. The log lines (`Starting server`, `Binding server`, ...) go to the daily file `/var/run/dserver/log/YYYYMMDD.log`.

## Open the firewall

Clients need TCP port `2222` (`Common.SSHPort`). A working ping does not mean that the port is open; a blocked port typically shows on the client as `dial tcp ...: connect: no route to host`. With `firewalld` (RHEL, Rocky Linux, Fedora):

```console
% sudo firewall-cmd --permanent --add-port=2222/tcp
% sudo firewall-cmd --reload
% sudo firewall-cmd --list-ports
```

The script [firewalld-dserver-port.sh](../examples/firewalld-dserver-port.sh.example) does the same. For other firewalls (nftables, ufw, ...) add an equivalent rule.

# Make the users' SSH keys readable

`dserver` runs as user `dserver`, which cannot read `/home/USER/.ssh/authorized_keys`, so at first nobody can log in. For this reason `dserver` first looks for a user's public keys in its cache directory, in `/var/run/dserver/cache/USER.authorized_keys`.

The script [update_key_cache.sh](../examples/update_key_cache.sh.example) copies the keys of all users below `/home` there and removes the cache files of users whose `authorized_keys` is gone. Run it periodically, either with the example timer (every 30 minutes) or from your configuration management:

```console
% sudo install -m 0755 examples/update_key_cache.sh.example /var/run/dserver/update_key_cache.sh
% sudo install -m 0644 examples/dserver-update-keycache.service.example /etc/systemd/system/dserver-update-keycache.service
% sudo install -m 0644 examples/dserver-update-keycache.timer.example /etc/systemd/system/dserver-update-keycache.timer
% sudo systemctl daemon-reload
% sudo systemctl start dserver-update-keycache.service
% sudo systemctl enable --now dserver-update-keycache.timer
```

The example units expect the script in `/var/run/dserver`; see [Persistent locations](#persistent-locations).

# Delete old log files

`dserver` writes one log file per day and never deletes old ones. The script [prune_dserver_logs.sh](../examples/prune_dserver_logs.sh.example) deletes the `*.log` files in `/var/run/dserver/log` that are older than seven days. The example timer runs it daily:

```console
% sudo install -m 0755 examples/prune_dserver_logs.sh.example /var/run/dserver/prune_dserver_logs.sh
% sudo install -m 0644 examples/dserver-prune-logs.service.example /etc/systemd/system/dserver-prune-logs.service
% sudo install -m 0644 examples/dserver-prune-logs.timer.example /etc/systemd/system/dserver-prune-logs.timer
% sudo systemctl daemon-reload
% sudo systemctl enable --now dserver-prune-logs.timer
```

# Use the clients

Use the clients as shown in the [Quick Start](quickstart.md) and the [Examples](examples.md).

# Monitor it

Run the Nagios check [check_dserver.sh](../examples/check_dserver.sh.example) locally on each server, for example through NRPE:

```console
% ./check_dserver.sh
OK: All fine at localhost:2222 :-)
```

The script runs `/usr/local/bin/dtailhealth --server localhost:2222`. Its exit status is `0` (OK), `1` (WARNING, for example when `--server` is missing) or `2` (CRITICAL), as Nagios expects. `dtailhealth` trusts unknown host keys without asking. A server whose host key has changed is CRITICAL unless you pass `--trustChangedHostKeys`.

# Upgrade it

Clients and servers must both be DTail 5.x (protocol 5, shown by `--version`), so upgrade them together.
