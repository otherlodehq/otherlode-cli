---
title: Use it in a script
description: How to get JSON, wait for an answer that isn't ready, and tell one failure from another by its exit code.
order: 40
---

## Get JSON

When stdout is a pipe or a file, a command prints the server's JSON, so a script needs no flag. The [API reference](/docs/server/api) describes the fields.

```sh
otherlode list-never-hit --service shop --environment prod --limit 5000 > never-hit.json
```

`--json` does the same in a terminal. It also keeps stderr empty when the command works, and turns an error into one JSON object. Use it when a program reads stderr. Compare `total` with the rows you got, because `--json` also hides the [line about missing rows](output#missing-rows).

To count findings, read `total` and ask for one row:

```sh
otherlode list-never-hit --service shop --environment prod --kind method --limit 1 --json | jq .total
```

A total of 0 can also mean that Otherlode is still waiting for counts, as after a deploy. In a CI check, read `held_back` too, which `list-never-hit`, `list-never-loaded`, `list-endpoints` and `list-dependencies` answer:

```sh
otherlode list-never-hit --service shop --environment prod --wait --json > never-hit.json
jq -e '.held_back != null and .held_back.counts_behind == 0' never-hit.json
```

`jq` exits with 1 when the list isn't settled, so the step fails and you can run it again later. `held_back` is `null` when the read isn't from a [scope that Otherlode keeps ready](/docs/server/how-it-works#which-scopes-have-a-snapshot).

## Wait for an answer

The server answers `202` or `503` while it can't give a result yet, and `429` over its [rate limit](/docs/server/api#rate-limit). With `--wait`, the command waits as long as the server asks, or 5 seconds when it doesn't say, and asks again. It prints a line to stderr each time, such as `otherlode: rate limit exceeded; retrying in 9 s`.

It gives up after 10 minutes, or at once when the server asks for a longer wait than the time left. Give a CI step that uses it a longer timeout than that.

Each request has a limit of 90 seconds, with or without `--wait`.

## Errors

An error is a line on stderr, such as `otherlode: unauthorized (HTTP 401)`, often followed by a line that says what to do next. With `--json`, it is one object:

```json
{"status":429,"error":"rate limit exceeded","retry_after_seconds":7,"last_failed_at":null}
```

`status` is 0 when no HTTP answer came. `last_failed_at` is set on a `202` when the server's last attempt to work out the result failed.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | The request worked. |
| 1 | Any other failure: a server error, no answer, a redirect, an answer that is cut off or isn't JSON, an answer over 64 MiB, or a failed write to stdout. |
| 2 | A usage error, such as a bad flag, key or server address, or the server answered `400`. |
| 3 | The server refused the key: `401` or `403`. |
| 4 | Try again later: `202`, `429` or `503`. |
| 5 | The read is too large or too slow: `422` or `504`. Read [a scope that Otherlode keeps ready](/docs/server/how-it-works#which-scopes-have-a-snapshot), such as one environment with no version and no number of days. |
| 6 | The server answered `404`: it doesn't know the service, the environment or the version, or it doesn't track [the service](/docs/server/scope#your-plan-tracks-a-fixed-number-of-services) or [the environment](/docs/server/scope#a-service-watches-at-most-10-environments). The message says which. |
| 130 | Ctrl-C ended the command. |
| 141 | The reader of stdout closed the pipe, as `head` does. |
| 143 | SIGTERM ended the command. |

Ctrl-C ends a command. If its output is blocked, a second Ctrl-C ends it.
