---
title: Read the output
description: What the columns of a table mean, which rows make no claim, and what the lines about missing rows tell you.
order: 30
---

In a terminal, a command prints a table. A pipe or a file gets [JSON](scripts#get-json) with every field.

A table shows the main fields of each row, and `-` where the server sent no value. A column that would be empty in every row can be left out. Times are in UTC. The line under the table says when Otherlode worked out the answer, and since when it has watched the service.

## What a row is about

- `KIND` is `method` when the whole method never ran. It is `branch` when only the outcomes shown never ran, and the method itself may well run.
- `OUTCOMES` names the outcomes of a condition that the finding is about. `fall_through` is the condition being true, and `taken` is it being false.
- In `list-unreached-clusters`, a root of kind `untaken_outcome` is like a `branch` row. Its method did run, and the outcome shown never did.
- `get-report` prints one line for each value, with the length in place of a list. The endpoint modules that were off, and the frameworks whose endpoints Otherlode can't account for, follow in tables of their own.

## Notes on a row

The `NOTES` column names whatever weakens a row or withholds its claim. Each name is a field of the [read API](/docs/server/api). Read the note before you act on the row: `without_evidence`, for example, means that Otherlode makes no claim about that code.

## Missing rows

When an answer leaves rows out, a line on stderr says so, in a terminal and in a pipe. The exit code is still 0, and `--json` turns the lines off.

| Line | What to do |
| --- | --- |
| `50 of 312 rows shown; for the next page, use --offset 50` | Page with `--offset`, or raise `--limit`. |
| `100 of 640 methods shown; for more, raise --budget` | Raise `--budget` of `get-graph-closure`, up to 2000. |
| `the graph starts from 2 of 5 roots; for the next roots, use --offset 2` | Page through the roots of `get-graph-closure` with `--offset`. |
| `7 methods or outcomes left out because their dates or history can't be trusted` | Read [Capped dates](/docs/server/dates#capped-dates). |
| `not listed in this scope: 3 with counts behind, 2 without evidence` | Treat the list as incomplete. Code with [counts behind](/docs/server/findings#what-every-finding-shares) usually joins or leaves it within a flush or two of a run's start, and there is no claim about code [without evidence](/docs/server/findings#without-evidence). The counts cover the whole scope, whatever class you filter by. For endpoints and dependencies, the line comes with `--status never-called` or `--status unused`. |
| `2 instances have not listed all their dependencies yet, so rows can be missing` | Treat the list as incomplete. A library that isn't in it may still be in use. See [dependencies](/docs/server/api#get-servicesservicedependencies). |
