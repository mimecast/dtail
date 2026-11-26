DTail Read Permissions
======================

`Server.Permissions` decides which files each SSH user may read from a `dserver`. This page has the details; the [Server Configuration Guide](./server-configuration.md) has the short version.

## The rule list

```json
"Permissions": {
  "Default": [
    "readfiles:^/var/log/.*$"
  ],
  "Users": {
    "jamesblake": [
      "readfiles:!^/var/log/secret/.*$",
      "readfiles:^/var/log/.*$"
    ]
  }
}
```

| Key | Default | Meaning |
| --- | --- | --- |
| `Permissions.Default` | `["^/.*"]` | The rules for every user without an entry of their own. |
| `Permissions.Users` | *(none)* | Maps a user name to a rule list. A user's list replaces `Default`; it does not add to it. |

`Default` stays `["^/.*"]`, every file the operating system permissions allow (see below), when the configuration file has no `Permissions`, or a `Permissions` object without a `Default` key. So always set `Default` explicitly.

A user with an empty rule list (`"Default": []`, or an empty list of their own) gets no session at all: `dserver` rejects the user with `empty set of permission, user won't be able to open any files`. An empty `Default` therefore also locks out `dserver`'s own jobs and `dtailhealth`, as their users have no entry of their own.

## How a rule is evaluated

A rule has the form `[readfiles:][!]<regex>`.

| Part | Meaning |
| --- | --- |
| `readfiles:` | The permission type. It is optional: a bare regex means the same. |
| `!` | Makes the rule a deny rule. Without it the rule allows. |
| `<regex>` | Go `regexp` syntax, unanchored unless it uses `^` or `$`. |

* Deny wins. The list is checked in order, and the first deny rule that matches rejects the path, whatever allow rules come before or after it.
* A path that no allow rule matches is denied.
* A rule whose regex does not compile makes every check that reaches it fail.
* The operating system's permissions apply as well: the user needs read access to the file. In a build without Linux ACL support (the `linuxacl` build tag, set by `DTAIL_USE_ACL=yes make build`), it is the user `dserver` runs as that needs it.

## What the regex is matched against

A rule is matched against the absolute path with all symlinks resolved. Write rules for the real path, not for a symlink to it.

A rule matches the path as a string, not the file itself. On a file system that ignores case or Unicode normalization (ext4 with casefold, vfat, CIFS, macOS), `/var/log/SECRET/x` is the same file as `/var/log/secret/x`, but it passes the deny rule `!^/var/log/secret/`. Use case-insensitive rules there: `!(?i)^/var/log/secret/`.

## Paths with a newline

A path that contains a newline, in the file name or in a directory name above it (after symlinks are resolved), can never be read, whatever the rules say. The read fails with `read: no permission to read file`, and the path listing offers neither the path nor a directory with such a name.

The reason: in a rule, `.` matches no newline and `$` matches only at the end of the path. The deny rule `!^/var/log/secret/.*$` would not match `/var/log/secret/a<newline>b`, while the allow rule `^/var/log/` would. Anyone able to create such a name below a denied directory could have it read past the deny rule. With such paths refused, rules never need to account for newlines.

## Journal targets

A journal target is a string such as `journal:nginx.service`. A rule must match the whole string, including the `journal:` prefix:

```json
"readfiles:^journal:.*\\.service$"
```

Write the `readfiles:` prefix or start the regex with `^`. A bare rule `journal:nginx\\.service` is read as a rule of the unknown type `journal` and never matches.

### The unit must be one literal unit name

The rule that matched a target must cover exactly what `journalctl -u` reads. So the unit name must:

* consist of ASCII letters, digits and `:-_.\@`, be at most 255 bytes long and not start with `-`;
* end in an explicit type: `.service`, `.socket`, `.timer`, `.scope`, `.mount`, `.automount`, `.swap`, `.target`, `.path` or `.device`;
* have a non-empty instance if it is an instance unit, such as `getty@tty1.service`.

| Refused target | Why |
| --- | --- |
| `journal:ssh*.service` | `journalctl` would expand the glob over all units. |
| `journal:sshd` | `journalctl` would read it as `sshd.service`. |
| `journal:system.slice` | A slice reads every unit in it. |
| `journal:getty@.service` | A template, not a unit. |

A refused target is reported as `read: unable to read file`, after the permission check. A deny rule such as `"readfiles:!^journal:sshd\\.service$"` therefore cannot be bypassed by spelling the target differently.

### What a deny rule on a unit does not cover

* Messages about the unit that other units logged. They stay readable through those units: PID 1's messages in `journal:init.scope`, coredump reports under the `systemd-coredump@...service` unit, and a user's units under `user@UID.service`. Deny those too where that matters.
* Aliases. `journalctl -u` does not resolve them, so name the canonical unit. On Debian and Ubuntu, `sshd.service` is an alias of `ssh.service`, so a deny rule on `sshd\\.service` protects nothing there.

## Jobs bypass the rules

`dserver`'s own scheduled and continuous jobs run as the internal users `DTAIL-SCHEDULE` and `DTAIL-CONTINUOUS`. The rules do not apply to them: they read whatever their job configuration names, including paths with a newline. See [Scheduled and continuous jobs](./scheduled-jobs.md).

## Path completion

The interactive path completion of the clients asks `dserver` to list a directory. The same rules limit what the listing shows:

* Files: only those the user may read.
* `journal:` units: only those the user may read.
* Directories: shown when an allow rule can match some path below them, unless a deny rule already matches the directory path itself.

Whether a deny rule hides the directory name `secret` in `/var/log`:

| Deny rule | Hides `secret`? |
| --- | --- |
| `!^/var/log/secret/` | Yes. |
| `!^/var/log/secret/.*$` | Yes: it matches `secret/` and everything below it. |
| `!^/var/log/secret/.+$` | No: `.+` needs a character after the `/`. |
| `!^/var/log/secret/.*\.log$` | No: it matches only files below it. |
| `!^/var/log/[^/]*$` | No: it covers only the files directly in `/var/log`; subdirectories stay reachable. |

To hide a directory, write a deny rule that matches the directory path itself. This affects only the listing: files that a deny rule matches are denied either way, and at most the directory's name shows.

* An unanchored allow rule such as `\.log$` makes every directory listable that the operating system lets `dserver` read.
* A directory the user may not list looks the same as one that does not exist.
* A `..` in the typed path removes the directory before it without looking at it (as `filepath.Clean` does), so it does not reveal whether that directory exists.
* `Server.PathCompletionDisable: true` turns the listing off. A listing request is then answered with `probe: path listing disabled`.

The developer note [dev/probe.md](dev/probe.md) describes the exact matching, the limits and the logging of the listing.
