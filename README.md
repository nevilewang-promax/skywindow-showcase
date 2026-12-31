# SkyWindow

A real-time flight tracking display built around a repurposed Kindle Paperwhite.

[Run the demo](#quick-start) · [How it works](#architecture) · [Enclosure files](hardware/) · [Portfolio](https://nevilewang-promax.github.io/)

<p align="center">
  <img src="docs/showcase/skywindow.png" width="800" alt="Ivory SkyWindow on a sunlit wall displaying a flight from Helsinki to Stavanger">
  <br><em>Wall-mounted visualization based on a photograph of the working prototype. <a href="#on-the-kindle">See the original photos</a>.</em>
</p>

## Why I built it

When I hear a plane overhead, I want to know where it is going before it disappears. I had a spare Kindle and a question about interaction design. Could a flight tracker answer that question without making me open a map or pick a dot?

I built a Go service that picks one aircraft, estimates its closest pass and draws a boarding pass for the reader. A phone handles search and settings. Between flights, the screen rotates through recent sightings, weather, illustrated destinations and activity reports.

| Flight tracking | Weather and clock | Monthly report |
| :---: | :---: | :---: |
| ![Visualization of the AY927 flight card](docs/showcase/flight.png) | ![Visualization of the idle clock and weather](docs/showcase/weather.png) | ![Visualization of the monthly flight histogram](docs/showcase/monthly-report.png) |

*These three wall views are based on photographs of the device.*

## Quick start

Install Go 1.22 or later. Run this from the repository root.

```sh
go run ./cmd/skywindow
```

Open [the control panel](http://127.0.0.1:8080/) and select **Preview**. The first build may download Go modules. The simulation runs locally with in-memory SQLite, embedded artwork and a synthetic observer at (0, 0). It needs no credentials, location settings or Kindle.

1. **Watch Auto.** The first plane approaches its closest point. A second enters after 12 seconds. Watch the countdown and the automatic handoff, then expand **Aircraft today** for session statistics.
2. **Try Track.** Search for `AY1337` to choose between two simulated departures, or `SK1898` for one match. Return to Auto to restart the flyby.
3. **Explore idle screens.** Open **London postcard** and **Daily report** for fixed examples. The [report API](http://127.0.0.1:8080/api/report?period=daily) shows actual counts from this run.

If the port is occupied, append `-port 8090` and use that port in the URL. Stop with Ctrl+C. [More scenarios and live mode](docs/running.md).

## On the Kindle

| Flight card | Printed enclosure | Weather and clock | Monthly flight activity |
| :---: | :---: | :---: | :---: |
| ![Handheld prototype showing AY927 from Helsinki to Stavanger](docs/device/flight.jpg) | ![Angled view of the printed rim and recessed screen](docs/device/angle.jpg) | ![Kindle displaying a clock and an illustrated weather scene](docs/device/weather.jpg) | ![Kindle showing a monthly report with hourly traffic bars](docs/device/monthly.jpg) |

These are photographs of the working device. The monthly figures describe sightings recorded by this installation. The public demo uses a separate synthetic feed.

## Screens from the demo

| Phone controls | Predicted pass | Destination | Daily activity |
| :---: | :---: | :---: | :---: |
| <img src="docs/mobile.png" width="170" alt="Mobile browser showing the countdown for AY1337"> | <img src="docs/approach.png" width="220" alt="Kindle flight card with a two-minute approach estimate"> | <img src="web/samples/london.png" width="220" alt="Illustrated Westminster postcard with local time"> | <img src="web/samples/day.png" width="220" alt="Hourly activity around a 24-hour dial"> |

The phone image is a browser screenshot. The three grayscale images are independent test fixtures rendered by Go. The flights and counts in these four demo images are simulated.

## Architecture

```mermaid
flowchart TD
    Mock[Synthetic frames] --> Engine[Flight selection and prediction]
    Live[Position, route and weather APIs] --> Adapters[Live adapters]
    Budget[SQLite request budget] --> Adapters
    Adapters --> Engine
    Engine --> App[Application service]
    App <--> DB[SQLite preferences and history]
    App --> Renderer[Grayscale PNG renderer]
    Renderer --> HTTP[Go HTTP server]
    App <--> HTTP
    HTTP <--> Phone[Mobile controls]
    HTTP <--> Reader[Kindle client]
```

The service serializes state changes and publishes a matching snapshot and image. The browser reads JSON. The Kindle pulls a 758 × 1024 PNG, reports device status and receives pending refresh or reconnect commands on its next request.

### Picking a flight and predicting the pass

The [selector](internal/domain/engine.go) filters stale positions and ground traffic. If every candidate has usable relative height, it ranks by three-dimensional distance. Otherwise it compares everyone horizontally. A 30-second hold and a 20% improvement threshold reduce switching between nearby targets while the current aircraft remains eligible.

The [predictor](internal/domain/radar.go) projects the aircraft-to-observer displacement onto the ground track. For distance `d`, angle to the observer `θ` relative to track and speed `v` in km/s, the along-track distance is `d cos θ`. Dividing by `v` and subtracting the age of the position gives time to closest approach. The perpendicular distance estimates the miss distance.

When the sky is empty, the service also tests whether a two-minute segment of the projected path intersects the search radius. A turn, a climb or a stale position can make a prediction inaccurate.

### Sharing a limited API budget

Live mode uses adsb.fi for positions, ADSBDB for route lookup and Open-Meteo for weather. Auto normally polls every 10 seconds during activity, backing off to 30 seconds when quiet and 60 seconds between midnight and 06:00 local time. [Budget reservations](internal/budget/) take a SQLite write lock before reading counters. Instances sharing the same file cannot both spend the last available request. Failed outbound attempts count too.

### Drawing less on e-ink

The phone can count down each second. The reader gets coarse time labels. The service skips rendering when visual inputs match and retains the previous ETag when the PNG bytes match. A conditional request with a matching tag normally returns `304 Not Modified`. The [Kindle client](kindle/) can skip both transfer of the image body and a display refresh.

## Hardware

| Early concept render | V6 CAD render |
| :---: | :---: |
| ![Aircraft-window design concept on a wall](docs/concept.png) | ![Isometric Fusion model of the frame and sunshade](docs/enclosure.png) |

I designed the frame in Fusion 360 around the reader, USB cable and recessed power button. A sliding wall plate allows removal for servicing. The [five printable meshes and assembly notes](hardware/) document the mechanical design.

## Engineering guide

| Area | Where to start |
| --- | --- |
| Startup and orchestration | [Go entry point](cmd/skywindow/) · [Application service](internal/app/) |
| Flight logic and data | [Domain](internal/domain/) · [Providers](internal/provider/) · [SQLite storage](internal/store/) |
| Browser and device | [HTTP handlers](internal/httpapi/) · [HTML, CSS and JavaScript](web/) · [POSIX shell and FBInk](kindle/) |
| Visuals | [PNG renderer](internal/render/) · [116 city illustrations](design/cities/) covering 130 destination airports |

I also deployed the private service on a Linux VM on Google Cloud using systemd and Caddy. The public demo runs independently of that deployment.

### Testing

```sh
go test ./...
go vet ./...
go build ./cmd/skywindow
```

[CI](.github/workflows/ci.yml) checks the Go project and JavaScript and shell syntax. Start with the [simulated flyby](internal/app/flyby_test.go), [conditional requests](internal/httpapi/display_test.go) and [budget tests](internal/budget/) to see the behavior across layers.

## Limits and next steps

The main constraint is free data coverage. A position can be visible without a reliable origin or destination, particularly for private, military and other non-scheduled flights. Callsigns can be reused. SkyWindow can show partial information, and some aircraft never appear. This is a hobby display for situational curiosity, unsuitable for navigation.

Next I would show route confidence and lookup age on the phone, then evaluate predictions against recorded synthetic turns and delayed observations.

## Project notes

I used Codex extensively for implementation, debugging, test development and documentation. This repository is a curated snapshot of my personal project. [Asset sources and reuse notes](docs/credits.md).
