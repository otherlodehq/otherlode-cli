# Changelog

This file records every notable change to the CLI, in the
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) format.

## [Unreleased]

### Added

- **A command for each route of the server's read API**, named after the
  route's operation, such as `list-never-hit`. `--namespace` selects a
  service in a namespace. A command prints the server's JSON on stdout.
- **A read key from `OTHERLODE_READ_KEY` or `--key-stdin`**, never from an
  argument. The CLI never prints the key and sends it only to the server in
  `OTHERLODE_SERVER_URL`.
- **`--wait`** asks again on a `202`, `429` or `503`, for up to 10 minutes.
- **`--json`** writes an error as one JSON object on stderr.
- **Exit codes** that tell a usage error, a refused key, an answer to retry, a
  scope too large and an unknown service apart. The README lists them.

[Unreleased]: https://github.com/otherlodehq/otherlode-cli/commits/master
