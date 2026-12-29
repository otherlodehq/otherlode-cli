---
title: Commands
description: Which command answers which question, how to name a service and a scope, and the flags that every command takes.
order: 20
---

There is one command for each route of the [read API](/docs/server/api), which describes every field and filter. `otherlode help` lists the commands, and `otherlode help <command>` gives the flags of one.

## Pick a command

| Question | Command |
| --- | --- |
| Which services does Otherlode watch? | `list-services` |
| How many findings does a service have, and what was held back? | `get-report` |
| Which methods and branches never ran? | `list-never-hit` |
| Which ran before, but not lately? | `list-stale-hit` |
| Which groups of code are only reached from code that never ran? | `list-unreached-clusters` |
| Which classes are unused? | `list-never-loaded`, `list-never-initialized`, `list-never-instantiated` |
| Which endpoints, optional parameters and libraries are unused? | `list-endpoints`, `list-optional-parameters`, `list-dependencies` |
| Which classes are broken, missing or unreadable? They aren't dead code. | `list-failed-to-load`, `list-failed-to-initialize`, `list-absent-references`, `list-unclassified` |
| What ran, and how often? | `list-probes`, `list-classes`, `list-instances` |
| Does another of your services run this method or class? | `list-hit-elsewhere` |
| What have deploys removed? | `list-removed` |
| What calls what? | `list-call-edges`, `list-class-call-edges`, `list-method-call-edges`, `list-graph-roots`, `get-graph-closure` |
| Which tenant is this key for, and which server does it read? | `whoami` |

The endpoint, parameter and dependency lists show every row unless you filter them. To see only the unused ones:

```sh
otherlode list-endpoints --service shop --status never-called
otherlode list-optional-parameters --service shop --status never-supplied
otherlode list-dependencies --service shop --status unused
```

[Findings](/docs/server/findings) says what each one means and when Otherlode withholds it.

## Choose what to read

| Flag | Effect |
| --- | --- |
| `--service` | The service to read. Every command but `list-services` and `whoami` needs it. |
| `--namespace` | The service's namespace. Leave it out for a service that has none. |
| `--environment` | One environment. Without it, a hit in any environment counts as use. |
| `--version` | One version of the service. |
| `--active-within-days` | Only runs that reported in the last so many days. |

A read of one environment, with no version and no number of days, is the fastest. Otherlode [keeps it ready](/docs/server/how-it-works#which-scopes-have-a-snapshot).

## Narrow a list

Most lists of classes, methods and clusters take `--class-contains`, which keeps the class names that hold your text in any letter case, and `--class-prefix`, which keeps the ones that start with it exactly. `otherlode help <command>` shows whether a command takes them.

```sh
otherlode list-never-hit --service shop --class-contains checkout
```

## Check a shared library

A method that never ran in one service can run in another that uses the same library. `list-hit-elsewhere` names your other services that ran a method, with the time each last did. Without a method, it answers for any method of the class:

```sh
otherlode list-hit-elsewhere --service shop --class 'com.acme.Cart' --method-name add --method-descriptor '(Lcom/acme/Item;)V'
otherlode list-hit-elsewhere --service shop --class 'com.acme.Cart'
```

Copy the values from a row's `class_name`, `method_name` and `method_descriptor` in the JSON.

## Page through a list

Most lists print 50 rows. `--limit` sets how many, up to 5000, and `--offset` skips rows. When there are more, a line on stderr gives the next offset. `list-services` and `list-instances` take neither flag and print every row.

```console
$ otherlode list-never-hit --service otherlode-demo --environment staging --limit 2 --offset 2
```

## Flags every command takes

| Flag | Effect |
| --- | --- |
| `--wait` | Ask again when the server isn't ready or is over its rate limit. See [Wait for an answer](scripts#wait-for-an-answer). |
| `--json` | Print JSON in a terminal too, write an error as JSON, and write nothing else to stderr. See [Get JSON](scripts#get-json). |
| `--key-stdin` | Read the key from stdin. See [Configuration](configuration#pass-the-key-on-stdin). |

## Write a value

- Flags go after the command. An underscore in a command or flag name reads as a hyphen, so `list_never_hit` works too.
- Put a class name in single quotes, since it can hold a `$`: `--class 'com.acme.Pay$Builder'`.
- Write a boolean as `--routed=false`, and a value that starts with a dash as `--flag=-value`.
- An empty value, such as `--namespace ""`, is an error. An unset variable in a script can't widen what you read.
