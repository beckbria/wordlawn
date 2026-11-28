# Developing and Testing Wordlawn

## Prerequisites

- **Go** `1.26+` (pure-Go builds with `CGO_ENABLED=0`; no C compiler required)
- **Bazel** (Bzlmod) for unified builds, cross-compilation, and release packaging
- **Node.js 22** (provided hermetically by Bazel for frontend builds, or local `npm` for iterative UI work)

## Build & Test Commands

```bash
# Run all Bazel tests
bazel test //...

# Run Go unit and race tests directly
go test -race ./...
CGO_ENABLED=0 go test ./...

# Cross-compile for Windows from Linux
bazel build --config=windows //...
```

## Architecture & Specifications

- [docs/query_language_and_architecture.md](docs/query_language_and_architecture.md) — Query syntax, multi-word semantics, and `.wld` index design
- [docs/implementation_plan.md](docs/implementation_plan.md) — Layered component plan and commit roadmap
- [AGENTS.md](AGENTS.md) — Coding conventions, security invariants, and testing guidelines
