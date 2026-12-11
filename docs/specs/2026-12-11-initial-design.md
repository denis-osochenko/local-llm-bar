# local-llm-bar: initial design

As built in v1. Read this before changing behaviour; the code is the detail.

## What it is

A macOS menu bar monitor for one remote `llama-server` (llama.cpp) box with one NVIDIA GPU:

- **Menu bar (SwiftBar):** current tok/s (writing, or prompt reading), GPU temperature, power, highest fan %. Nothing at all when the box doesn't answer (off, rebooting, booted into another OS).
- **Click:** a 520 × 620 popover with four stacked charts of the last hour (tok/s, temperature, power, fans) on a shared time axis, 5m / 15m / 1h.

A Go service on the box does all the work. The Mac plugin only fetches a finished line, so the look changes without touching the Mac.

## Scope

- v1: one NVIDIA GPU (NVML), `llama-server`, SwiftBar. A second GPU or another server type is a new implementation behind `gpu.Source` / `llama.Source`, not a rewrite.
- Not in v1: alerts, auth on the monitor's port (read-only, LAN only), history beyond memory, release binaries, other menu bar hosts.

## Hard rules

- **Never call llama-server `/metrics`.** Its gauges (e.g. `llamacpp:predicted_tokens_seconds`) reset on every scrape and other clients read them. Only `/slots` and `/v1/models`. Verified in llama.cpp source (b13146): only `get_metrics` resets the buckets; `/slots` and `/v1/models` never touch them.
- **The API key never appears** in any HTTP response, error string or log line. `llama.Client` strips `*url.Error` and uses fixed error strings; tests use a unique key and grep every body and log.
- **The monitor must not slow the model.** Measured: generation speed with and without the monitor within 0.3%.
- `go test ./...` passes on macOS without a GPU: NVML code is `//go:build linux && cgo`, with a stub otherwise.

## Architecture

```
box: local-llm-bar (systemd, default :8090)
  collector   ─ slot poller   GET /slots every 250 ms (1 s timeout)
              ─ model poller  GET /v1/models every 30 s and on server up
              ─ sample loop   every 1 s: GPU read + rate.Result → history
  history     ring buffer, 1 sample/s, default 1 h, in memory
  server      GET /  /api/info  /api/history  /swiftbar   (+ embedded page)

Mac: SwiftBar plugin local-llm-bar.2s.sh
  curl -sf --max-time 1 "http://$BOX/swiftbar" || true   → empty output = no icon
```

| Package | Role |
|---|---|
| `internal/sample` | JSON contract: `Sample`, `Phase`, `Info` |
| `internal/llama` | `Slot`, `Source`; HTTP client for `/slots`, `/v1/models` |
| `internal/gpu` | `Source`; NVML impl (linux+cgo), stub, `Fake`, `Retrying` wrapper |
| `internal/rate` | slot counters → `gen_tps`, `pp_tps`, phase |
| `internal/collector` | goroutines, availability state, writes samples |
| `internal/history` | ring buffer (`Since`, `Latest`) |
| `internal/menubar` | the SwiftBar line |
| `internal/freeze` | keeps `/swiftbar` byte-identical while the popover is open |
| `internal/server` | HTTP handlers, static files |
| `internal/demo` | synthetic sources for `-demo` (no GPU, no llama-server) |
| `web/static` | page: `index.html`, `app.js`, pure helpers `chartdata.js`, vendored uPlot 1.6.32 |
| `main.go` | flags, key file, wiring, graceful shutdown |

## Sources

**llama-server `/slots`** (needs `Authorization: Bearer <key>` when the server has a key; 401 otherwise). One object per slot: `is_processing`, `n_prompt_tokens_processed`, `next_token[0].n_decoded`. Both counters update live (prefill in steps of the batch size, 2048), drop to 0 when a request ends, and start again from 0 on the next. Missing fields count as 0. `/slots` answers in under 1 ms even during a long prefill.

**NVML:** `GetTemperature(TEMPERATURE_GPU)`, `GetPowerUsage` (mW → W), `GetNumFans` + `GetFanSpeed_v2(i)` per channel (%, 0 when fans are stopped at idle). Not the target-fan-speed call. Any failed field → null. When every call fails the source reports `Broken()`; `gpu.Retrying` reopens it (at most every 10 s) and NVML is shut down and initialised again, so a driver reload or NVML not ready at boot recovers without a restart.

## Rates and phase (`internal/rate`)

- Per slot, delta = new − old, or new if the counter dropped (new request). Deltas are summed over slots into two running totals with **change points** (instants the total grew). Rates are taken between change points, not per poll, because prefill progress arrives in 2048-token steps.
- Rate = Δtotal / Δtime between the oldest and newest change point within a 5 s window. An older "anchor" point is kept only if it is within a window of the next point, so a new burst is never averaged with an earlier one.
- A new request (first processing poll after none, or a counter drop) clears both series.
- A prompt that grows the counter only once: pp = growth / (growth time − first poll of the run). Gen has no such fallback.
- Phase, per 1 s sample: `writing` if generation grew, else `reading` if prompt grew, else the previous active phase if any slot `is_processing` (a slow batch or a cached prompt moves no counter), else `idle`. Idle → both rates 0 and series cleared.
- The inactive phase's rate is 0 unless it grew that second.
- Accuracy (box, 90K-token prefill): within ±10% of llama-server's own average from the 3rd second. Prefill slows as context grows, and the reading follows. Very short prefills (≈3 s) are not steady and can read up to ~17% off.

## Availability

- llama-server state starts `unknown`. Success → `up`. A non-timeout error (refused, 401, 5xx, bad JSON) → `down` at once; timeouts → `down` after 3 in a row. Transitions are logged once each (with the error, never the key).
- While not `up`: `gen_tps`, `pp_tps`, `phase` and `/api/info` `model` are null; the estimator is reset. The model is fetched again on the transition to `up`.
- GPU errors → GPU fields null. The service keeps running and the icon still shows whenever the service answers.

## Menu bar line (`GET /swiftbar`)

```
:gauge.with.needle: 48 :thermometer.medium: 61° :bolt.fill: 362 :fan.fill: 64% | sfcolor1=#8e8e93 sfcolor2=#8e8e93 sfcolor3=#8e8e93 sfcolor4=#8e8e93 webview=true href=http://<Host>/?popover=1 webvieww=520 webviewh=620
```

- First icon: `writing` → `:gauge.with.needle:` + gen; `reading` → `:doc.text:` + pp; `idle` → gauge + `0`; llama-server unavailable → gauge + `—`.
- Numbers: round half away from zero; ≥ 1000 → one decimal + `k` (`2.9k`). Temp `61°`, power in W without unit, fan = highest channel `%`. Missing → `—` (U+2014).
- Colours: all icons grey `#8e8e93`; thermometer (`sfcolor2`) orange `#ff9f0a` at ≥ warn (75), red `#ff453a` at ≥ hot (83). Numbers keep the menu bar's colour.
- `href` uses the request's `Host`, so it points back at the address SwiftBar used.
- `text/plain; charset=utf-8`, one line, no trailing newline, `Cache-Control: no-store`.

**SwiftBar facts behind this format** (SwiftBar 2.1.1, macOS 27):
- Exit 0 with empty stdout → no item. SwiftBar's own icon must be hidden too (`StealthMode` + `HideSwiftBarIcon`), or "box off" still shows an icon.
- Per-icon colour works only when every icon gets an explicit `sfcolorN`. `ansi=true` disables SF Symbols.
- `webview=true href=… webvieww=… webviewh=…` on the header line opens the page in a popover on click. `swiftbar.persistentWebView` breaks the popover (shrinks to a circle) — don't use it.
- If the plugin's output changes while the popover is open, the popover blinks or goes blank. Identical output leaves it alone and the page's JS keeps running. Closing the popover stops the page.

**Freeze** (because of the last point): a page opened with `?popover=1` adds `popover=1` to its history polls. While such a poll was seen less than 5 s ago, `/swiftbar` returns exactly the bytes it last returned for that `Host` (cache bounded to 8 hosts). Normal browser tabs never freeze it. While frozen the menu bar shows the numbers from when the popover opened; the charts stay live.

## API

- `GET /api/info` → `{hostname, gpu_name, model, fan_count, warn_temp, hot_temp, history_seconds}`.
- `GET /api/history[?since=<unix ms>][&popover=1]` → JSON array of samples with `t > since`, oldest first; `[]` when empty; bad `since` → 400. Sample: `{t, gen_tps, pp_tps, phase, temp_c, power_w, fan_pct[]}`, null = unavailable.
- GET/HEAD only (405 otherwise), unknown paths 404, no directory listings.

## Popover page

- Fetches `/api/info` (every 30 s) and the full history once, then `/api/history?since=<last t>` every 2 s, using the server's `t`, never the client clock.
- uPlot with cursor sync for the shared hover line. Tok/s chart: writing on the left axis, prompt reading on a right axis (dashed). Fans: one line per channel; with 0 fans the chart is shown empty. Y axes from 0 to ~10% above the visible maximum. Null or a gap in samples breaks the line. No power-cap line (the limit can change).
- Light/dark via `prefers-color-scheme`; the background is also inlined in `<head>` with `color-scheme` so the popover doesn't flash white before the CSS loads.

## Configuration (flags)

| Flag | Default |
|---|---|
| `-listen` | `:8090` |
| `-llama-url` | `http://127.0.0.1:8080` |
| `-api-key-file` | none (no auth header); read once, trimmed |
| `-slots-timeout` | `1s` |
| `-gpu` | `0` |
| `-warn-temp` / `-hot-temp` | `75` / `83` (warn must be below hot) |
| `-history` | `1h` (min `1m`) |
| `-demo` | off; synthetic 90 s cycle of idle → prefill → generation |

systemd passes them from `/etc/local-llm-bar/env` (`ARGS=…`). The example unit runs as a system user with `SupplementaryGroups=` for the key file and hardening (`ProtectSystem=strict`, `DevicePolicy=closed` with only `/dev/nvidiactl`, `/dev/nvidia0`, `/dev/nvidia-uvm`; another GPU index needs its `/dev/nvidiaN`). Verified working on Ubuntu 26.04.

## Tests

- `go test -race ./...` (runs on macOS): fakes for GPU and llama (`httptest` replaying `/slots`), golden menu bar lines, freeze with an injected clock, rate scenarios on a simulated clock (steady prefill ±10%, back-to-back requests, slow batches, short prompts, two slots), collector availability, end-to-end key-leak test in `main_test.go`.
- `node --test web/test/` for page helpers and the inline-background check; `bash swiftbar/test.sh` (fake `curl`); `bash deploy/test.sh` (unit sanity, README flag table matches `-h`).
- On the box: `go test -run NVML ./internal/gpu/` reads the real card.

## Known limitations

- With `--parallel` ≥ 2, a new request on one slot clears the other slot's gen series: up to 1 s of gen = 0.
- The single-batch prompt estimate is only good to one 250 ms poll, and can drop to 0 during a very slow first batch.
- The first second of a phase can read 0 (a rate needs two change points), and the first ~2 s of a prefill can read up to ~12% high.
