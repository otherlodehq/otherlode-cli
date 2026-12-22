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
| `--json` | Print the server's JSON in a terminal too, write an error as JSON, and write nothing else to stderr. |
| `--key-stdin` | Read the key from the first line of stdin, and ignore `OTHERLODE_READ_KEY`. |

## Read the output

In a terminal, a command prints a table:

```console
$ otherlode list-never-hit --service checkout --limit 5
KIND    FIRST KNOWN       LOCATION     CLASS            METHOD  OUTCOMES  CONDITION       DESCRIPTOR
method  2026-12-22 03:02  Legacy.kt:5  com.acme.Legacy  apply   -         -               ()V
method  2026-12-22 03:02  Legacy.kt:7  com.acme.Legacy  audit   -         -               ()V
method  2026-12-22 03:02  Legacy.kt:6  com.acme.Legacy  helper  -         -               ()V
method  2026-12-22 03:02  Legacy.kt:9  com.acme.Legacy  notify  -         -               ()V
branch  2026-12-22 03:02  Pay.kt:12    com.acme.Pay     charge  taken     mode == "card"  ()V

As of 2026-12-22 03:02 UTC. Watched since 2026-12-22 03:02 UTC.
otherlode: 5 of 8 rows shown; for the next page, use --offset 5
```

A table shows the main fields of each row, and `-` where the server sent no
value. A column that would be empty in every row can be left out. Times are in
UTC. `OUTCOMES` names the outcomes of a condition that the finding is about:
`fall_through` is the condition being true, and `taken` is it being false.

`KIND` says what a row is about. A `method` row is about the whole method. A
`branch` row is about only the outcomes shown, and the method itself may well
run. In `list-unreached-clusters`, a root of kind `untaken_outcome` is the same:
its method did run, and the outcome shown never did.

Read `NOTES`, and any word in brackets after an outcome, before you delete code.
They name the API fields that qualify what a row says or withhold the claim
altogether, such as `claim_withheld`, `counts_behind` or `generated_by=enum`. A
row with 0 hits and one of those may be code that runs. `recorded_hit` and
`call_recorded` mean that it did run. The API reference describes each field,
and explains [when zero hits is not a
finding](https://otherlode.dev/docs/server/api#when-zero-hits-is-not-a-finding).

`DESCRIPTOR` tells two methods of one name apart. It is the exact text that
`--method-descriptor` takes, in quotes:

```sh
otherlode list-method-call-edges --service checkout \
  --class com.acme.Legacy --method-name apply --method-descriptor '()V'
```

`get-report` prints one line for each value, with the length in place of a
list. The endpoint modules that were off, and the frameworks whose endpoints
Otherlode can't account for, follow in tables of their own.

When stdout is a pipe or a file, a command prints the server's JSON, with every
field. `--json` prints it in a terminal too. A script needs no flag to get
JSON, and the [API reference](https://otherlode.dev/docs/server/api) describes
the fields.

### Missing rows

When an answer leaves rows out, the CLI says so on stderr, in a terminal and in
a pipe. The exit code is still 0. `--json` turns these lines off.

| Line | What to do |
| --- | --- |
| `50 of 312 rows shown; for the next page, use --offset 50` | Page with `--offset`, or raise `--limit`, which is 50 unless you set it. |
| `100 of 640 methods shown; for more, raise --budget` | Raise `--budget` of `get-graph-closure`, up to 2000. |
| `the graph starts from 2 of 5 roots; for the next roots, use --offset 2` | Page through the roots of `get-graph-closure` with `--offset`. |
| `7 methods or outcomes left out because their dates or history can't be trusted` | Read [Capped dates](https://otherlode.dev/docs/server/dates#capped-dates). |
| `2 instances have not listed all their dependencies yet, so rows can be missing` | Treat the list as incomplete. A library that isn't in it may still be in use. See [dependencies](https://otherlode.dev/docs/server/api#get-servicesservicedependencies). |

## Wait for an answer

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

## Teach a coding agent to use it

This repo has a skill that shows a coding agent how to find the right command,
read the answer and check a finding before it changes code. The agent runs the
`otherlode` command, so install the CLI and set `OTHERLODE_READ_KEY` first.

In Claude Code, install it as a plugin:

```
/plugin marketplace add otherlodehq/otherlode-cli
/plugin install otherlode@otherlode
```

For another agent, use the [skills](https://github.com/vercel-labs/skills)
installer, which needs Node.js:

```sh
npx skills add otherlodehq/otherlode-cli --skill otherlode
```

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
