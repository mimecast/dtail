DTail
=====

![DTail](docs/images/title.png "DTail")

[![License](https://img.shields.io/github/license/mimecast/dtail)](https://www.apache.org/licenses/LICENSE-2.0.html) [![Go Report Card](https://goreportcard.com/badge/github.com/mimecast/dtail)](https://goreportcard.com/report/github.com/mimecast/dtail) [![Hits-of-Code](https://hitsofcode.com/github/mimecast/dtail)](https://www.vbrandl.net/post/2019-05-03_hits-of-code/) ![GitHub issues](https://img.shields.io/github/issues/mimecast/dtail) ![GitHub forks](https://img.shields.io/github/forks/mimecast/dtail) ![GitHub stars](https://img.shields.io/github/stars/mimecast/dtail)

DTail (distributed tail) is a DevOps tool written in Go. It follows (tails), cats and greps log files on many machines at once, including gzip and zstd compressed files, and it can run distributed MapReduce aggregations over them.

The server, `dserver`, runs on every machine whose logs you want to read. The clients `dtail` (follow), `dcat` (cat), `dgrep` (grep) and `dmap` (MapReduce) connect to many servers concurrently; `dtailhealth` checks the health of one server.

Clients and servers talk SSH, which handles authentication and encryption. Per-user rules in the server configuration limit which files a user may read, and a `dserver` built with Linux ACL support also checks the user's file system permissions (see the [Installation Guide](docs/installation.md)).

On a terminal, `dtail` lets you change the filter or switch to a MapReduce query while it runs, and `dmap` without a query opens a query builder. Every client can also read local files without a `dserver` (serverless mode).

![DTail](docs/images/dtail.gif "Example")

For more, see the [usage examples](docs/examples.md) or the [DTail post on the Mimecast Engineering Blog](https://medium.com/mimecast-engineering/dtail-the-distributed-log-tail-program-79b8087904bb).

Installation and Usage
======================

* [Quick Start](docs/quickstart.md): install DTail, start a `dserver` and run the first commands
* [Usage Examples](docs/examples.md)
* [DTail Documentation](docs/README.md): all documents

More
====

* [How to contribute](CONTRIBUTING.md)
* [Code of conduct](CODE_OF_CONDUCT.md)
* [Licenses](docs/licenses.md)

Credits
=======

* DTail was created by **Paul Buetow** *<pbuetow@mimecast.com>*
* Thank you [Mimecast](https://www.mimecast.com) for supporting this open-source project.
* Thank you to **Vlad-Marian Marian** for creating the DTail (dog) logo.
* The Gopher was generated at https://gopherize.me
