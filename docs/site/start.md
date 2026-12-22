---
title: Get started
description: Install the otherlode command, give it a read key and read a service's first findings from a terminal.
order: 10
---

`otherlode` is a command-line client for Otherlode's [read API](/docs/server/api). It prints what Otherlode found about your services as a table in a terminal, and as JSON for scripts, CI jobs and coding agents. It can't change anything in Otherlode.

## Install

Build it from a checkout of [the repository](https://github.com/otherlodehq/otherlode-cli). You need Go 1.26 or later.

```sh
go build ./cmd/otherlode
./otherlode version
```

Move the `otherlode` binary to a folder on your `PATH`.

## Set your key

An admin of your tenant creates an API key with the **Read** scope in the web app. See [Manage API keys](/docs/server/api-keys). Put the key in the environment and check that it works:

```sh
export OTHERLODE_READ_KEY=otl_...
otherlode whoami
```

It prints the name of your tenant. If it says `unauthorized`, the key is mistyped, expired or revoked. To keep the key out of the environment, see [Configuration](configuration#pass-the-key-on-stdin).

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
