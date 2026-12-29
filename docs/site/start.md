---
title: Get started
description: Install the otherlode command, give it a read key and read a service's first findings from a terminal.
order: 10
---

`otherlode` is a command-line client for Otherlode's [read API](/docs/server/api). It prints what Otherlode found about your services as a table in a terminal, and as JSON for scripts, CI jobs and coding agents. It can't change anything in Otherlode.

## Install

Download the archive for your system from the [latest release](https://github.com/otherlodehq/otherlode-cli/releases/latest):

| System | Archive |
| --- | --- |
| macOS, Apple silicon | `otherlode_darwin_arm64.tar.gz` |
| macOS, Intel | `otherlode_darwin_amd64.tar.gz` |
| Linux, x86-64 | `otherlode_linux_amd64.tar.gz` |
| Linux, ARM64 | `otherlode_linux_arm64.tar.gz` |
| Windows, x86-64 | `otherlode_windows_amd64.zip` |
| Windows, ARM64 | `otherlode_windows_arm64.zip` |

On Linux with an x86-64 processor, for example:

```sh
curl -fLO https://github.com/otherlodehq/otherlode-cli/releases/latest/download/otherlode_linux_amd64.tar.gz
curl -fLO https://github.com/otherlodehq/otherlode-cli/releases/latest/download/SHA256SUMS
sha256sum --check --ignore-missing SHA256SUMS
tar -xzf otherlode_linux_amd64.tar.gz otherlode
./otherlode version
```

The third command prints `OK` after the archive's name. On macOS, use `shasum -a 256` in place of `sha256sum`. Move the `otherlode` binary to a folder on your `PATH`.

With Go 1.26 or later, you can build it from source instead:

```sh
go install go.otherlode.dev/cli/cmd/otherlode@latest
```

### Check where an archive came from

Each archive has a signed record of the commit and the workflow that built it. The [GitHub CLI](https://cli.github.com) checks it:

```sh
gh attestation verify otherlode_linux_amd64.tar.gz --repo otherlodehq/otherlode-cli
```

## Set your key

An admin of your tenant creates an API key with the **Read** scope in the web app. See [Manage API keys](/docs/server/api-keys). Put the key in the environment and check that it works:

```sh
export OTHERLODE_READ_KEY=otl_...
otherlode whoami
```

It prints the name of your tenant and, in a terminal, the server it reads. If it says `unauthorized`, the key is mistyped, expired or revoked. To keep the key out of the environment, see [Configuration](configuration#pass-the-key-on-stdin).

## Read a service

List your services, with the environments each one reports from:

```sh
otherlode list-services
```

Then ask which methods and branches of one never ran:

```console
$ otherlode list-never-hit --service otherlode-demo --environment staging
KIND    FIRST KNOWN       LOCATION              CLASS                                     METHOD          OUTCOMES      CONDITION                                         DESCRIPTOR
method  2026-12-18 22:14  DemoServerMain.kt:69  com.example.demo.server.DemoServerMainKt  applyPromoCode  -             -                                                 (Ljava/lang/String;)Ljava/lang/String;
branch  2026-12-18 22:14  DemoServerMain.kt:38  com.example.demo.server.DemoServerMainKt  handleCheckout  fall_through  System.getenv("ENABLE_LEGACY_DISCOUNT") == "true"  (Lcom/sun/net/httpserver/HttpExchange;)V
branch  2026-12-18 22:14  DemoServerMain.kt:45  com.example.demo.server.DemoServerMainKt  handleCheckout  fall_through  discounted > 100.0                                (Lcom/sun/net/httpserver/HttpExchange;)V
method  2026-12-18 22:14  Money.kt:7            com.example.demo.server.Money             <init>          -             -                                                 (II)V
method  2026-12-18 22:14  DemoServerMain.kt:64  com.example.demo.server.PromoHandler      handle          -             -                                                 (Lcom/sun/net/httpserver/HttpExchange;)V

As of 2026-12-22 14:11 UTC. Watched since 2026-12-18 22:14 UTC.
```

Here `applyPromoCode` never ran, and `handleCheckout` ran without its two conditions ever being true. [Read the output](output) explains the columns.

A finding says what ran while Otherlode was watching. Compare **Watched since** with how often the code should run before you act on it. See [Dates](/docs/server/dates).

## Next steps

- [Commands](commands): which one answers which question.
- [Use it in a script](scripts): JSON, waiting, errors and exit codes.
- [Teach a coding agent](coding-agents) to use it.
