DTail Testing Guide
===================

DTail has unit tests, integration tests, and a Docker setup for trying a farm of DTail servers by hand. Run all commands below from the top-level source directory.

## Lint and vet

Run both before a release. `make lint` needs `golangci-lint` on `PATH`; to use another binary, set `GOLANGCI_LINT`, e.g. `GOLANGCI_LINT=$HOME/go/bin/golangci-lint make lint`.

```console
% make lint
% make vet
```

## Unit tests

```console
% make test
```

This clears the Go test cache and runs `go test -race -shuffle=on -timeout 30m ./...`: every package, with the race detector and in random order. A failing package does not stop the others; the target fails at the end. The integration tests skip themselves in this run.

## Integration tests

The integration tests run the compiled DTail binaries as a user would, so the binaries must be built from the current code. Rebuild after every code change, or you test the old code. This target cleans, rebuilds and runs only the integration tests:

```console
% make test-integration
```

To run them together with the unit tests, build first and set `DTAIL_INTEGRATION_TEST_RUN_MODE`:

```console
% make clean && make build
% DTAIL_INTEGRATION_TEST_RUN_MODE=yes make test
```

To run them without a rebuild, or only some of them, call `go test` directly:

```console
% DTAIL_INTEGRATION_TEST_RUN_MODE=yes go test -v --race -count=1 ./integrationtests
% DTAIL_INTEGRATION_TEST_RUN_MODE=yes go test --race -count=1 -run 'TestDCat' ./integrationtests
```

The interactive tests (`integrationtests/interactive_*_test.go`, the `dmap` query builder tests and a few `:reload` tests in other files) drive `dtail` and `dmap` on a pseudo terminal. They need `python3` on `PATH` and fail without it.

The test servers listen on local ports from 4242 up. To run the suite twice on one machine at the same time, e.g. from two git worktrees, give one run another base with `DTAIL_INTEGRATION_TEST_PORT_BASE=5241` (its ports then start at 5242).

![testing](images/testing.gif "Integration tests")

## Testing by hand with DTail servers in Docker

You need:

* a running Docker;
* all DTail binaries, built with `make build`;
* a `dserver` binary that runs on the base image of `docker/Dockerfile` (currently `fedora:42`). The image copies your local `dserver` in, so it must be a Linux binary whose glibc is compatible with that image.

### Build the server image

```console
% make -C docker
```

This generates the SSH key pair `docker/id_rsa_docker`, copies `dserver` and `integrationtests/mapr_testdata.log` into the build context, and builds the image `dserver:develop`.

### Start the servers

`spinup` starts 10 containers; set `NUM_INSTANCES` for another number, e.g. `make -C docker spinup NUM_INSTANCES=3`.

```console
% make -C docker spinup
% docker ps
CONTAINER ID   IMAGE             COMMAND                  ...   PORTS                    NAMES
3873f7e69620   dserver:develop   "/usr/local/bin/dser…"   ...   0.0.0.0:2232->2222/tcp   dserver-serv9
...
b34e05f33deb   dserver:develop   "/usr/local/bin/dser…"   ...   0.0.0.0:2223->2222/tcp   dserver-serv0
```

The containers `dserver-serv0` to `dserver-serv9` listen on the local ports 2223 to 2232. `spinup` writes them to `docker/serverlist.txt`.

### Connect to the servers

`docker/Makefile` has a target for each client (`dtail`, `dgrep`, `dcat`, `dmap`, ...) that connects to all containers as the user `paul` with the generated key. For example, to follow the `dserver` logs of all containers:

```console
% make -C docker dtail
```

### Stop the servers

Pass the same `NUM_INSTANCES` as to `spinup`, if you changed it.

```console
% make -C docker spindown
```
