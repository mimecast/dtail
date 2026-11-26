DTail Documentation
===================

New to DTail? Start with the [Quick Start](quickstart.md), then look at the [examples](examples.md).

## Using DTail

| Document | Content |
|----------|---------|
| [Quick Start](quickstart.md) | Install, start a `dserver`, run the first commands |
| [Usage Examples](examples.md) | `dtail`, `dcat`, `dgrep`, `dmap`, serverless mode |
| [Client Connections](client-connections.md) | Config file, SSH keys, host keys, timeouts, client logs |
| [Exit Statuses](exit-statuses.md) | What the exit statuses of the clients mean |
| [Read Progress](read-progress.md) | `--progress` and the progress fields of `dcat`, `dgrep` and `dmap` |
| [Query Language](querylanguage.md) | The SQL-like MapReduce language |
| [Log Formats](logformats.md) | Log formats for MapReduce queries, writing your own |
| [Interactive Mode](interactive-query.md) | Changing a running session, Tab completion, the `dmap` query builder |
| [Interactive Mode Reference](interactive-query-reference.md) | Every command, flag, key and session rule of the interactive mode |
| [Control Channel](agent-control.md) | `--control json`: the interactive features for programs and agents |

## Running dserver

| Document | Content |
|----------|---------|
| [Installation](installation.md) | Build options, `systemd` service, key cache, monitoring |
| [Server Configuration](server-configuration.md) | Read permissions, limits, journal reads, shared reads, scheduled jobs |
| [Read Permissions](read-permissions.md) | How the `readfiles` rules are evaluated |
| [Scheduled Jobs](scheduled-jobs.md) | Scheduled and continuous MapReduce jobs, failures and retries |
| [Auth-Key Fast Reconnect](auth-key-fast-reconnect.md) | Faster authentication on repeated connections |

## Developing DTail

| Document | Content |
|----------|---------|
| [Testing](testing.md) | Unit and integration tests, the Docker test fleet |
| [Licenses](licenses.md) | Licenses of DTail and its dependencies |
| [`dev/`](dev/) | Design notes: [wire framing](dev/wire_framing.md), [probe command](dev/probe.md), [read progress](dev/read_progress.md), [log format parsers](dev/logformat_probes.md), [auth-key internals](dev/auth_key_fast_reconnect.md), [profiling](dev/profiling.md), [PGO](dev/pgo_implementation.md) ([command details](dev/pgo_commands_detail.md)), [integration test layout](dev/refactoring_guide.md), [turboboost read path](dev/turboboost_optimization.md), [early optimization history](dev/performance_optimization_summary.md) |
| [`agents/`](agents/) | Detailed sections of [`AGENTS.md`](../AGENTS.md), one file per subsystem, written for coding agents |
| [`skill/`](skill/dtail/SKILL.md) | The `dtail` agent skill: using, querying, running and developing DTail |
| [`reports/`](reports/) | Dated reports: [performance plan](reports/performance-plan-2026-09-15.md), upstream benchmarks of [2026-09-23](reports/upstream-benchmark-2026-09-23.md) and [2026-11-11](reports/upstream-benchmark-2026-11-11.md), raw evidence in [`reports/benchmarks/`](reports/benchmarks/) |
| [`tapes/`](tapes/) | VHS scripts behind the GIFs in [`images/`](images/); `make gifs` re-renders them |
