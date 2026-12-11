# local-llm-bar

macOS menu bar monitor for a remote `llama-server` (llama.cpp) box with one NVIDIA GPU: live tok/s (writing and prompt reading), GPU temperature, power and fan %, plus a popover with charts.

A small Go service on the box samples NVML and llama-server `/slots` and serves a ready-made SwiftBar line and a chart page. The Mac plugin only fetches that line.

![screenshot](image.png)

## Requirements

- Box: Linux with an NVIDIA driver, Go, and a C toolchain (go-nvml needs cgo), running `llama-server`.
- Mac: [SwiftBar](https://github.com/swiftbar/SwiftBar) and `curl`.
- Both on the same LAN.

## Try it anywhere

`-demo` serves synthetic data; no GPU or llama-server needed (works on a Mac).

```bash
go run . -demo -listen 127.0.0.1:8090
```

Open `http://127.0.0.1:8090/`.

## Install on the box

Run from a clone of this repo (the `deploy/` files are copied from it).

```bash
sudo apt install golang-go build-essential
go env -w CGO_CFLAGS="-O2 -g -Wno-deprecated-declarations"  # optional: hides go-nvml's deprecation warnings
go install github.com/denis-osochenko/local-llm-bar@latest
sudo install -m 755 ~/go/bin/local-llm-bar /usr/local/bin/
sudo useradd --system --no-create-home --shell /usr/sbin/nologin local-llm-bar
sudo mkdir -p /etc/local-llm-bar
sudo cp deploy/local-llm-bar.env.example /etc/local-llm-bar/env
sudo cp deploy/local-llm-bar.service /etc/systemd/system/
```

Edit `/etc/local-llm-bar/env` (flags in `ARGS`). If llama-server uses an API key, point `-api-key-file` at the key file and set `SupplementaryGroups=` in the unit to the group that can read it.

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now local-llm-bar
sudo ufw allow from 192.168.1.0/24 to any port 8090 proto tcp
```

Replace `192.168.1.0/24` with your LAN.

## Install on the Mac

1. Install SwiftBar and pick a plugin folder.
2. Copy `swiftbar/local-llm-bar.2s.sh` into it and make it executable.
3. Set `BOX` to the box address: edit the `<swiftbar.environment>[BOX=192.168.1.10:8090]</swiftbar.environment>` line in the plugin, or set it in SwiftBar's plugin settings.
4. Hide SwiftBar's own icon, otherwise an icon stays in the menu bar when the box is off:

```bash
defaults write com.ameba.SwiftBar StealthMode -bool YES
defaults write com.ameba.SwiftBar HideSwiftBarIcon -bool YES
```

5. Restart SwiftBar. Its preferences now open by launching the app again.

The plugin prints nothing when the box is unreachable, so the item disappears.

## Flags

| Flag | Default | Meaning |
| --- | --- | --- |
| `-api-key-file` | none | file holding the llama-server API key (no auth header if unset) |
| `-demo` | off | synthetic data; no NVML, no llama-server |
| `-gpu` | `0` | NVML GPU index |
| `-history` | `1h` | history kept in memory (min 1m) |
| `-hot-temp` | `83` | GPU temperature (C) shown as hot |
| `-listen` | `:8090` | address to listen on |
| `-llama-url` | `http://127.0.0.1:8080` | llama-server base URL |
| `-slots-timeout` | `1s` | timeout for llama-server requests |
| `-warn-temp` | `75` | GPU temperature (C) shown as warning |

## Limits

- Never reads llama-server `/metrics` (scraping resets its gauges for other clients). Only `/slots` and `/v1/models`, with the API key if one is set.
- No authentication on the service port. Keep it LAN only; do not expose it to the internet.
- `-gpu N` with N other than 0 also needs `DeviceAllow=/dev/nvidiaN rw` added to the systemd unit (it only allows `/dev/nvidia0`; the unit uses `DevicePolicy=closed`).

## Licence

MIT, see [LICENSE](LICENSE).
