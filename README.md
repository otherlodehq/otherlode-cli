# otherlode-cli

A command-line client for [Otherlode](https://otherlode.dev), a hosted
service that finds code your running applications never use. It reads what
Otherlode found about your services and prints it as a table in a terminal,
and as JSON for scripts, CI jobs and coding agents. It only reads, and changes
nothing on the server.

```sh
otherlode list-never-hit --service shop --environment prod --limit 20
```

There is one command for each route of Otherlode's
[read API](https://otherlode.dev/docs/server/api).

## Install

Download the archive for your system from the
[latest release](https://github.com/otherlodehq/otherlode-cli/releases/latest)
and put the `otherlode` binary on your `PATH`. With Go 1.26 or later, you can
also run:

```sh
go install go.otherlode.dev/cli/cmd/otherlode@latest
```

[Get started](docs/site/start.md#install) lists the archives and shows how to
check one.

## Get started

An admin of your tenant creates a key with the **Read** scope in the web app.
See [Manage API keys](https://otherlode.dev/docs/server/api-keys). Put the key
in the environment, check that it works, and read a service:

```sh
export OTHERLODE_READ_KEY=otl_...
otherlode whoami
otherlode list-services
otherlode get-report --service shop
```

`otherlode help` lists the commands, and `otherlode help <command>` describes
the flags of one.

## Documentation

| Page | What it covers |
| --- | --- |
| [Get started](docs/site/start.md) | Installing the command, setting a key, a first read. |
| [Commands](docs/site/commands.md) | Which command answers which question, and the common flags. |
| [Read the output](docs/site/output.md) | The columns of a table, and the lines about missing rows. |
| [Use it in a script](docs/site/scripts.md) | JSON, `--wait`, errors and exit codes. |
| [Configuration](docs/site/configuration.md) | The environment variables, `--key-stdin`, servers and proxies. |
| [Teach a coding agent](docs/site/coding-agents.md) | The skill, and its Claude Code plugin. |

## Work on the CLI

It uses only the Go standard library. Before you commit, run:

```sh
gofmt -l .
go vet ./...
go test ./...
```

`go build ./cmd/otherlode` builds the command from a checkout.
`scripts/release.sh X.Y.Z` cuts a release, and `--dry-run` only checks that it
could.
