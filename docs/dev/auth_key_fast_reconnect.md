# Auth-key fast reconnect

Auth-key fast reconnect avoids a YubiKey (or other agent) touch on every connection. After a normal login, the client registers a local public key with dserver, and later connections authenticate with that key from dserver's memory. This note covers the design and the code; the user guide (flags, configuration, security) is [auth-key-fast-reconnect.md](../auth-key-fast-reconnect.md).

Code:

- `internal/authkey/authkeystore.go`: the server's in-memory key store.
- `internal/ssh/server/publickeycallback.go`: the server's SSH public key check.
- `internal/handlers/serverhandler.go`: the `AUTHKEY` command (`handleAuthKeyCommand`).
- `internal/ssh/client/authmethods.go`: the client's signer order.
- `internal/clients/connectors/serverconnection.go`: the client's registration.

## Design

- One auth method. The client offers all its keys through a single `gossh.PublicKeys` auth method, with the local auth key first. If the server rejects it, the SSH library moves on to the next signers (fallback keys, then the agent or YubiKey) without user interaction.
- The server keeps registered keys in memory only. They are lost when dserver restarts; nothing is written to disk.
- A key can only be registered over an authenticated session. That includes a session that logged in with a cached key (`handleAuthKeyCommand` in `internal/handlers/serverhandler.go` does not check how the session authenticated), and every connection registers again. So a cached key that connects at least once per TTL stays valid until dserver restarts.
- The protocol addition is one command, `AUTHKEY <base64-pubkey>`, sent over the existing session.

## How a connection goes

First connection (slow path):

1. The client collects its signers in one `gossh.PublicKeys` auth method: the key at `--auth-key-path` (default `~/.ssh/id_rsa`), then configured fallback paths, then the SSH agent, then the remaining default key paths.
2. The server's `PublicKeyCallback` gets the local key. It is neither in the in-memory store nor in `authorized_keys` (or the per-user authorized keys cache), so the server rejects it.
3. The SSH library tries the next signers and reaches the agent. The YubiKey signs, the server finds that key in `authorized_keys`, and authentication succeeds.
4. Once the session is up, and before any DTail command is dispatched, the client reads `<authKeyPath>.pub` and sends `AUTHKEY <base64-pubkey>`.
5. The server calls `authkey.Store.Add(user, pubkey)` and answers `AUTHKEY OK`.

Later connections (fast path): the client offers the same signers, local key first. `PublicKeyCallback` finds the key in the store and authentication succeeds at once, with no YubiKey touch.

After a dserver restart or once the key expired, the local key is rejected, the agent key succeeds as on the first connection, and the client registers the local key again.

The client sends `AUTHKEY` on every connection unless the feature is disabled. Registering a known key again replaces the old entry with a fresh TTL.

## Server

### Key store

`authkey.Store` is a thread-safe per-user cache of SSH public keys: a `map[string][]authKeyEntry` guarded by a mutex, with one entry per key holding the `gossh.PublicKey` and its registration time. Each dserver has exactly one store; there is no package-level singleton.

- `Add(user, pubKey)` removes an existing entry for the same key and adds the key with a fresh TTL. Beyond the per-user limit, the oldest entries are dropped.
- `Has(user, pubKey)` is true only for a key that has not expired.
- `Remove(user, pubKey)` deletes one key.
- Expiry is lazy: `Add`, `Has` and `Remove` first prune the user's expired entries. There is no background reaper.
- A TTL or per-user limit of 0 or less means the default: 24 h and 5 keys.

### Public key callback

`NewPublicKeyCallback` connects the store to the SSH handshake. The callback first refuses invalid user names and the password-only users (`DTAIL-HEALTH`, `DTAIL-SCHEDULE`, `DTAIL-CONTINUOUS`).

With `AuthKeyEnabled`, it then checks the in-memory store; a hit authorizes the connection at once and logs `Authorized by in-memory auth key store`. A miss falls through to the file-based check, which reads the configured `AuthorizedKeysPath`, else the per-user cache `<CacheDir>/<user>.authorized_keys`, else `~/.ssh/authorized_keys`. With the feature disabled, only the file-based check runs.

### `AUTHKEY` command

`handleAuthKeyCommand` runs inside an authenticated session, like every command. It answers `AUTHKEY OK` or `AUTHKEY ERR <reason>`:

| Reason | Cause |
| --- | --- |
| `feature disabled` | `Server.AuthKeyEnabled` is `false`. |
| `unsupported user` | The session user is a password-only user. |
| `missing public key` | No key was sent. |
| `invalid base64` | The payload does not decode. |
| `invalid public key` | The decoded blob is not an SSH public key. |
| `internal key store unavailable` | The server has no store. |

Both replies are marked control frames (see [wire_framing.md](./wire_framing.md)), so a log line reading `AUTHKEY OK` is never mistaken for one.

## Client

### Signer order

The client uses one auth method, `gossh.PublicKeys(signers...)`, built by `collectKnownHostsSigners`. The signers come in this order:

1. the auth key path (`--auth-key-path`, default `~/.ssh/id_rsa`);
2. configured fallback key paths. They come before the agent because an agent with many keys could use up the server's authentication attempts before a known-good key is tried;
3. all SSH agent keys, or only the one chosen with `--agentKeyIndex` (a YubiKey usually shows up here);
4. the default key paths `~/.ssh/id_rsa`, `~/.ssh/id_dsa`, `~/.ssh/id_ecdsa` and `~/.ssh/id_ed25519`.

A key found twice (same public key) is offered once. Because all signers belong to one auth method, Go's SSH client moves on to the next signer when one is rejected; that is the fallback.

### Registration

`ServerConnection.registerAuthKey` runs on every connection once the SSH session is up and before the DTail commands are dispatched, unless the feature is disabled. `sendAuthKeyRegistrationCommand` reads `<authKeyPath>.pub`, takes the base64 key blob from its first line that is neither blank nor a `#` comment, and sends `AUTHKEY <base64>`.

The client handler consumes the reply and never prints it (`internal/clients/handlers/basehandler.go`). `AUTHKEY OK` is logged at DEBUG, `AUTHKEY ERR <reason>` as the warning `AUTHKEY registration failed`. Registration is best effort; a failure does not affect the session. A missing, unreadable or invalid `.pub` file, or an auth key path that could not be resolved, is logged at DEBUG and skipped.

### Configuration

- Server settings: `internal/config/server.go` (`AuthKeyEnabled`, `AuthKeyTTLSeconds`, `AuthKeyMaxPerUser`).
- Client flags: `internal/cli/authkeyflags.go` (`--auth-key-path`, and the deprecated `--key`) and `internal/cli/client.go` (`--no-auth-key`).
- Client settings: `internal/config/client.go` (`AuthKeyPath`, `AuthKeyDisable`; `defaultAuthKeyPath` builds `<home>/.ssh/id_rsa`).
- Environment variables and precedence: `internal/config/initializer.go` (`resolveSSHKeyPath`, `setupConfig`).

## dtailhealth

`dtailhealth` never registers an auth key: `clients.NewHealthClient` sets `NoAuthKey`. The health user authenticates by password, and dserver refuses keys for it. `dtailhealth` still accepts `--no-auth-key`, which has no effect, and has no `--auth-key-path` flag (`cmd/dtailhealth/main.go`).

Older `dtailhealth` binaries sent `AUTHKEY` before their health command whenever the auth key's `.pub` file existed. The health handler treated it as an unknown command and ended the session, so a healthy server was reported CRITICAL unless `--no-auth-key` was given. Both sides are now fixed, and either fix is enough: a current `dtailhealth` works against an older protocol 5 dserver, and a current dserver ignores `AUTHKEY` in health sessions (no reply, no registration, `HealthHandler.ignoreAuthKey`).
