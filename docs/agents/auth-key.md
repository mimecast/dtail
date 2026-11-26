# Auth-Key Fast Reconnect

Agent notes, indexed in [AGENTS.md](../../AGENTS.md). A section named in quotes (see "Wire Framing") is another file of this directory; the index maps the names to files. Update this file with the code it describes.

Auth-key fast reconnect is enabled by default. The client can register a public key with `dserver` over an already-authenticated session, and subsequent connections can use this in-memory key before falling back to normal SSH auth. Any authenticated session can register a key, also one that logged in with a cached auth key (`handleAuthKeyCommand` in `internal/handlers/serverhandler.go` does not check how the session authenticated), and the client registers again on every connection (`ServerConnection.registerAuthKey`), which refreshes the TTL.

**Technical Details:**
- Client sends `AUTHKEY <base64-pubkey>` command during session setup (the public key is read from `<auth-key-path>.pub`)
- Server stores keys in memory, per user, with TTL and max-keys limits
- SSH `PublicKeyCallback` checks in-memory auth-key store before `authorized_keys`
- If fast-path auth misses (restart/expiry/mismatch), normal SSH auth is used automatically
- `dtailhealth` never registers a key (`clients.NewHealthClient` sets `NoAuthKey`; its `--no-auth-key` flag is accepted without effect), and the server's health handler ignores `AUTHKEY` (`HealthHandler.ignoreAuthKey`) instead of ending the session as an unknown command, which reported a healthy server CRITICAL whenever the auth key's `.pub` existed. Either side alone fixes it, so mixed old/new protocol 5 versions work

**Config and Flags:**
- Client flag: `--auth-key-path` (default `~/.ssh/id_rsa`)
- Client flag: `--no-auth-key` (disable feature)
- Client env: `DTAIL_AUTH_KEY_PATH` (primary env alias for auth key path; takes precedence over `DTAIL_SSH_PRIVATE_KEYFILE_PATH`)
- Client env: `DTAIL_SSH_PRIVATE_KEYFILE_PATH` (legacy alias; used only when `DTAIL_AUTH_KEY_PATH` is not set)
- Env var precedence (highest to lowest): CLI flag → `DTAIL_AUTH_KEY_PATH` → `DTAIL_SSH_PRIVATE_KEYFILE_PATH`
- Server config: `AuthKeyEnabled` (default `true`)
- Server config: `AuthKeyTTLSeconds` (default `86400`)
- Server config: `AuthKeyMaxPerUser` (default `5`)


## Options

- Client: `--auth-key-path`, `--no-auth-key`
- Client config: `Client.AuthKeyPath`, `Client.AuthKeyDisable`
- Client env: `DTAIL_AUTH_KEY_PATH` (takes precedence over `DTAIL_SSH_PRIVATE_KEYFILE_PATH`)
- Client env: `DTAIL_SSH_PRIVATE_KEYFILE_PATH` (legacy; used only when `DTAIL_AUTH_KEY_PATH` is unset)
- Server config: `Server.AuthKeyEnabled`, `Server.AuthKeyTTLSeconds`, `Server.AuthKeyMaxPerUser`
