# local-llm-bar

macOS menu bar monitor (SwiftBar plugin) for a remote `llama-server` (llama.cpp) box with one NVIDIA GPU: live tok/s (writing and prompt reading), GPU temperature, power and fan %, plus a popover with charts. A Go service on the box does all the work; the Mac plugin only fetches a line.

- Design (read before changing behaviour): `docs/specs/2026-12-11-initial-design.md`. Update it when behaviour changes.
- Hard rules: never call llama-server `/metrics`; never let the API key reach a response, error or log.
- Verify: `go vet ./... && go test -race ./...`, `node --test web/test/`, `bash swiftbar/test.sh`, `bash deploy/test.sh`. `-demo` runs the service anywhere without a GPU.
- New design docs go in `docs/specs/`, plans in `docs/plans/` (no `docs/superpowers/` level).
