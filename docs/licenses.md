Licenses
========

DTail is licensed under the [Apache License 2.0](../LICENSE). It uses these third-party libraries, which the Go toolchain downloads at build time and which are not part of this repository:

## DataDog zstd compression library

Not used in a build with `DTAIL_NO_ZSTD` (build tag `nozstd`).

* URL: https://github.com/DataDog/zstd
* License: [Simplified BSD](../LICENSE.DataDog.zstd)

## Go supplementary modules

`golang.org/x/crypto`, `golang.org/x/sys` and `golang.org/x/term`.

* URL: https://cs.opensource.google/go/x
* License: BSD 3-Clause (see the `LICENSE` file of each module)
