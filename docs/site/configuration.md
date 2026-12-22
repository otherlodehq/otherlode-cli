---
title: Configuration
description: The environment variables the command reads, how to pass the key on stdin, and how it treats servers and proxies.
order: 50
---

| Variable | Meaning |
| --- | --- |
| `OTHERLODE_READ_KEY` | The API key, with the **Read** scope. It is at least 32 characters, from letters, digits and `-_+/=.`. |
| `OTHERLODE_SERVER_URL` | The server. The default is `https://app.otherlode.dev`. |
| `HTTPS_PROXY`, `NO_PROXY` | The proxy for requests over `https`, and the hosts that skip it. |

There is no configuration file, and no flag takes the key. Other users of a machine can see a command's arguments in the process list.

## Pass the key on stdin

To keep the key out of the environment, pipe it in from your secret store. `--key-stdin` reads the first line of stdin and ignores `OTHERLODE_READ_KEY`:

```sh
cat /run/secrets/otherlode-read-key | otherlode whoami --key-stdin
```

The command never prints the key. If a server's answer or error repeats it, `[key removed]` is printed in its place.

## Use another server

`OTHERLODE_SERVER_URL` takes `https` and no path. It takes `http` only for a loopback address such as `http://localhost:4320`, and never sends such a request through a proxy.

The key goes only to this server. The command follows no redirect, and exits with code 1 when it meets one.
