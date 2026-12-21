# otherlode-cli

A command-line client for [Otherlode](https://otherlode.dev), a hosted
service that finds dead code in running applications.

The CLI has one command per read API route, such as `list-never-hit`.
`--namespace` selects the namespaced route. A command sends read-only GET
requests to the server and prints the JSON it answers with on stdout.

`otherlode help` lists the commands, `otherlode help <command>` describes the
flags of one, and `otherlode version` prints the version. Flags go after the
command. An underscore in a command or flag name reads as a hyphen, so
`list_never_hit` and `--class_prefix` work. This page writes the hyphen.

## Connect to the server

Give the CLI a read key in the environment:

```sh
export OTHERLODE_READ_KEY=otl_...
otherlode whoami
```

| Variable | Meaning |
| --- | --- |
| `OTHERLODE_READ_KEY` | The read key. |
| `OTHERLODE_SERVER_URL` | The server. The default is `https://app.otherlode.dev`. |

`OTHERLODE_SERVER_URL` takes `https`, or `http` to a loopback address such as
`http://localhost:4320`. Over `https` the CLI follows `HTTPS_PROXY` and
`NO_PROXY`. Over `http` it never uses a proxy.

The CLI takes no key as an argument, since an argument shows in the process
list. To keep the key out of the environment as well, pipe it to the CLI:

```sh
echo "$KEY" | otherlode whoami --key-stdin
```

A key is at least 32 characters, from letters, digits and `-_+/=.`. The CLI
never prints it. If a server's answer or error repeats the key, the CLI
replaces it with `[key removed]`. A usage error doesn't repeat the value you
typed, in case the value is a key.

## Flags every command takes

| Flag | Effect |
| --- | --- |
| `--key-stdin` | Read the key from the first line of stdin, and ignore `OTHERLODE_READ_KEY`. |
| `--wait` | Ask again when the server answers `202`, `429` or `503`. |
| `--json` | Write errors as JSON, and write nothing else to stderr. |

An empty value is a usage error for every flag that takes text, so an unset
variable in a script can't widen what you read. Leave `--namespace` out for a
service with no namespace. Write a boolean as `--routed=false`, and a value
that starts with a dash as `--flag=-value`.

### Waiting

With `--wait`, the CLI waits as long as the server's `Retry-After` asks, or 5
seconds when it gives none, and asks again. It prints a line to stderr each
time, such as `otherlode: rate limit exceeded; retrying in 9 s`. It gives up
after 10 minutes, and at once when the server asks for a longer wait than the
time left.

### Errors

Without `--json`, an error is a line on stderr, such as
`otherlode: unauthorized (HTTP 401)`, and often a second line that says what to
do next.

With `--json`, stderr is empty when the command works. When it fails, stderr
holds one JSON object and nothing else:

```json
{"status":429,"error":"rate limit exceeded","retry_after_seconds":7,"last_failed_at":null}
```

`status` is 0 when no HTTP answer came. `last_failed_at` is set on a `202` when
the last refresh of the scope failed.

Each request has a 90 second limit. Ctrl-C ends a command, and a second one
ends it even when its output is blocked.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | The request worked. |
| 1 | Any other failure: a server error, no answer, a redirect, an answer that is cut off or is not JSON, an answer over 64 MiB, or a failed write to stdout. |
| 2 | A usage error, such as a bad flag, key or server URL, or the server answered `400`. |
| 3 | The server refused the key: `401` or `403`. |
| 4 | Try again later: `202`, `429` or `503`. |
| 5 | The read is too large or too slow: `422` or `504`. Read a scope that a snapshot serves. |
| 6 | The server answered `404`: it does not know the service. |
| 130 | Ctrl-C ended the command. |
| 141 | The reader of stdout closed the pipe, as in `otherlode list-services \| head`. SIGPIPE ended the process. |
| 143 | SIGTERM ended the command. |

## Build from source

You need Go 1.26 or later.

```sh
go build ./cmd/otherlode
./otherlode version
```

The second command prints `otherlode 0.1.0-SNAPSHOT`.
