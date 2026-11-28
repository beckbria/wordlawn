# Developing and Testing Wordlawn

## Prerequisites

- **Go** `1.26+` (Pure-Go builds with `CGO_ENABLED=0`; no C compiler or GTK `-dev` headers required on Linux)
- **Bazel** (Bzlmod) for unified builds, hermetic frontend bundling, Windows cross-compilation, and release packaging
- **Node.js 22** (provided hermetically by Bazel for `//cmd/wordlawn:frontend_dist`, or via `PATH` for interactive `npm run check` / `npm test`)
- **NSIS (`makensis`)** (optional; required only when building the Windows installer `//:windows-release`)

## Building Binaries & Releases (Bazel)

```bash
# Build all native Linux binaries (wordlawn, wordlawn-cli, wordlawn-build)
bazel build //:linux

# Cross-compile all Windows x64 binaries from Linux
bazel build //:windows

# Package distribution archives and Windows NSIS installer
bazel build //:linux-release //:windows-release-zip //:windows-release

# Or build and copy all versioned release artifacts into ./release/
./generate_release.sh

# Manually invoked dictionary generators (tagged manual in Bazel)
bazel run //tools/wikipedia   # or ./tools/wikipedia/generate.sh
bazel run //tools/wordnet     # or ./tools/wordnet/generate.sh
```

## Standalone Go & Server Mode Builds

When building `cmd/wordlawn` directly with `go build` (outside Bazel), ensure the embedded frontend bundle is fresh first:

```bash
(cd cmd/wordlawn/frontend && npm run build)

# Linux PureGo desktop GUI (GTK3 / WebKitGTK 4.1)
CGO_ENABLED=0 go build -tags purego,gtk3 ./cmd/wordlawn

# Headless web server mode (blocks host file mutations & OS launches by default)
CGO_ENABLED=0 go build -tags server ./cmd/wordlawn
```

Set `WORDLAWN_SERVER_ALLOW_HOST_IO=1` only when explicitly opting a trusted local `-tags server` instance into host file mutations or dictionary building.

## Running Tests

```bash
# Full Bazel test suite (Go libraries, CLIs, Wails FQN contract, packaging tools)
bazel test //...

# Go race detector (core libraries, CLIs, backend services, internal tools)
go test -race ./pkg/... ./internal/... ./cmd/wordlawn-build ./cmd/wordlawn-cli ./cmd/wordlawn/app

# PureGo desktop Wails v3 FQN binding parity + embedded asset check
CGO_ENABLED=0 go test -tags purego,gtk3 -v ./cmd/wordlawn

# Svelte 5 + TypeScript type-check and Vitest component suite
# (If node/npm are not on host PATH, prepend Bazel's hermetic Node 22 toolchain first:)
# export PATH="$(bazel info output_base)/external/rules_nodejs++node+nodejs_linux_amd64/bin:$PATH"
cd cmd/wordlawn/frontend
npm run check
npm test
```

## Architecture & Specifications

- [docs/query_language_and_architecture.md](docs/query_language_and_architecture.md) — Query syntax, multi-word semantics, and `.wld` index design
- [docs/implementation_plan.md](docs/implementation_plan.md) — Layered component plan and commit roadmap
- [AGENTS.md](AGENTS.md) — Coding conventions, security invariants, and testing guidelines
