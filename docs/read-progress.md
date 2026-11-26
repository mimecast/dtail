Read progress of `dcat`, `dgrep` and `dmap`
==========================================

Reading a lot of logs takes a while. To show how far it got, every `dserver` reports how many bytes of its files it has read so far, and the client adds up the reports of all servers. Serverless mode reports progress the same way.

You can see the progress in two places: in the `STATS` lines the client logs by default, or in `PROGRESS` lines on stderr with `--progress`.

## In the `STATS` lines

While at least one server reports progress, the client adds the progress fields to its `STATS` lines. These are logged at level `info` every 3 seconds, but only when something changed. Their fields are sorted by name:

```console
CLIENT|workstation01|INFO|STATS:STATS|bar=[######--------------]|bytes=1288490188|cgocalls=0|connected=2|connected%=100|cpu=8|eta=35s|files=3/10|goroutines=31|new=0|progress=1.20GiB/4.00GiB|progress%=30.0|rate=85.30MiB/s|reporting=2/2|servers=2|throttle=0|total=4294967296
```

`--quiet` and `--plain` turn the `STATS` lines off. Serverless mode logs at level `warn` by default, so add `--logLevel info` to see them there. The statistics printed when you press Ctrl-C include the progress fields too.

## On stderr with `--progress`

Use `--progress` when the `--plain` output goes to a file or another program. The client then writes `PROGRESS` lines to stderr, so stdout keeps only the data. `--quiet` and `--plain` do not affect them.

```console
% dgrep --servers serverlist.txt --files '/var/log/app/*.log.gz' --regex ERROR \
    --plain --progress > errors.txt
PROGRESS|bar=[######--------------]|progress%=30.0|progress=1.20GiB/4.00GiB|rate=85.30MiB/s|eta=35s|files=3/10|reporting=2/2|bytes=1288490188|total=4294967296
...
PROGRESS|bar=[####################]|progress%=100.0|progress=4.00GiB/4.00GiB|rate=86.10MiB/s|eta=0s|files=10/10|reporting=2/2|bytes=4294967296|total=4294967296
```

A `PROGRESS` line is written every second in which the progress changed. The fields are in a fixed order, with the bar first. When all sessions have ended, the client writes one final line, unless the last line already showed the final numbers.

Interactive sessions (`--interactive-query`, an interactive `dtail`, the `dmap` query builder) write no `PROGRESS` lines; their `STATS` lines still carry the progress.

## The fields

| Field | Meaning |
|---|---|
| `bar` | The percentage as 20 cells, one `#` per 5% read. All `?` until a server reports. |
| `progress%` | The percentage read, or `unknown` until a server reports. |
| `progress` | Bytes read and bytes in total, in IEC units (KiB, MiB, GiB, ...). |
| `rate` | Bytes read per second over the last 15 seconds, or `unknown` until it can be measured. |
| `eta` | The time left at that rate, or `unknown` while the rate is unknown. |
| `files` | Files whose read has ended, and files to read in total. |
| `reporting` | Servers that have reported progress, and servers in total. |
| `bytes`, `total` | Bytes read and bytes in total, as plain numbers for scripts. |

## How bytes are counted

* A compressed file counts with its compressed size on disk.
* A log that is still being written to can grow while it is read. The read goes on to the end it finds, and the total grows with the file.
* Once the read of a file has ended, the file counts as fully read, with the bytes actually read as its size.
* When `--max` or an error ends a read early, the unread rest of the file is taken off the total. So the final line says 100%, and `bytes` shows what was really read: a `--max 1` grep of a 1 GB file ends at about 1 MiB of 1 MiB.

Failures still show up as before, in the exit status and in `WARN` lines. See [exit-statuses.md](./exit-statuses.md).

## When the numbers look odd

* **The percentage goes down.** Every entry of `--files` is a read command of its own and adds its files to the total when it starts. With several entries the total can still grow in the first moments.
* **`reporting` is lower than the number of servers.** The total does not yet include the files of the servers that have not reported.
* **The final line says `reporting=0/N`.** No server reported progress. A `dserver` that is too old to report progress sends nothing, and neither does one that read no file because none matched or none was permitted.

## What has no progress

`journal:` units and stdin have no known size, and `dtail` following files has no end, so none of them report progress.

The wire format and the implementation are described in [dev/read_progress.md](dev/read_progress.md).
