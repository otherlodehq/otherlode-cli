---
title: Teach a coding agent
description: How to install the Otherlode skill, so a coding agent finds the right command and checks a finding before it changes code.
order: 60
---

A coding agent that can run commands can use `otherlode`. The skill in the repository shows it which command answers a question, how to read a row, and what to check before it deletes code.

The agent runs the command on your machine, so [install it and set your key](start) first. The skill tells the agent not to ask for the key or print it.

## Claude Code

Run these two commands in Claude Code:

```
/plugin marketplace add otherlodehq/otherlode-cli
/plugin install otherlode@otherlode
```

## Other agents

The [skills](https://github.com/vercel-labs/skills) installer supports many agents. It needs Node.js:

```sh
npx skills add otherlodehq/otherlode-cli --skill otherlode
```

## Things to ask

- "Which methods of `shop` never ran in `prod`? Check each one for callers in this repository."
- "Did production ever run `PaymentService.refund`?"
- "Which dependencies does `shop` ship and never use?"

## The skill or the MCP server

Otherlode also runs an [MCP server](/docs/server/mcp), which gives an agent the same read access without a command to install. Use the skill when the agent can run commands on a machine that has `otherlode`, and the MCP server for the rest. An agent needs only one of them.
