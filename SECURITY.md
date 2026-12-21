# Security policy

## Reporting a vulnerability

Report a vulnerability privately by email to support@otherlode.dev, or
through GitHub's private vulnerability reporting:

https://github.com/otherlodehq/otherlode-cli/security/advisories/new

Do not open a public issue, pull request or discussion about it.

Include these in your report:

- the affected version, or the commit if you built from source
- steps to reproduce, with a minimal setup where you can
- the impact: what an attacker can do, and under which conditions

## Scope

The CLI runs on your machine. It sends read-only GET requests with a read key
to the server you configure, and makes no other network request. Everything in
this repository is in scope.

Problems in the agent belong in the
[otherlode-agent](https://github.com/otherlodehq/otherlode-agent)
repository. Report problems in the hosted Otherlode service by email to
support@otherlode.dev.

## Supported versions

Fixes land on `master` and go into the next release. Only the latest
release gets fixes.

## What to expect

You will get an acknowledgement of your report. After that you will get a
fix, or a reply that explains why no change is needed.
