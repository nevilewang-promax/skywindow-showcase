# Running SkyWindow

The default process binds to loopback. A browser at the same origin can change settings. Keep the service on a trusted machine. The LAN option has no user authentication and should never be exposed directly to the internet.

## Synthetic scenarios

Append a flag to `go run ./cmd/skywindow`.

| Flag | Behavior |
| --- | --- |
| `-scenario flyby` | Default 150-second loop. Two moving aircraft, then last seen and idle at default settings. |
| `-scenario cycle` | Original 120-second regression fixture |
| `-scenario single` | One stable target |
| `-scenario unknown` | Missing route and track fields |
| `-scenario offline` | Provider outage |
| `-scenario idle` | Empty sky |

Demo databases are ephemeral unless you specify paths. To test persistence, use `-db data/demo.sqlite -budget-db data/demo-budget.sqlite`. Keep live data separate. The optional FR24 links and QR codes open an external site only when followed. They can refer to real flights unrelated to the simulation.

## HTTP examples

```sh
curl -i http://127.0.0.1:8080/api/current
curl -i http://127.0.0.1:8080/api/report?period=weekly
curl -i -H 'Content-Type: application/json' -d '{"flightNo":"SK1898"}' http://127.0.0.1:8080/api/track
curl -i -H 'Content-Type: application/json' -d '{}' http://127.0.0.1:8080/api/auto
```

The service updates once per second. Read the next snapshot after a mode change. Report periods are daily, weekly and monthly. The mobile UI exposes the device, settings and API budget endpoints. The report example in the gallery is a fixed fixture.

## Optional network access

Use `go run ./cmd/skywindow -hnd -budget-db :memory:` for a separate Tokyo Haneda reference. This contacts real providers. To try the Helsinki region, copy [home.example.json](../home.example.json) to `home.local.json` in the repository root and run `go run ./cmd/skywindow -live`. The example points to Helsinki Airport. The live regional feed has limited coverage.

Review provider terms and quotas before use. Local budgets do not reflect usage from other applications. Avoid running multiple live instances with separate budget files. The project includes no hosted backend, keys or provider accounts.

## Optional reader

See the [Kindle client guide](../kindle/README.md). To access the display from another device on a trusted network, specify a local private IPv4 interface with `-lan-ip` and use that interface address in the browser. The default loopback URL is for the same machine only.
