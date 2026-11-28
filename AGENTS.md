# AGENTS.md

Guidelines and reference for AI agents and contributors working in the **Wordlawn** repository.

## Project Overview

Wordlawn is a high-speed relational wordplay, crossword, cryptic, anagram, and multi-word dictionary pattern-matching suite designed for puzzle-hunt solving and construction. It ships as a cross-platform desktop/server GUI (`wordlawn`) plus CLI utilities (`wordlawn-cli`, `wordlawn-build`).

---

## Keeping Documentation Up to Date

- **Maintain `AGENTS.md`**: Keep this file accurate as the codebase evolves. Whenever you encounter a build, test, cross-compilation, or runtime problem, add the steps to avoid or resolve it here to help future development.
- **Maintain `README.md` and `DEVELOPMENT.md`**: Update `README.md` whenever you make changes to user-facing CLI/UI behavior or installation, and update `DEVELOPMENT.md` whenever you make changes to project structure, dependencies, prerequisites, build commands, or test workflows.

---

## Important Architectural Decisions

### Multi-Platform First (Linux, Windows, macOS, Headless)
- **Pure-Go (`CGO_ENABLED=0`) by default**: All core libraries (`pkg/...`), CLI binaries, internal build tools (`internal/...`), and the Linux desktop GUI build without CGO. On Linux, Wordlawn uses Wails v3's PureGo backend (`-tags purego,gtk3` for GTK3/WebKitGTK 4.1, or `-tags purego` for GTK4/WebKitGTK 6.0), avoiding any dependency on `gcc`, `pkg-config`, or `-dev` system headers.
- **Cross-compilation from Linux to Windows**: Bazel targets (`//:windows`, `//:windows-release`, `//:windows-release-zip`, or `--config=windows`) cross-compile `windows/amd64` `.exe` binaries directly from Linux. Keep all code and build rules compatible with cross-compilation.
- **Platform-specific packaging & runtime details**:
  - **Windows**: Windows UI binaries are linked with `-H=windowsgui` (no background console window) and embed a generated `.syso` PE resource containing the app icon, DPI/Common-Controls manifest, and version metadata. Releases are packaged as an NSIS installer (`//:windows-release` -> `wordlawn-setup.exe`, requires `makensis` on `PATH`) and a portable ZIP (`//:windows-release-zip`).
  - **Linux**: Releases (`//:linux-release` -> `linux-release.tar.gz`) bundle all binaries, dictionaries, `wordlawn.png`, and `wordlawn.desktop`.
  - **macOS & Headless**: Supported via native `WKWebView` and Wails v3 server mode (`-tags server`).
- **Platform-agnostic core**: Never assume Unix path separators, line endings, case-sensitive filesystems, or POSIX-only shell utilities in Go code or tests. Use `path/filepath`, `os.UserConfigDir()`, `os.PathListSeparator`, and `t.TempDir()`.

### Clean Separation of Concerns
- **Zero-dependency core libraries (`pkg/...`)**: Core packages rely strictly on the Go standard library. Keep them decoupled from UI, CLI flag parsing, and OS-specific GUI frameworks.
- **Testable GUI backend (`cmd/wordlawn/app`)**: Desktop services interact with the Wails runtime solely through the `HostBridge` interface, allowing full unit and race testing without a display server or WebView.
- **Embedded Svelte 5 frontend**: The frontend communicates with Go services through explicit Wails v3 fully-qualified method names (FQNs) behind a mockable `WordlawnBackend` interface (`cmd/wordlawn/frontend/src/lib/bindings.ts`).

### Unified Build System (Bazel + Go + npm)
- **Bazel (Bzlmod)** (`MODULE.bazel`, `BUILD.bazel`, `release.bzl`, `.bazelrc`) is the primary orchestration layer for building, cross-compiling, testing, and packaging releases.
- Standard `go build` / `go test` and `npm` workflows must also continue to work directly.
- Whenever you add, remove, or change Go source files or imports, update the corresponding `BUILD.bazel` files (preserving `# keep` directives on customized rules such as `embedsrcs`, `select(...)`, and `gc_linkopts`).

---

## Repository Layout

| Path | Purpose |
| :--- | :--- |
| `BUILD.bazel`, `MODULE.bazel`, `release.bzl`, `.bazelrc` | Root Bazel/Bzlmod build graph, cross-platform targets, and release packaging rules |
| `docs/` | Design docs, specs, and implementation plans (`query_language_and_architecture.md`, `implementation_plan.md`) |
| `build/` | Shared app icon (`appicon.png`), embedded Go asset package (`assets.go`), Linux `.desktop` entry, and Windows manifest/NSIS/version metadata (`build/windows/`) |
| `cmd/wordlawn/` | Desktop/server GUI entry point (`main.go`), Wails v3 wiring, testable `app/` services, embedded Svelte 5 `frontend/`, and Bazel build helpers (`internal/vitebuild`, `internal/winrsrc`) |
| `cmd/wordlawn-cli/` | CLI and interactive REPL relational search utility |
| `cmd/wordlawn-build/` | `.wld` multi-index dictionary compiler and inspector (ingests `.txt`, `.tsv`, and `.tsd`) |
| `internal/mmap/` | Cross-platform read-only memory mapping (`syscall.Mmap` / Win32 `CreateFileMapping`) with `[]byte` fallback |
| `internal/fsutil/` | Shared cross-platform atomic file writing, path-identity, and CLI flag validation helpers |
| `internal/buildutil/`, `internal/releasepkg/`, `internal/wininstaller/` | Packaging and Windows installer build tooling invoked by Bazel |
| `pkg/alphabet/` | UTF-8/CP1252 case/diacritic folding, category flags, and algebraic signatures (`AlphaMask`, `MultisetHash`, `DiffHash`, `IsoSignature`) |
| `pkg/wld/` | `.wld` multi-index binary format (`WLD1` arena, minimized Forward/Reverse DAFSAs, bit-sliced position masks, CSR signature indexes, and `.txt`/`.tsv`/`.tsd` importers) |
| `pkg/syntax/` | Query lexer, AST, macro expander, recursive-descent parser, variable unifier, and length-interval static analyzer |
| `pkg/match/` | Zero-alloc backtracking/unification VM, `<...>` multiset anagram algebra, and `$fn(...)` wordplay transforms |
| `pkg/plan/` | Constraint hypergraph builder and cost-based relational join planner with `Plan.Explain()` |
| `pkg/search/` | Indexed 1-slot search, A\* `$phrase(...)` splicer, physical multi-slot joins, side-constraint evaluation, and joint-frequency ranking |
| `pkg/lookup/` | Sanitized RTF/plain-text-to-HTML definition renderer and validated `{entry}` web lookup URL builder |
| `pkg/profile/` | Portable TOML config (`config.toml`), SemVer migrations (`migrate.go`), dictionary discovery, and canonical `profile.Version` |
| `tools/wikipedia/` | Manually invoked Wikimedia dump `.wld` generator (`manual` Bazel binary; full `pages-articles` corpus/wikilink frequencies or `pagetitles` mode, Wikimedia ToU compliant) |
| `tools/wordnet/` | Manually invoked Open English WordNet LMF XML `.wld` generator (`manual` Bazel binary; embeds synset definitions and optional `--freq` overlay) |

---

## Coding Conventions & Best Practices

All code must follow idiomatic conventions and best practices for its language and framework:

### Go
- Format all Go code with `gofmt` and follow [Effective Go](https://go.dev/doc/effective_go) and Go Code Review Comments.
- Wrap errors with context using `fmt.Errorf("context: %w", err)` and handle errors explicitly (never silently discard errors).
- Propagate `context.Context` for cancellable work (especially searches, dictionary builds, and I/O).
- Write concurrency-safe code; all Go packages must pass `go test -race`.
- Prefer the Go standard library. Do not add third-party dependencies to `go.mod` without a clear, compelling reason; keep `pkg/...` free of external dependencies.
- Keep exported APIs concise, well-documented, and consistent with surrounding packages.

### TypeScript, Svelte 5 & Tailwind CSS
- Follow strict TypeScript (`strict: true` in `tsconfig.json`); avoid `any` and ensure `npm run check` (`svelte-check`) passes with zero errors or warnings.
- Use idiomatic **Svelte 5 runes** (`$state`, `$derived`, `$effect`, `$props`) rather than legacy Svelte 4 reactive declarations (`$:`, `export let`).
- Organize top-level application state into focused Svelte 5 `.svelte.ts` rune store factories rather than growing `App.svelte`. Use `$state.raw` for large virtualized match arrays.
- Use Tailwind CSS v4 utility classes consistently and preserve responsive, accessible UI semantics (keyboard shortcuts, ARIA attributes, focus management).
- Keep large result lists virtualized via `@tanstack/svelte-virtual` so 100k+ hits stay responsive. In `SearchStore`, append streamed batches in place (`push`) into `$state.raw` backing arrays and drive `VirtualResultPane` via frame-coalesced reactive counts (`totalMatches` for Unified/Tuple views and `dictMatchCounts` for 1-slot Tiled panes) rather than `.concat()` reallocations.
- Whenever a Go service method signature, FQN, or DTO JSON field changes in `cmd/wordlawn/app`, update `cmd/wordlawn/frontend/src/lib/bindings.ts`, `src/lib/types.ts`, and `cmd/wordlawn/main_test.go` in the same change—and rebuild `cmd/wordlawn/frontend/dist` (`npm run build`) if verifying the embedded desktop binary.

### Desktop UI & Wails v3 Conventions
- **Bound service method hygiene**: Every exported method on a service registered in `cmd/wordlawn/main.go` (`DictionaryService`, `ToolsService`, `SearchService`, `LookupService`, `ProfileService`) is automatically exposed to the WebView. Keep internal helpers unexported or as package-level functions (e.g., `app.ShutdownSearch`). Accept `ctx context.Context` as the first parameter on cancellable I/O methods (Wails v3 injects it automatically without changing JS signatures).
- **Typed event contracts & `searchId` correlation**: Define all event names in `cmd/wordlawn/app/events.go` and mirror their payload types in `WailsEventMap` (`cmd/wordlawn/frontend/src/lib/bindings.ts`). Because `StartSearch` streams asynchronously, the frontend generates and sends `searchId` up front so fast `search:batch`/`search:complete`/`search:cancelled` events cannot race the RPC return value.
- **Dictionary handle lifetimes (`mmap` safety)**: `*wld.Dictionary` handles in `app.State` are atomically reference-counted (`acquire`/`release`). Because `.wld` slices directly into read-only `mmap` memory, never call `dict.Close()` directly while an in-flight search or lookup may still access it; always use `SnapshotSearchDicts`/`SnapshotAllDicts` and `defer release()`.
- **Shortcut ownership**: Native Wails menu accelerators (`cmd/wordlawn/main.go`) own global desktop shortcuts (`CmdOrCtrl+W/P/F/E/B/D/Shift+B/,/1/2/=/−/0`, `F1`), while `App.svelte` (with `modalTrap.ts` for stacked modals) owns `Escape` exclusively and gates its `<svelte:window>` fallback on `!isDesktopWebview()` so toggles never double-fire on desktop while server mode and Vitest remain testable.
- **Theme, UI zoom & accessibility conventions**:
  - `config.toml` (`pkg/profile`) is canonical for `theme` (`dark`, `light`, `system`) and `ui_zoom` (`75`–`200`), mirrored into `localStorage` (`wordlawn:boot`) and read synchronously by `/boot.js` in `<head>` (preserving `script-src 'self'` CSP without inline `<script>` tags) to prevent first-paint flashes.
  - Every modal dialog must use `use:modalTrap` (`src/lib/actions/modalTrap.ts`) for focus entry, `Tab` wrapping, stacked `Escape` isolation, and focus restoration, while `App.svelte` marks background workspace regions `inert` + `aria-hidden="true"`.
  - Keep text contrast ≥ `4.5:1` and control border contrast ≥ `3.0:1` across both Dark and Light palettes in `src/app.css`, and keep `VirtualResultPane` options `tabindex="-1"` with `aria-activedescendant` + `aria-posinset`/`aria-setsize`.
- **Security invariants**:
  - Any URL passed to `HostBridge.OpenURL` (including `WebProvider.URLTemplate` in `OpenWebLookup` and `UpdateConfig`) must be validated to `http`/`https` (plus `mailto` for `OpenExternalURL`), reject whitespace/quotes/userinfo/control/bidi characters and `{entry}` inside the URL authority, and pass through `application.ValidateAndSanitizeURL`.
  - `HostBridge.OpenDirectory` (`DictionaryService.OpenDictionaryDirectory`) must resolve the parent directory strictly from a registered dictionary ID rather than accepting raw paths from the frontend; on Unix pass an absolute path to `xdg-open`/`open` (without `--`), and on Windows pass an explicitly quoted path via `explorer.exe` `SysProcAttr.CmdLine`.
  - Headless `-tags server` builds block host file-mutation and server-side browser/file-manager launch RPCs by default unless `WORDLAWN_SERVER_ALLOW_HOST_IO=1` is set.
  - Any `{@html ...}` rendering (such as `DefinitionPane.svelte`) must only receive backend-sanitized HTML, and `cmd/wordlawn/frontend/index.html` must retain its strict Content Security Policy.
  - Never interpolate user-configurable strings (such as font families in `fonts.ts`) into inline `style` attributes without sanitizing CSS breakout characters (`;`, `{`, `}`, `(`, `)`, `\`, `"`, `'`).
- **Runtime pinning**: Keep `@wailsio/runtime` in `cmd/wordlawn/frontend/package.json` pinned to the exact Wails v3 version in `go.mod`.

### Bazel / Starlark
- Keep `BUILD.bazel` files accurate and minimal. Respect `# keep` comments so Gazelle does not clobber custom attributes.
- Bazel (`cmd/wordlawn:frontend_dist` via `@rules_nodejs`) builds the Svelte 5 frontend bundle hermetically from source using a pinned Node.js 22 toolchain, so Bazel releases never embed stale local `cmd/wordlawn/frontend/dist` artifacts. When verifying standalone `go build ./cmd/wordlawn`, refresh `cmd/wordlawn/frontend/dist` via `npm run build`.
- For `genrule`s that may execute on Windows as well as Linux/macOS, provide both `cmd` (POSIX) and `cmd_ps` (PowerShell).

### Commit Messages & Comments
- Keep both **commit messages** and **code comments** terse and focused on *why* rather than enumerating specific implementation details.
- **Commit messages**: Summarize intent concisely (e.g., prefer `"Dictionary Builder UI"` over `"Implement Dictionary Builder UI, reading the configurations from directory..."`).
- **Code comments**: Document rationale, trade-offs, or non-obvious invariants rather than restating what the code does.

---

## Versioning Policy

Wordlawn uses Semantic Versioning (`MAJOR.MINOR.PATCH`, e.g., `0.1.0`).

- **When to update**: Increment the build/version number whenever adding significant features or bug fixes.
- **Default increment**: Always increment the **patch** number by default (`0.1.0` -> `0.1.1`).
- **Major and minor updates**: Only update the **major** or **minor** version number when **explicitly requested by a human**.

### Single Source of Truth (`VERSION`)
The repository root [`VERSION`](VERSION) file is the single source of truth for the Wordlawn version across the entire codebase:

- **Go**: Root `version.go` (`package wordlawn`, Bazel target `//:version`) embeds `VERSION` via `//go:embed VERSION` and exposes `wordlawn.Version`. `pkg/profile.Version`, all CLI binaries, `cmd/wordlawn`, `winrsrc`, and `wininstaller` all derive from `wordlawn.Version`.
- **Frontend (Vite / Svelte / TypeScript)**: `cmd/wordlawn/frontend/vite.config.ts` injects `__APP_VERSION__` from `WORDLAWN_VERSION` (passed by `cmd/wordlawn/internal/vitebuild` during Bazel builds) or by reading `../../../VERSION` directly during local `npm` / `vitest` runs.
- When bumping the version, edit **only `VERSION`** (and rebuild `cmd/wordlawn/frontend/dist` via `npm run build` if verifying an embedded `go build` desktop binary).

### Versioned State & Bundled-File Migrations
- `config.toml` records `config_version = "<semver>"` (missing `config_version` parses as `""` / `"0.0.0"`).
- On startup, both `wordlawn` (`app.NewStateWithOptions`) and `wordlawn-cli` run `profile.Migrate` (`pkg/profile/migrate.go`), executing registered `MigrationStep`s with `cfg.ConfigVersion < step.Version <= AppVersion` in ascending SemVer order while respecting `-tags server` host-I/O restrictions and downgrade safety.
- Whenever adding, renaming, or retiring a bundled file under `dictionaries/`:
  1. Register a `MigrationStep` in `pkg/profile/migrate.go` stamped with the new `VERSION` so user `config.toml` paths/names and writable install folders upgrade cleanly.
  2. For renamed or retired files, add the retired relative path to `obsolete_files` on `windows_installer` in root `BUILD.bazel` so elevated `/ALLUSERS` (`%ProgramFiles%\Wordlawn`) upgrades and uninstalls also remove it.

---

## Writing and Running Tests

### Writing Tests
- **Go unit & integration tests (`*_test.go`)**:
  - Prefer table-driven tests with clear subtest names (`t.Run(...)`).
  - Isolate filesystem and environment state with `t.TempDir()` and `t.Setenv(...)` (`WORDLAWN_CONFIG`, `WORDLAWN_DICT_PATH`, `BUILD_WORKING_DIRECTORY`); never rely on user home directories or external host paths (construct synthetic word lists or `.wld` fixtures via `wld.BuildBytes`/`wld.BuildFile` in tests, and synthetic `.tsd` fixtures when testing the `.tsd` importer).
  - Test `cmd/wordlawn/app` services by injecting a mock `HostBridge` rather than starting a live Wails window.
  - Test CLI tools (`cmd/wordlawn-*`) by invoking their runnable entry functions with captured `stdout`/`stderr` buffers and checking exit codes.
  - Add regression tests for every bug fix and unit tests for every new feature.
- **Frontend tests (`cmd/wordlawn/frontend/src/*.test.ts`)**:
  - Use **Vitest** + **@testing-library/svelte** + **@testing-library/jest-dom** under `jsdom` (configured in `vite.config.ts` and `src/test-setup.ts`).
  - Inject a mock `WordlawnBackend` when mounting components so tests are fast, deterministic, and independent of the Go/Wails runtime.
  - Cover user interactions, state transitions, and virtualization behavior where relevant.

### Running Tests

#### All Go Tests via Bazel (Recommended)
```bash
bazel test //...
```

#### Go Tests with Race Detector
```bash
go test -race ./...
CGO_ENABLED=0 go test ./...
```

#### Cross-Platform Build Verification
```bash
bazel build //:linux //:windows
```
