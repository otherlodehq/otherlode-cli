# Changelog

This file records every notable change to the CLI, in the
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) format.

## [Unreleased]

## [0.1.1] - 2026-12-29

### Added

- **`list-hit-elsewhere`** names your other services that ran a method, or any method of a class.
- **`--class-contains`** on most lists keeps the class names that hold your text, in any letter case.
- **A line on stderr counts the code that a list of findings leaves out**, such as `not listed in this scope: 3 with counts behind, 2 without evidence`. In JSON, the same counts are in `held_back`.
- **`NOTES` in `list-services`** names the findings whose counts are behind, with `--include findings`.

### Changed

- **`whoami` prints the server it reads**, in a terminal.

- **A `404` for a service or an environment that Otherlode doesn't track says so.** It no longer tells you to check the name. An unknown environment or version points to a command that shows the service's own.

## [0.1.0] - 2026-12-23

### Added

- **A command for each route of the server's read API**, named after the
  route's operation, such as `list-never-hit`. `--namespace` selects a
  service in a namespace. A command prints the server's JSON on stdout, or a
  table when stdout is a terminal. A table's `NOTES` column names the fields
  that weaken what a row says or withhold the claim.
- **Lines about missing rows** on stderr, when an answer is one page of many,
  a call graph is cut off, rows are left out because their dates or history
  can't be trusted, or an instance hasn't listed all its dependencies yet.
- **A read key from `OTHERLODE_READ_KEY` or `--key-stdin`**, never from an
  argument. The CLI never prints the key and sends it only to the server in
  `OTHERLODE_SERVER_URL`.
- **`--wait`** asks again on a `202`, `429` or `503`, for up to 10 minutes.
- **`--json`** prints the server's JSON in a terminal too, writes an error as
  one JSON object on stderr, and writes nothing else there.
- **Exit codes** that tell a usage error, a refused key, an answer to retry, a
  scope too large and an unknown service apart.
- **Archives for Linux, macOS and Windows**, on x86-64 and ARM64, with a
  SHA-256 list and a signed record of the build.
- **A skill for coding agents**, which Claude Code also installs as a plugin.

[Unreleased]: https://github.com/otherlodehq/otherlode-cli/compare/v0.1.1...HEAD
[0.1.1]: https://github.com/otherlodehq/otherlode-cli/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/otherlodehq/otherlode-cli/releases/tag/v0.1.0
