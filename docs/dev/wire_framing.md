# Wire framing of the server-to-client stream

The bytes a server sends to a client in a DTail session (over SSH, or in-process in serverless mode) are a sequence of frames. This note describes how frames are delimited and escaped, how control frames are told apart from log lines, and how protocol 5 handles clients of other versions.

Code:

- `internal/protocol/framing.go`: `Framing`, escaping and decoding.
- `internal/protocol/wire.go`: `Framing.EncodeLine`, `Framing.EncodeMessage` and `LineEncoder`, the server's per-line hot path. `LineEncoder` escapes the constant header fields once per line writer, so a typical escaped line frame costs fewer instructions than the unescaped `EncodeLine` of protocol 4.1, which also allocated its line number string.
- `internal/protocol/control_frames.go`: control frames (`EncodeControl`, `CutControl`, `IsControlMessage`).
- `internal/protocol/capabilities.go`: capability constants.
- `internal/protocol/progress.go`: the `.syn progress` frame; its mailbox in the session output is `internal/handlers/output_progress.go`.
- `internal/handlers/session_framer.go`: `sessionFraming` and the framing of control messages (`readServerMessage`).
- `internal/handlers/line_writer.go`, `protocol_formatter.go`: line frames. `protocol.TerminalFraming` lends the frame layout to serverless terminal output, which is never sent as frames.
- `internal/handlers/serverhandler.go`: `sessionOutputBufferMaxBytes`, the session's output buffer cap.
- `internal/clients/handlers/basehandler.go`, `maprhandler.go`, `healthhandler.go`: decoding and the first-frame check on the client.

## Frames

Each frame ends with `protocol.MessageDelimiter`, the single byte `0xAC`. A frame body is one of:

- `REMOTE|host|percent|line number|source id|content`: a log line (`protocol.Framing.EncodeLine`);
- `SERVER|host|message` or `AGGREGATE|host|data`: a server message or a MapReduce aggregate (`protocol.Framing.EncodeMessage`);
- an untagged payload: a log line in plain mode;
- a marked control frame: a hidden control message starting with `.` (for example `.syn capabilities ...`, `.syn close connection`, the probe answer `.syn probe <id> <base64>` from [probe.md](./probe.md), or the read progress `.syn progress bytes=... total=...` from [read_progress.md](./read_progress.md)), or an `AUTHKEY OK` / `AUTHKEY ERR ...` reply.

Since protocol 5, every frame of every session, from the first one on, is written in `protocol.EscapedControlFraming`: escaped bodies and marked control frames. Nothing is negotiated (see "Protocol 5: one framing"). In the client-to-server direction only the version changed: `protocol 5.0 base64 <base64 of the command>;` (`protocol.ProtocolCompat`, `commandFrame` in `internal/clients/handlers/basehandler.go`).

A `SERVER` frame that carries a diagnostic (a missing file, the glob cap, a protocol version mismatch, a long line that was split, ...) holds the diagnostic as the server's logger formats it, for example `WARN|1016-141259|user@host|Unable to read file(s), check server logs`. It is produced with `logging.WarnMessage` or `logging.ErrorMessage`, which log the message at its level but return its text whatever the server's `--logLevel`. So a dserver running with `--logLevel error` or `none` still tells the client. A server message without text (`""` or `"\n"`) is never framed, in any output mode.

## Why the body must be escaped

`0xAC` is `¬` truncated to one byte. It is also a UTF-8 continuation byte and occurs in every character whose code point is `0x2C` modulo 64: `¬` (C2 AC), `€` (E2 82 AC), `Ь` (D0 AC), `Ĭ`, `Ŭ` and about 1/64 of all CJK characters (for example `丬`, E4 B8 AC). With the unescaped framing of protocol 4.1 and earlier, a client split a log line, group key or aggregate value containing such a character at that byte, lost the byte, and printed two broken lines (or failed to parse an aggregate).

## Escaping

`protocol.EscapedControlFraming` escapes two bytes in every frame body, header fields included:

- `0xAC` (the delimiter) becomes `FF 01`;
- `0xFF` (the escape byte) becomes `FF 02`.

All other bytes are written unchanged. `0xFF` never occurs in valid UTF-8, so a UTF-8 frame without `0xAC`, in particular every ASCII frame, is written byte for byte, and the escaped stream contains `0xAC` only as the delimiter. `Framing.DecodeFrame` returns frames that contain no `0xFF` as they are, without copying. Malformed escape sequences are kept verbatim.

Escaping and decoding take time linear in the body length, however many bytes need escaping. The escaper (`escapeScanner`) tracks the positions of the next `0xAC` and the next `0xFF` separately and searches again only for the kind it just escaped, so every byte is scanned at most once per kind. Before escaping a long body, `writeEscaped` counts the bytes to escape (two vectorised `bytes.Count` passes), grows the frame buffer once to the exact escaped length and writes the escaped body into it. A dense 1 MiB body therefore costs one allocation of its escaped size (at most 2 MiB); a body without either byte costs the two counts and one copy. An earlier version searched the rest of the body for both bytes at every escape and took about 50 s for one 1 MiB line of `0xFF`, which stalled the session.

## Control frames

Hidden messages and `AUTHKEY` replies are control messages: the client acts on them instead of printing them. Before control frames were marked, with `--plain` they were untagged frames just like log lines, and the client could only recognise them by their content. As a result, every log line starting with `.` vanished from `--plain` server-mode output, and so did lines like `AUTHKEY OK` (also with surrounding blanks or as `SERVER|x|AUTHKEY OK`). Worse, a log line could forge a control message: `.syn close connection` made the client acknowledge the close and count the session as complete, `.syn command failed x` added a failed command (and so, for `dcat` and `dgrep`, exit status 2), and `.syn capabilities ...` added capabilities. Serverless mode printed all of them.

`protocol.EscapedControlFraming` removes the ambiguity. Besides escaping every body, it starts the body of every control frame with the marker `FF 03` (`Framing.EncodeControl`). Any other frame is just its escaped body.

Escaping turns every `0xFF` of a body into `FF 02`, so no escaped body starts with `FF 03`. Payload therefore cannot forge the marker, and a frame without it is payload whatever it contains. The client cuts the marker off before decoding (`Framing.CutControl`); a decoded body may well start with the bytes `FF 03`.

The client (`frameKind` in `internal/clients/handlers/basehandler.go`) handles marked frames as hidden messages or `AUTHKEY` replies, ignores other marked frames (from newer servers), and prints every unmarked frame. MapReduce sessions never take a marked frame for aggregate data. The server marks every hidden message and every `AUTHKEY` reply, in plain and REMOTE line format alike. Line frames, server messages and aggregates carry no marker, so the per-line hot path only escapes.

A new hidden message needs no capability as long as older clients may ignore it. `.syn progress` ([read_progress.md](./read_progress.md)) was added to protocol 5 that way; the session output takes it from a mailbox of its own, ahead of payload (`outputCoordinator.postProgress`).

## Escaped frames and the output buffer cap

Escaping turns each `0xAC` and `0xFF` of a body into two bytes. The frame of a maximum-length line made of these bytes is therefore almost twice its raw size, and so is the line writer batch holding it. `OutputBufferMaxBytes` is only required to be at least `MaxLineLength + 128 KiB`, which is sized for unescaped frames. So every client session (`ServerHandler`) raises its own output buffer cap to at least `2 * MaxLineLength + 128 KiB` (`escapedOutputBufferMaxBytes`, `sessionOutputBufferMaxBytes`); a larger configured cap is kept. Health sessions send only a few short frames and keep the configured cap. Every valid configuration keeps working, and the memory a session may hold for a slow client stays bounded, at most one maximum-length line more than configured.

If a batch still does not fit (it cannot with the frames dserver writes, since the 64 KiB of the reserve cover the escaped line header), the read reports it instead of dropping it silently. The client gets the warning `Dropped output too large for the session output buffer` and the failed-command reason `output: too large for the session output buffer` (`protocol.CommandFailureOutputTooLarge`, not a file read failure). This holds on every read path, including the private reader of a shared follow session after its eviction: the hub passes the error to `readhub.Session.ReportFailure`, and the read command reports it as its own read loop does.

## Protocol 5: one framing

Protocol 4.1 negotiated the framing per session: `.ack framing escaped-v1` and `.ack framing control-v1` as the client's first two commands, unescaped or escape-only framing otherwise, and a server that held back its frames until the framing was settled. Protocol 5 (`protocol.ProtocolCompat`) drops all of that, since a peer of another protocol version is rejected anyway.

1. The server encodes its capabilities frame (`.syn capabilities ...`) when the session handler is built, and holds it as the session framer's first pending output (`sessionFramer.queueFirstFrame`), which the output reads before any queue. Payload, MapReduce messages and other server messages travel through different queues and could otherwise overtake it. It is the first frame of a client session and, like every frame after it, a marked control frame in `EscapedControlFraming`. dserver and the in-process serverless server send the same frames (`sessionFraming` in `internal/handlers/session_framer.go`). The server never waits for a client request before it sends a frame.
2. The client handlers for `dcat`, `dgrep`, `dtail` and `dmap` (`NewClientHandler`, `NewMaprHandler`) decode every frame in `EscapedControlFraming` and send no framing request; their first command frame is their first real command (for example `AUTHKEY` or `.ack input begin`). They check the session's first frame (`baseHandler.checkFirstFrame`). It must be a marked capabilities frame; the frame may list no capability, as only runtime properties such as `journal-v1` are advertised. Otherwise the server is of an older protocol version: the client reports `unsupported DTail server: not a protocol 5.0 server (no capabilities frame first); please update DTail server` and sets status 1, even if the server then sends a normal close handshake. Some protocol 4.1 servers count unknown `.ack` commands as completed work and close before queued reads run; treating them as unsupported avoids reporting an empty result as success. Such a server's unmarked capabilities frame is not printed. Its other frames, such as its version mismatch error, are printed as unmarked payload.
3. The health check (`dtailhealth`, client and server `HealthHandler`) uses the same framing. The server's health handler sends no capabilities frame, so the health client does not check the first frame.
4. Every client session uses the escaped output buffer cap (see above); health sessions keep the configured one.

### Clients of another protocol version

The server rejects every command frame of another protocol version (`commandDispatcher.rejectProtocolVersion`). It sends the mismatch error once per session. Further frames of another version get no error message, and none at all once the session is closing. `protocolCodec.handleProtocolVersion` tells the session handler which kind of client sent the frame (`mismatchedClient`):

- Older clients: protocol major version 4 or lower, an unparsable version, or no `protocol` prefix at all (v1.x clients frame commands as `%s;`). dserver keeps their session open (`ServerHandler.versionRejected`) until the client exits or `IdleSessionTimeoutS`. Their error gets a trailing newline for protocol 2 and 3 clients, and none for v1.x clients, as before. Clients that retry reconnect a few seconds after a session ended (v1.x to v3 `dtail`, and v3 `dmap` in tail mode without an outfile, after 2 s), so ending the session would make them reconnect in a loop, each time with a full SSH handshake and server log lines. This was observed with pre-protocol-5 4.1 builds of this fork (3ea4784) against a protocol 5 dserver that ended the session: their `dtail` reconnected about every 3 s until stopped, and their `dcat` and `dmap` exited 1. With the session kept open, every such client, released ones included, waits after the mismatch error until `IdleSessionTimeoutS` or until the user stops it.
- The health handler keeps only clients of protocol 3 and lower (and of unparsable or missing versions) open (`HealthHandler.versionRejected`). `dtailhealth` does not reconnect, so a 4.x `dtailhealth` gets its session ended at once and its check fails.
- A frame of any other version (a future one, or another 5.x minor version) ends the session without the close handshake, once the session is idle (`closeWithoutHandshake`). The server flushes the error and closes the session, with no `.syn close connection` and no wait for an acknowledgement, because such a client may frame differently and cannot be relied on to acknowledge the close. Clients that check for the close handshake treat this as cut short: `dcat` and `dgrep` exit 1, a scheduled job counts a transport failure, and `dtailhealth` reports CRITICAL.

An older client cannot decode protocol 5 framing. Every such client, released 4.x and 3.x and older ones included, gets the mismatch error (`... does not match client protocol version '...', please update DTail client`), possibly after some unreadable output, because the capabilities frame is sent before the server knows the client's version. Avoiding that would delay every session's first frame. It is accepted, since upgrading the client is the fix either way. The pre-protocol-5 4.1 builds of this fork (such as 3ea4784) print the marked capabilities frame as payload (the bytes `FF 03` followed by `.syn capabilities ...`) and report `unsupported DTail server: missing capability escaped-framing-v1; please update DTail server` before the mismatch error. Released 4.x clients (such as v4.3.4) have no such check.

## Order of SESSION acknowledgements

Handling a command may wait for output. A `SESSION START` acknowledges its spec only once the acknowledgement queue has room; the session reader drains that queue meanwhile.

The session reader sends payload before server messages. A `SESSION START`/`UPDATE` acknowledgement, ok or error, still goes ahead of queued payload as soon as that does not split a frame (`tryReadSessionAckFirst`, `outputManager.atRecordBoundary`). An ok acknowledgement also goes ahead of all output of the workload it acknowledges (`sessionAckGate` in `internal/handlers/session_ack_gate.go`). Before the workload's commands are dispatched, its generation is held:

- its payload stays queued (`outputManager.tryRead` stops at its first entry);
- its server and MapReduce messages (for example one `Unable to read file(s)` message per missing file, or failure reports) are deferred in order;
- the hold ends when the reader has taken the acknowledgement from its own queue (`sessionAcks`).

So no acknowledgement waits behind the session output buffer on a slow link (the client waits 2 s for it). This includes the error acknowledgement of a rejected update while the running workload fills the buffer. An ok acknowledgement means the workload is active. A frame already begun is finished first; the rest of a replaced generation is stale and dropped. A workload that fails to start releases its hold on the input goroutine and gets an error acknowledgement. The deferred messages are transient, about three per read command of the spec.

Two cases end a session without blocking the command input goroutine:

- An unknown command or failed map query that is the session's only command starts the session's shutdown, whose flush waits for the output, on a goroutine of its own (`ServerHandler.finishUserCommand`). The client's close acknowledgement is then handled at once instead of after the 5 s acknowledgement timeout.
- A command frame the server rejects before any handler ran (a frame that does not decode, an invalid `timeout N` prefix, or options that do not parse) admits no command, so no command finishes. When it leaves the session without work (no other command, pending read, open input batch or `SESSION`), it starts the same shutdown the same way (`ServerHandler.frameRejected`), right after its error and failure report, instead of leaving the session open until `IdleSessionTimeoutS`. A health session (`HealthHandler.frameRejected`) does so for any rejected frame.

## Tests

- `integrationtests/utf8_framing_test.go`: server mode versus serverless for `dcat` (plain and REMOTE frames), `dgrep` (REMOTE frames) and `dmap` on `€`, `Ь`, `¬` and `丬`, a `dtail` follow of such lines, and 1 MiB lines of only `0xAC`, only `0xFF` and only `€` at the default `OutputBufferMaxBytes`.
- `integrationtests/plain_control_frames_test.go`: `--plain` `dcat` and `dgrep` in server mode versus serverless on lines such as `.hidden`, `.syn close connection`, `.syn command failed x` and `AUTHKEY OK` (with exit status 0), and a `dtail --plain` follow that continues after them.
