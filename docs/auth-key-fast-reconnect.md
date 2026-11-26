# Auth-Key Fast Reconnect

## What it is

With a YubiKey (or another key that needs a touch), every DTail connection costs one touch. With many servers, you touch the key once per server, one after the other.

Auth-key fast reconnect saves those touches after the first connection:

1. The first connection authenticates the normal way (SSH agent, YubiKey).
2. Over that session the client registers a local public key with `dserver`, which keeps it in memory only.
3. Later connections offer the local key first and are accepted without a touch.
4. When `dserver` no longer knows the key (after a restart or expiry), the client falls back to the normal authentication and registers the key again.

The local key does not need to be in `authorized_keys`.

## How to use it

The feature is on by default on both sides. A client only needs a local key pair that does not require a touch, by default `~/.ssh/id_rsa` and `~/.ssh/id_rsa.pub`:

```console
% ssh-keygen -t rsa -f ~/.ssh/id_rsa   # once, if there is none
% dtail --servers server1,server2 --files /var/log/app.log   # touch once per server
% dtail --servers server1,server2 --files /var/log/app.log   # no touch
```

A key file with a passphrase is loaded only when `DTAIL_KEY_PASSPHRASE` holds the passphrase.

To use another key:

```console
% dcat --auth-key-path ~/.ssh/dtail_fast --servers server1 --files /etc/hostname
```

If there is no `.pub` file next to the key, nothing is registered, and the client says so only at debug log level.

To turn the feature off, use `--no-auth-key` on a client, or set `Server.AuthKeyEnabled: false` on a `dserver`.

## Client options

| Flag | Config key | Default | Meaning |
| --- | --- | --- | --- |
| `--auth-key-path FILE` | `Client.AuthKeyPath` | `~/.ssh/id_rsa` | The private key offered first; `FILE.pub` is registered. |
| `--key FILE` | | | Deprecated alias of `--auth-key-path`. If both are given, `--auth-key-path` wins and the client warns. |
| `--no-auth-key` | `Client.AuthKeyDisable` | `false` | Turns the feature off. |

| Environment variable | Meaning |
| --- | --- |
| `DTAIL_AUTH_KEY_PATH` | The auth-key path. |
| `DTAIL_SSH_PRIVATE_KEYFILE_PATH` | Legacy name, used only when `DTAIL_AUTH_KEY_PATH` is not set. |

The path is taken from the first of these that is set: the flag, `DTAIL_AUTH_KEY_PATH`, `DTAIL_SSH_PRIVATE_KEYFILE_PATH`, `Client.AuthKeyPath`, `~/.ssh/id_rsa`.

When no path can be determined (no home directory and nothing configured), the client turns the feature off with a warning. Set `DTAIL_AUTH_KEY_PATH` in that case.

`dtailhealth` never registers a key. It accepts `--no-auth-key`, which has no effect, so existing check scripts keep working.

## Server options

| Key | Default | Meaning |
| --- | --- | --- |
| `Server.AuthKeyEnabled` | `true` | Accept key registrations and cached keys. |
| `Server.AuthKeyTTLSeconds` | `86400` (24 h) | How long a cached key stays valid. Registering it again renews it. A value of `0` or less means the default. |
| `Server.AuthKeyMaxPerUser` | `5` | Cached keys per user; beyond that, the oldest is dropped. A value of `0` or less means the default. |

```json
{
  "Server": {
    "AuthKeyEnabled": true,
    "AuthKeyTTLSeconds": 86400,
    "AuthKeyMaxPerUser": 5
  }
}
```

The job users (`DTAIL-SCHEDULE`, `DTAIL-CONTINUOUS`) and the health user (`DTAIL-HEALTH`) authenticate by password and cannot use auth keys.

## Troubleshooting

| Symptom | Cause |
| --- | --- |
| Every connection still needs a touch | There is no `FILE.pub` next to the auth key, the feature is off on one side, or `dserver` restarted in between. |
| `AUTHKEY registration failed` (client warning) with the reason `feature disabled` | `Server.AuthKeyEnabled` is `false` on that server. |
| A touch again after a day without connecting to a server | The cached key expired (`AuthKeyTTLSeconds`). Every connection registers the key again, so the next one is fast again. |

## Security notes

* `dserver` never writes a cached key to disk. A restart drops all of them.
* A key can only be registered over a session that is already authenticated. That includes a session authenticated by a cached auth key, and every connection registers the key again.
* The cached key is a delegated credential. Whoever holds the private key can connect as that user to every `dserver` that still caches it, and read what that user may read there. Protect the key file (mode `0600`).
* Removing the user's normal key from `authorized_keys` does not remove a cached auth key. It stays valid until it expires (24 h after its last registration by default) or `dserver` restarts. Because each connection renews it, a key that connects at least once per TTL does not expire until `dserver` restarts.
* A server caches at most `AuthKeyMaxPerUser` keys per user.

In effect, the feature adds the key to the user's `authorized_keys` for as long as it keeps connecting within the TTL. Where that revocation window is not acceptable, restart `dserver` after revoking a key, or turn the feature off.

## See also

* Design, sequences and source files: [dev/auth_key_fast_reconnect.md](dev/auth_key_fast_reconnect.md)
* [Server Configuration Guide](./server-configuration.md)
