# Changelog

This file records every notable change to the CLI, in the
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) format.

## [Unreleased]

### Added

- **Commands for the server's read API.** There is one command per read API
  route, named after its operation ID in kebab case, such as
  `list-never-hit`. `--namespace` selects the namespaced route.
  `otherlode help` lists them and `otherlode help <command>` describes the
  flags of one. A command checks its flags and then stops with
  an error, since the HTTP client is not built yet. It sends no request.

[Unreleased]: https://github.com/otherlodehq/otherlode-cli/commits/master
