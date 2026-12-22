# otherlode-cli

A command-line client for [Otherlode](https://otherlode.dev), a hosted
service that finds code your running applications never use. It reads what
Otherlode found about your services and prints it as JSON, for scripts, CI
jobs and coding agents. It only reads, and changes nothing on the server.

```sh
otherlode list-never-hit --service shop --environment prod --limit 20
```

There is one command for each route of Otherlode's
[read API](https://otherlode.dev/docs/server/api), and the JSON on stdout is
the server's answer.

## Install

Build it from a checkout. You need Go 1.26 or later.

```sh
go build ./cmd/otherlode
./otherlode version
```

The second command prints `otherlode 0.1.0-SNAPSHOT`. Move the `otherlode`
binary to a folder on your `PATH`, so that the commands below work as written.

## Get started

An admin of your tenant creates a key with the **Read** scope in the web app.
See [Manage API keys](https://otherlode.dev/docs/server/api-keys). Put the key
in the environment and check that it works:

```sh
export OTHERLODE_READ_KEY=otl_...
otherlode whoami
```

Then list your services, and read one:

```sh
otherlode list-services
otherlode get-report --service shop
```

`otherlode help` lists the commands, and `otherlode help <command>` describes
the flags of one.

## Write a command

Flags go after the command. `otherlode list_never_hit --class_prefix=...` works
too, since an underscore in a command or flag name reads as a hyphen.

Add `--namespace` for a service that has one, and leave the flag out for a
service that doesn't. An empty value such as `--namespace ""` is an error for
every flag that takes text, so that an unset variable in a script can't widen
what you read.

Write a boolean as `--routed=false`, and a value that starts with a dash as
`--flag=-value`.

Every command also takes these flags:

| Flag | Effect |
| --- | --- |
| `--wait` | Ask again when the server isn't ready or refuses for now: `202`, `429` or `503`. |
| `--json` | Write an error as JSON, and write nothing else to stderr. |
| `--key-stdin` | Read the key from the first line of stdin, and ignore `OTHERLODE_READ_KEY`. |

### Wait for an answer

The server answers `202` while it works out a result, and `429` over its rate
limit. With `--wait`, the CLI waits as long as the server's `Retry-After` asks,
or 5 seconds when it gives none, and asks again. It prints a line to stderr
each time, such as `otherlode: rate limit exceeded; retrying in 9 s`. It gives
up after 10 minutes, or at once when the server asks for a longer wait than the
time left.

Each request has a limit of 90 seconds, with or without `--wait`. Ctrl-C ends a
command. If its output is blocked, a second Ctrl-C ends it.

## Errors

An error is a line on stderr, such as `otherlode: unauthorized (HTTP 401)`,
often followed by a line that says what to do next.

With `--json`, stderr is empty when the command works. When it fails, stderr
holds one JSON object and nothing else:

```json
{"status":429,"error":"rate limit exceeded","retry_after_seconds":7,"last_failed_at":null}
```

`status` is 0 when no HTTP answer came. `last_failed_at` is set on a `202` when
the server's last attempt to work out the result failed.

### Exit codes

| Code | Meaning |
| --- | --- |
| 0 | The request worked. |
| 1 | Any other failure: a server error, no answer, a redirect, an answer that is cut off or is not JSON, an answer over 64 MiB, or a failed write to stdout. |
| 2 | A usage error, such as a bad flag, key or server URL, or the server answered `400`. |
| 3 | The server refused the key: `401` or `403`. |
| 4 | Try again later: `202`, `429` or `503`. |
| 5 | The read is too large or too slow: `422` or `504`. Read [a scope that Otherlode keeps ready](https://otherlode.dev/docs/server/how-it-works#which-scopes-have-a-snapshot), such as one environment with no version and no seen-within window. |
| 6 | The server answered `404`: it does not know the service. |
| 130 | Ctrl-C ended the command. |
| 141 | The reader of stdout closed the pipe, as in `otherlode list-services \| head`. SIGPIPE ended the process. |
| 143 | SIGTERM ended the command. |

## Keep the key private

The CLI takes no key as an argument, because other users of a machine can see
arguments in the process list. To keep the key out of the environment as well,
pipe it in:

```sh
echo "$KEY" | otherlode whoami --key-stdin
```

The CLI never prints the key. If a server's answer or error repeats it, the CLI
prints `[key removed]` in its place. A usage error doesn't repeat the value you
typed, in case that value is a key.

A key is at least 32 characters, from letters, digits and `-_+/=.`.

## Use another server or a proxy

`OTHERLODE_SERVER_URL` names the server. The default is
`https://app.otherlode.dev`. It takes `https`, or `http` to a loopback address
such as `http://localhost:4320`, and no path.

Over `https` the CLI follows `HTTPS_PROXY` and `NO_PROXY`. Over `http` it never
uses a proxy.

## Work on the CLI

It uses only the Go standard library. Before you commit, run:

```sh
gofmt -l .
go vet ./...
go test ./...
```
