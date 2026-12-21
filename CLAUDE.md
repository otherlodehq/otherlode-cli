# otherlode-cli

The command-line client for Otherlode. A command that calls the server makes
only read-only GETs on `/api/v1`, authenticated with a read key. Read the code
for how something works; this file holds rules.

## Where to look

- `docs/adr/`: why each decision was made, one record per decision. Read the
  ADR before changing what it decided.
- `STATUS.md` in `otherlode-server`, which is private: what is in flight,
  parked or known to be wrong. This repo is public, so open work and plans
  go there, never here.
- `docs/site/`: the customer docs.

## Invariants

A change that breaks one of these needs an ADR first.

- **A command that calls the server makes only read-only GETs on
  `/api/v1`.** The CLI never writes to the server.
- **A read key is read from the environment or stdin**, never from an
  argument, and is never printed or logged.
- **No output carries a raw C0, C1, DEL or bidi control character.** Tables
  strip them. `--json` escapes any inside strings as `\u` sequences and keeps
  every field the server sent.
- **Commands and flags only grow.** Never rename or remove one once it is
  released.
- **Standard library only.**
- **It follows no redirect**, so a key never goes to another host.

## Rules for a change

- **Every code change gets an independent review before it lands on
  master.** A reviewer that did not write the change reads the diff and
  the code it touches, without the author's reasoning, and looks for
  bugs. Fix or answer each blocking finding before the change lands. A
  change to docs, the status file, an ADR or a copy guide alone needs none,
  and nor does a code edit with no behaviour in it, such as a typo or a
  rename inside one file.
- **A skill's process for building code applies too.** When a loaded
  skill prescribes how code is built and reviewed, such as `power-mode`'s
  review loop, follow it. It adds to the review rule above and never
  replaces it.
- **Docs follow behaviour, not every code change.** A change that adds
  behaviour a customer can see or set, or modifies behaviour a `docs/site`
  page documents, updates that page in the same commit. A refactor, a fix
  that restores documented behaviour, or an internal change needs none.
- **Docs voice and style.** Customer docs follow the `copy-style` skill's
  `docs.md`.
- **Run what a doc tells a reader to do.** A change to a how-to or a
  technical doc is done only after you run every command, step and check
  it describes and see the result it promises: the output, the log line,
  the page. When a step cannot run as written, such as a host or a release
  that does not exist yet, run the nearest local stand-in and name each
  substitute in the reply. Where the result differs, fix the doc. Reading
  the code is not enough.
- **Releases are deliberate.** Never cut a release or push a `v*` tag
  unless a maintainer asks.
- Run `gofmt -l .`, `go vet ./...` and `go test ./...` before committing.
- **No session ids or links in commit messages.** A commit message never
  carries a `Claude-Session` line, a session link or a session id.

## Comments

- **Code comments are rare.** Write one only for a hard constraint or
  surprising consequence that the code and its tests cannot convey. Keep
  it to one line where it fits, and never more than three. Never restate
  what the code does. Never explain why a choice was made or why one
  construct was picked over another (e.g. "use X, not Y"). That reasoning
  goes in an ADR.
- **Doc comments go on exported types and functions only.** An unexported
  identifier and test code get none. The rule above covers them.
- **A doc comment states the contract and stops.** Say what it does or
  returns, what the caller must supply, and any edge a caller would get
  wrong. Most fit in one to three lines. Leave out design history,
  rejected options, how the body works and who calls it.
- **A doc comment describes its own declaration.** It makes no claim
  about what another component does (the agent, collector, server or a
  framework), and it does not list rules or cases as if the list were
  complete: the code and its tests hold the full rules. A code comment
  may still name a value another component requires, as a hard
  constraint.
- **No comment or doc comment cites an ADR.** It says what the code
  does or must do. The reasons stay in the ADR.
- Write in simplified technical English: short sentences, one main clause
  each, plain words, no idioms. Prefer the concrete verb ("this rejects bad
  input") to the nominalization ("this handles rejection of invalid input").
- Run the `unslop` skill over any comment before treating it as
  finished: no em dashes, no stock AI phrasing ("crucial," "seamless,"
  "robust," "leverage"), no sentence that restates the code.
- Never describe code relative to time ("now," "currently," "previously
  did X," "new in this change"). Say what the code does; git holds when.
