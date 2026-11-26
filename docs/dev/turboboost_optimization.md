# Channel-less read path (formerly "turbo boost")

How DTail reads files and hands lines to the output, and where that design came from. It started as an opt-in "turbo boost" mode next to a channel-based pipeline. Today it is the only read path, so there is nothing to switch on. To measure it:

```bash
make benchmark-quick
```

## Background (historical)

The original `dgrep` passed lines through a pipeline of buffered channels: `rawLines chan *bytes.Buffer` (capacity 100) for lines read from the file, and a `lines` channel (capacity 100) for line objects sent to the client. Under high throughput the fixed buffers blocked, and the goroutine hand-offs and channel operations cost CPU and allocations.

The channel-less path replaced this with direct calls. It was first gated by `DTAIL_CHANNELLESS_GREP` and `DTAIL_OPTIMIZED_READER`, later on by default with `DTAIL_TURBOBOOST_DISABLE` and `Server.TurboBoostDisable` to turn it off. All of these are gone, and so is the channel-based code. DTail ignores the environment variable and an old `TurboBoostDisable` config key. `examples/dtail.schema.json` does not list the removed key, so schema validation reports it as unknown.

## How it works now

- `line.Processor` (`internal/io/line/processor.go`) is the interface a reader calls for each line: `ProcessLine`, `Flush` and `Close`.
- `DirectLineProcessor` (`internal/handlers/line_writer.go`) implements it for read commands. It passes each line to the active writer (`DirectWriter` for serverless output, `NetworkWriter` for a client connection) and flushes when a file read ends. MapReduce queries use the `Processor` in `internal/mapr/aggregate` instead (`readCommand.makeProcessor`).
- `ReadFile.Start` (`internal/io/fs/readfile_processor_optimized.go`) reads the file and filters lines with the regex inline, in the same goroutine.
  - Snapshot reads (`dcat`, `dgrep`, `dmap`) use a `bufio.Scanner` that starts in a pooled buffer of 1 MiB + 1 byte. Its token limit is max(MaxLineLength + 1, 1 MiB + 1 byte), so with the default MaxLineLength of 1 MiB it never grows.
  - Follow reads (`dtail`) read into a pooled 64 KiB buffer.
  - In both, a line longer than MaxLineLength is cut into pieces of exactly MaxLineLength bytes.
