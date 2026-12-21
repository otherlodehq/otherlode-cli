# otherlode-cli

A command-line client for [Otherlode](https://otherlode.dev), a hosted
service that finds dead code in running applications.

`version` and `help` work. The CLI also has one command per read API route,
such as `list-never-hit`; `--namespace` selects the namespaced route.
`otherlode help` lists them, and `otherlode help <command>` describes the flags
of one.

The HTTP client is not built yet, so these commands check their flags and then
stop with an error. No command contacts the server.

## Build from source

You need Go 1.26 or later.

```sh
go build ./cmd/otherlode
./otherlode version
```

The second command prints `otherlode 0.1.0-SNAPSHOT`.
