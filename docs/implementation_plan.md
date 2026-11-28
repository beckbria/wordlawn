# Wordlawn Implementation Plan

## 1. Goal Description

Implement **Wordlawn** in `/home/brian/wordlawn` according to the query language and multi-index architecture specification in [query_language_and_architecture.md](query_language_and_architecture.md) and the engineering conventions in [AGENTS.md](../AGENTS.md).

Wordlawn ships as:
- **Zero-dependency Pure-Go core libraries (`pkg/...`)**: Alphabet folding, `.wld` `mmap` multi-index dictionary format (with `.txt`, `.tsv`, and Tisane `.tsd` importers), query parser & static interval analyzer, backtracking/anagram/transform matcher, cost-based relational join planner, sanitized definition/web lookup helper, and versioned TOML profile manager.
- **CLI utilities (`cmd/wordlawn-cli`, `cmd/wordlawn-build`)**: High-speed command-line/REPL relational search and `.wld` dictionary compiler/inspector.
- **Cross-platform Desktop & Headless Web GUI (`cmd/wordlawn`)**: Built with **Wails v3** (`-tags purego,gtk3` on Linux, native `WKWebView` on macOS, WebView2 + `-H=windowsgui` on Windows, and `-tags server` headless HTTP/WebSocket mode) and an embedded **Svelte 5 + TypeScript + Tailwind CSS v4 + Vite + `@tanstack/svelte-virtual`** frontend, packaged via **Bazel (Bzlmod)** into Linux `.tar.gz` archives and Windows portable `.zip` / NSIS `wordlawn-setup.exe` installers.

---

## 2. Desktop UI & Web UI Reusability Architecture

The layered architecture is explicitly designed to power **CLI**, **Native Desktop UI**, **Self-Hosted Wails Server Mode**, and **Public Multi-User Web UI** deployments without duplicating engine or frontend code:

```mermaid
flowchart TD
    subgraph UI["Svelte 5 + Tailwind v4 Frontend (cmd/wordlawn/frontend)"]
        COMP["Components: QueryBar, VirtualResultPane, DefinitionPane, Modals"]
        STORES["Svelte 5 Rune Stores (.svelte.ts, $state.raw virtualized buffers)"]
        IFACE["WordlawnBackend Interface (src/lib/bindings.ts)"]
        COMP --> STORES --> IFACE
    end

    subgraph TRANSPORTS["Pluggable Frontend Transports"]
        WAILS_T["wailsBackend (@wailsio/runtime Call.ByName + Events)"]
        HTTP_T["Optional REST + SSE/WebSocket Adapter (Public Web Hosting)"]
        MOCK_T["mockBackend (Deterministic Vitest Suite)"]
    end

    IFACE --> WAILS_T
    IFACE --> HTTP_T
    IFACE --> MOCK_T

    subgraph BACKEND["Go Backend & Core Engine"]
        APP["cmd/wordlawn/app Services (HostBridge + Server Host-I/O Guards)"]
        CLI["cmd/wordlawn-cli & cmd/wordlawn-build"]
        CORE["Stateless pkg/search + pkg/plan + Immutable mmap pkg/wld"]
    end

    WAILS_T --> APP --> CORE
    HTTP_T --> CORE
    CLI --> CORE
```

### Why This Works Cleanly for Both Desktop and Web UIs

1. **Desktop UI (`cmd/wordlawn`, default build)**:
   - Runs in-process with native OS menus, file pickers (`HostBridge`), local `config.toml` persistence, `.wld` dictionary building, and sub-millisecond `mmap` reads.
2. **Self-Hosted / Local Browser Web UI (`cmd/wordlawn` with `-tags server`)**:
   - Wails v3's `-tags server` build serves the exact same embedded `frontend/dist` bundle over HTTP and bridges RPCs/events over WebSockets, while `isDesktopWebview()` activates keyboard shortcut fallbacks in the browser and `restrictHostIO = true` blocks host filesystem mutations and server-side browser/file-manager launches unless `WORDLAWN_SERVER_ALLOW_HOST_IO=1` is explicitly set.
3. **Public Multi-User Web UI Suitability (Nutrimatic-Style Deployment)**:
   - **`pkg/search.Engine` is 100% stateless** and **`*wld.Dictionary` is immutable and read-only (`mmap`-backed)**: hundreds of concurrent web requests share a single OS page-cache mapping of a 300 MB `.wld` index with zero per-user memory duplication.
   - **Per-`searchId` Cancellation & Query Budgets**: Instead of a single global search slot, `SearchService` tracks active searches in a `map[string]context.CancelFunc` keyed by `searchId` (with configurable node/step and wall-clock timeouts `Request.Timeout` / `Request.MaxResults`), allowing concurrent web sessions to start and cancel searches independently without interfering with one another.
   - **Transport Decoupling**: Because all Svelte 5 stores call the `WordlawnBackend` TypeScript interface (`src/lib/bindings.ts`) rather than importing `@wailsio/runtime` directly in components, the exact same frontend can also connect to a stateless `net/http` JSON + Server-Sent Events (`SSE`) endpoint behind Nginx/Cloudflare if deployed as a public multi-tenant website.

---

## 3. `AGENTS.md` Compatibility Analysis & Required Adjustments

Reviewing `/home/brian/wordlawn/AGENTS.md` line-by-line shows that **~90% of its conventions apply directly and strengthen Wordlawn's design**, while **five Tisane carryovers** need minor updates in `AGENTS.md` so documentation and architecture stay 100% aligned:

| Area in `AGENTS.md` | Compatibility Status | Analysis & Recommended Adjustment |
| :--- | :---: | :--- |
| **Pure-Go (`CGO_ENABLED=0`), Wails v3 PureGo/Win32/WKWebView/`-tags server`, Bazel + `@rules_nodejs` Node 22** *(Lines 20–38, 86–90)* | **Compatible** | `pkg/...` remains strictly zero-dependency Go stdlib (`syscall.Mmap` / `MapViewOfFile` need no CGO). Root `go.mod` adds only `github.com/wailsapp/wails/v3 v3.1.0` and `github.com/tc-hib/winres v0.3.1` for `cmd/wordlawn`, matching `@wailsio/runtime` in `package.json`. |
| **Security, CSP, Theme/Zoom (`/boot.js` + `wordlawn:boot`), `modalTrap.ts`, Contrast & ARIA Virtualization** *(Lines 71–85)* | **Compatible** | All security and accessibility invariants carry over directly and are explicitly scheduled in Section 4 below. |
| **Versioning (`VERSION` + `version.go` + `__APP_VERSION__`) & `pkg/profile/migrate.go`** *(Lines 98–119)* | **Compatible** | Single source of truth `VERSION` (`0.1.0`) and SemVer `config.toml` migrations work identically for bundled `.wld` dictionaries. *(Minor cleanup: remove the parenthetical mention of `<= 0.7.1` from line 114).* |
| **1. Test Fixture Helper Names (`tsd.BuildBytes`/`tsd.BuildFile`)** *(Line 127)* | **Update `AGENTS.md`** | Wordlawn's native format is `.wld` (`pkg/wld`). Update line 127 from `tsd.BuildBytes`/`tsd.BuildFile` to `wld.BuildBytes`/`wld.BuildFile` (plus synthetic `.tsd` byte fixtures when testing the `.tsd` importer). |
| **2. Multi-Word Tuple Results vs. Per-Dictionary Panes (`dictMatchCounts`)** *(Line 68)* | **Clarify in `AGENTS.md`** | Single-slot queries without `dict::` support both **Separate Tiled Panes** (`CmdOrCtrl+1`, driven by `dictMatchCounts`) and **Unified List** (`CmdOrCtrl+2`, driven by `totalMatches`). Multi-slot relational queries (`X, upX` or `states::X, core::<1X>`) emit cross-dictionary **$k$-word tuples** (`w_1 / w_2 [1=r]`), so `SearchStore` automatically presents them in a virtualized **Unified Tuple View** driven by `totalMatches` using the same `$state.raw` in-place `push` + `requestAnimationFrame` count coalescing. |
| **3. Global Shortcut Mapping (`CmdOrCtrl+W/F` & `CmdOrCtrl+Shift+M`)** *(Line 74)* | **Clarify in `AGENTS.md`** | Tisane bound `CmdOrCtrl+F` to Full-Text Search (FTS) and `CmdOrCtrl+Shift+M` to Word List Merge. Wordlawn replaces FTS with **Word Mode** (`CmdOrCtrl+W`) and **Phrase Splicing Mode** (`CmdOrCtrl+P`), uses `CmdOrCtrl+F` to focus the query input, `CmdOrCtrl+E` to toggle the **Query Plan (`Explain`)** drawer, and `CmdOrCtrl+Shift+B` for the **Dictionary Builder (`.txt`/`.tsv`/`.tsd` → `.wld`)** modal (dropping `CmdOrCtrl+Shift+M` unless a word-list merger is desired). |
| **4. `mmap` Dictionary Handle Reference Counting (`acquire`/`release`)** *(Add to `AGENTS.md`)* | **Add Invariant** | Because `*wld.Dictionary` slices directly into read-only `mmap` memory, unmapping a dictionary while an in-flight search goroutine reads DAFSA/CSR slices would cause a fatal `SIGSEGV` fault. `app.State` must enforce atomic `acquire`/`release` reference counting (`SnapshotSearchDicts`/`SnapshotAllDicts` + `defer release()`)—document this invariant in `AGENTS.md`. |
| **5. Repository Layout Table** *(Lines 41–48)* | **Expand in `AGENTS.md`** | Complete the `Repository Layout` table to list `docs/query_language_and_architecture.md`, `docs/implementation_plan.md`, `pkg/{alphabet,wld,syntax,match,plan,search,lookup,profile}`, `cmd/{wordlawn,wordlawn-cli,wordlawn-build}`, and `internal/{mmap,fsutil,buildutil,releasepkg,wininstaller}`. |

---

## 4. Security, Accessibility & Engineering Constraints Applied to the Plan

All backend services, frontend components, and build rules will enforce the following non-negotiable invariants from [AGENTS.md](../AGENTS.md):

### Security Invariants
1. **Bound Service Method Hygiene (`cmd/wordlawn/app`)**:
   - Every exported method on `DictionaryService`, `ToolsService`, `SearchService`, `LookupService`, and `ProfileService` is WebView-callable. Keep all internal helpers unexported or package-level functions (e.g., `app.ShutdownSearch`). Accept `ctx context.Context` as the first parameter on cancellable operations.
2. **Headless / Server Host-I/O Isolation (`-tags server`)**:
   - When built with `-tags server`, `restrictHostIO` defaults to `true` unless `WORDLAWN_SERVER_ALLOW_HOST_IO=1` (or `true`/`yes`) is set in the environment.
   - When `restrictHostIO` is active, all host file-mutation RPCs (`BrowseAndAdd*`, `RemoveDictionary`, `BuildDictionary`, `UpdateConfig`, `ResetConfig`, `Save*`, startup `config.toml` writes/migrations) and host process launches (`OpenWebLookup`, `OpenExternalURL`, `OpenDictionaryDirectory`) return an explicit permission error.
3. **External URL Validation & Sanitization**:
   - Every URL passed to `HostBridge.OpenURL` (including `WebProvider.URLTemplate` in `LookupService.OpenWebLookup` and `ProfileService.UpdateConfig`) must:
     - Restrict scheme to `http` or `https` (plus `mailto` for `OpenExternalURL` only).
     - Reject ASCII whitespace, quotes (`"`, `'`, `` ` ``), backslashes, angle brackets, pipes, semicolons, `$`, URL userinfo (`user:pass@host`), ASCII control characters (`<= 0x20`, `0x7F`), and Unicode bidi/invisible formatting characters (`U+200B..U+200F`, `U+2028..U+202F`, `U+2060..U+206F`, `U+FEFF`, `U+FFF0..U+FFFF`).
     - Reject `WebProvider.URLTemplate` values that place `{entry}` inside the URL scheme or authority/host, URL-encode substituted `{entry}` values with `url.PathEscape` / `url.QueryEscape` as appropriate, and pass the final URL through `application.ValidateAndSanitizeURL`.
4. **Safe Directory Opening (No Raw Frontend Paths)**:
   - `DictionaryService.OpenDictionaryDirectory(id string)` resolves the target parent directory strictly from a registered dictionary's `id` inside `app.State` (never accepting raw filesystem paths from JS), resolves `filepath.Abs`, verifies `info.IsDir()`, and launches `xdg-open` / `open` on Unix (without `--`, which `xdg-open` rejects) or `explorer.exe` on Windows using `SysProcAttr.CmdLine = fmt.Sprintf("explorer.exe %q", cleanDir)` (rejecting any `"` in `cleanDir`) so spaces and commas never split arguments.
5. **Strict Content Security Policy, HTML Sanitization & CSS Breakout Protection**:
   - `cmd/wordlawn/frontend/index.html` enforces `default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; object-src 'none'; base-uri 'none';` (with `connect-src` restricted to `'self'` and local Wails origins).
   - Theme and UI zoom initialize synchronously via `<script src="/boot.js"></script>` reading `localStorage.getItem('wordlawn:boot')`—zero inline `<script>` tags.
   - Any `{@html ...}` block (`DefinitionPane.svelte`) renders **only** HTML sanitized on the Go backend by `pkg/lookup` (allowlisting safe formatting tags and escaping all raw text).
   - User-configurable font families (`src/lib/fonts.ts`) strip/reject CSS breakout characters (`;`, `{`, `}`, `(`, `)`, `\`, `"`, `'`) before binding to CSS custom properties or inline `style` attributes.

### Concurrency, Accessibility & Build Invariants
- **Atomic Reference Counting on `*wld.Dictionary`**: `State` maintains an atomic refcount per loaded dictionary (`1` base ref while registered; incremented under `State.mu` by `SnapshotSearchDicts`/`SnapshotAllDicts`; `dict.Close()` unmaps `.wld` only when refcount drops to `0`).
- **Up-Front `searchId` Event Correlation**: Frontend generates `searchId` (`string` UUID/monotonic token) and passes it into `StartSearch(req)` so `search:batch`, `search:progress`, `search:complete`, `search:error`, and `search:cancelled` events never race the RPC response.
- **Shortcut Ownership**: Native Wails menu accelerators own global shortcuts on desktop; `App.svelte` owns `Escape` (coordinated with `modalTrap.ts` stack) and gates `<svelte:window>` shortcut listeners behind `!isDesktopWebview()`.
- **Modal & Keyboard Accessibility**: All modals use `use:modalTrap` while `App.svelte` sets `inert` and `aria-hidden="true"` on background regions; both Dark and Light themes in `src/app.css` maintain ≥ `4.5:1` text contrast and ≥ `3.0:1` control border contrast; `VirtualResultPane` uses `role="listbox"` / `role="option"` with `tabindex="-1"`, `aria-activedescendant`, `aria-posinset`, and `aria-setsize`.
- **Cross-Platform BazelGenrules & Pinning**: Any Bazel `genrule` provides both `cmd` (POSIX) and `cmd_ps` (PowerShell); `@wailsio/runtime` in `package.json` stays pinned to the exact Wails v3 version in `go.mod` (`3.1.0`).

---

## 5. Ordered Sequence of Proposed `jj` Commits

Every commit is scoped to ~350–750 LOC, compiles cleanly on Linux and cross-compiles to Windows, and passes `bazel test //...` and `go test -race` (plus `npm run check` and `npm test` for frontend commits).

| # | Proposed `jj` Commit Message | Target Paths | Deliverable & Review Scope |
| :- | :--- | :--- | :--- |
| **1** | `Scaffold Go, Bazel, docs, and cross-platform mmap/fs utilities` | `VERSION`, `version.go`, `go.mod`, `MODULE.bazel`, `BUILD.bazel`, `.bazelrc`, `.gitignore`, `AGENTS.md`, `README.md`, `DEVELOPMENT.md`, `internal/mmap`, `internal/fsutil` | Hermetic Bazel + Go 1.26 + Node 22 setup, updated `AGENTS.md`, atomic file/path helpers, and Unix/Windows `mmap` wrapper. |
| **2** | `Alphabet folding, signatures, and core .wld container` | `pkg/alphabet`, `pkg/wld` (`format.go`, `builder.go`, `reader.go`, `defs.go`) | UTF-8 case/diacritic folding, category flags, `AlphaMask`/`MultisetHash`/`DiffHash`/`IsoSig`, `WLD1` arena, optional compressed definitions, and $O(L \log N_L)$ `LookupWord`. |
| **3** | `Add DAFSA, bit-slice, and CSR signature indexes to .wld` | `pkg/wld` (`dafsa.go`, `bitslice.go`, `csr.go`) | Minimal Forward & Reverse DAFSAs (`childMask` popcount + `maxLogFreq`), `posBits[L][pos][c]` `uint64` masks, and `bankIndex` / `anagIndex` / `diffIndex` CSR tables. |
| **4** | `Add text, TSV frequency, and .tsd importers with wordlawn-build` | `pkg/wld` (`import_text.go`, `import_tsd.go`), `cmd/wordlawn-build` | Plain `.txt`, `.tsv` (`word\tfreq`), and pure-Go `TSD0`/`TSD1` (words + definitions) ingestion plus `wordlawn-build` compiler and `--info` inspector. |
| **5** | `Query lexer, AST, and recursive-descent parser` | `pkg/syntax` (`token.go`, `ast.go`, `errors.go`, `macro.go`, `parser.go`) | Full EBNF parser for single/multi-slot queries, `<...>` multiset algebra, `~`, `$fn(...)`, `dict::`, `Var: pat`, and `;` constraints with span-highlighted diagnostics. |
| **6** | `Variable unification and static length-interval analyzer` | `pkg/syntax` (`analyze.go`) | Query-wide variable resolution (`0`–`9`, `A`–`Z`), `\|` branch scoping, extraction variable detection, `$fn` typechecking, and fixed-point `[minLen, maxLen]` propagation. |
| **7** | `Single-word VM, anagram algebra, and wordplay transforms` | `pkg/match` (`vm.go`, `anagram.go`, `transforms.go`) | Zero-alloc backtracking/unification matcher, `<pool + add - omit>` solver with `(subpattern)` slices & balances, and `$bank`/`$subbank`/`$rot`/`$iso`/`$alt`/`$odd`/`$even`/`$subseq`/`$drop`. |
| **8** | `Indexed single-slot search and A* phrase splicing` | `pkg/search` (`types.go`, `single.go`, `phrase.go`) | Bit-slice + `FDAWG`/`RDAWG` + CSR candidate pruning for 1-slot queries, and best-first A\* priority-queue `$phrase(...)` word splicer. |
| **9** | `Cost-based relational planner and multi-slot join operators` | `pkg/plan`, `pkg/search` (`join.go`, `constraints.go`, `rank.go`) | Constraint hypergraph, `Plan.Explain()`, Subtrie Lockstep, CSR Hash Join, Partitioned Split Join, Fodder Exact-Cover solver, and `;` constraint evaluation. |
| **10** | `Profile config, lookup sanitizer, and wordlawn-cli` | `pkg/lookup`, `pkg/profile`, `cmd/wordlawn-cli` | Sanitized RTF/text-to-HTML definition lookup & validated `{entry}` URL builder, SemVer `config.toml` + `migrate.go`, `wordlawn-cli` + REPL, and all 17 Cookbook integration tests. |
| **11** | `Testable desktop/server backend services and security guards` | `cmd/wordlawn/app` (`state.go`, `events.go`, `*_service.go`, `services_test.go`) | Ref-counted `*wld.Dictionary` `State`, `HostBridge`, `WORDLAWN_SERVER_ALLOW_HOST_IO` guard, per-`searchId` streaming `SearchService`, URL/path security validators, and full `-race` test suite. |
| **12** | `Svelte 5 frontend scaffold, bindings, stores, and boot theme/zoom` | `cmd/wordlawn/frontend` (`package.json`, `index.html`, `public/boot.js`, `src/app.css`, `src/lib/*`) | Strict CSP + `/boot.js`, WCAG AA Dark/Light themes, `WordlawnBackend` FQN bindings, CSS font sanitizer, `modalTrap.ts`, and `.svelte.ts` rune stores with `$state.raw` batching. |
| **13** | `Virtualized results workspace, query bar, and definition pane` | `cmd/wordlawn/frontend/src/lib/components/` (`QueryBar`, `DictionarySidebar`, `VirtualResultPane`, `DefinitionPane`), `App.svelte` | Live query validation & `:plan` drawer, Tiled/Unified 1-slot + multi-column Tuple virtualized lists (`@tanstack/svelte-virtual`), clickable tuple word definitions, and Vitest tests. |
| **14** | `Accessible modals for settings, dictionary builder, and syntax help` | `cmd/wordlawn/frontend/src/lib/components/` (`SettingsModal`, `DictBuilderModal`, `SyntaxReferenceModal`, `WordListModal`, `AboutModal`) | Focus-trapped modals (`inert` background) for themes/zoom/fonts/macros/web providers, GUI `.wld` compiler (`.txt`/`.tsv`/`.tsd` → `.wld`), virtualized word-list browser, and `F1` cookbook reference. |
| **15** | `Wails v3 desktop/server binary, hermetic Bazel frontend, and installers` | `build/`, `cmd/wordlawn/` (`main.go`, `frontend.bzl`, `winrsrc.bzl`, `internal/*`, `main_test.go`), `internal/{buildutil,releasepkg,wininstaller}`, `release.bzl`, `BUILD.bazel` | Wails v3 entry point & native menus, hermetic Bazel `vitebuild` & Windows `.syso` `winrsrc`, FQN parity test, Linux `.tar.gz` archive, Windows `.zip`, and NSIS `wordlawn-setup.exe` installer. |

---

## 6. Detailed Component Specifications (Desktop GUI & Packaging Additions)

*(Core engine components for Commits 1–10 follow the interfaces established in [query_language_and_architecture.md](query_language_and_architecture.md); details below cover the newly added lookup, profile, desktop/server backend, Svelte 5 UI, and release packaging layers.)*

### `pkg/lookup` & `pkg/profile` (Commit 10)
- **`pkg/lookup`**:
  - Converts `.wld` definition records (plain text or `TSD1`-imported `{\rtf1...}`) into backend-sanitized HTML (`<b>`, `<i>`, `<br>`, `<span class="...">` only; all `<`, `>`, `&`, `"` escaped) and plain text.
  - Builds and validates `{entry}` web provider URLs (`OneLook`, `Wiktionary`, `Wikipedia`, `Merriam-Webster`, custom user templates).
- **`pkg/profile`**:
  - Manages `config.toml` (`config_version`, `theme`, `ui_zoom` `75`–`200`, `fonts`, `at_macro`, `hash_macro`, `dictionaries` with optional `alias` tags for `alias::pattern` queries, and `web_providers`).
  - Implements `profile.Migrate` (`pkg/profile/migrate.go`) with downgrade safety and `allowHostIO` awareness.

### `cmd/wordlawn/app` — Testable Wails v3 Services (Commit 11)
- **`State` & `HostBridge` (`state.go`)**:
  - Wraps open `*wld.Dictionary` handles in atomic reference-counted `loadedDict` structs (`acquire`/`release`) so `RemoveDictionary` or `Shutdown` never unmaps `.wld` memory while a search or lookup goroutine is active.
  - Enforces `restrictHostIO` when built with `-tags server` and `WORDLAWN_SERVER_ALLOW_HOST_IO` is unset.
- **Bound Services**:
  - `DictionaryService`: `ListDictionaries`, `SetEnabled`, `SetAlias` (for `states::X` slot qualifiers!), `ReorderDictionaries`, `BrowseAndAddDictionaries` (accepting `.wld` and offering one-click import if `.tsd` is picked), `BrowseAndAddDirectory`, `RemoveDictionary`, `OpenDictionaryDirectory(id)`, `GetDictionaryWords(ctx, req)`.
  - `ToolsService`: `BrowseInputDictionarySource` (`.txt`, `.tsv`, `.tsd`), `BrowseFrequencyFile` (`.tsv`), `BrowseSaveWLDFile`, `BuildDictionary(ctx, req)` (emitting progress events).
  - `SearchService`: `ValidateQuery(req)` (returning live syntax error byte spans, resolved variable `[minLen, maxLen]` badges, and `Plan.Explain()` summary), `StartSearch(req)` (keyed by client `searchId`, streaming `search:batch` with `ResultTuple`s, `Bindings`, and `JointScore`), `CancelSearch(searchId)`.
  - `LookupService`: `GetDefinitions(ctx, word)`, `OpenWebLookup(word, providerID)`, `OpenExternalURL(rawURL)` (enforcing strict URL character/scheme/authority validation).
  - `ProfileService`: `GetConfig`, `UpdateConfig` (validating web provider templates, zoom bounds, and font strings), `ResetConfig`.

### `cmd/wordlawn/frontend` — Svelte 5 + Tailwind CSS v4 Workspace (Commits 12–14)
- **Stores (`src/lib/stores/*.svelte.ts`)**:
  - `searchStore.svelte.ts`: Holds `$state.raw` backing arrays for streamed `ResultTuple`s, appending batches via `.push(...)` and scheduling `requestAnimationFrame` updates to `totalMatches` and `dictMatchCounts` so 100k+ streaming matches never block the UI thread.
  - `dictStore.svelte.ts`, `profileStore.svelte.ts`, `lookupStore.svelte.ts`.
- **Key Workspace UI Tailored to Multi-Word Relational Search**:
  - **`QueryBar.svelte`**: Monospace pattern input with live syntax-error span underlining, inline variable interval pills (e.g., `X: 1..62`, `1: 1`, `2 slots`), **Phrase Mode** toggle (`CmdOrCtrl+P`), sort selector (`Frequency`, `Smart Balance`, `A → Z`, `Z → A`, `Length ↑`, `Length ↓`), limit/filter controls, and collapsible **Query Plan (`Explain`)** bar (`CmdOrCtrl+E`).
  - **`DictionarySidebar.svelte`**: Drag/arrow reorderable dictionary list showing word counts, `defs`/`freq` capability badges, and editable short **alias badges** (e.g., `core`, `wiki`, `states`) clickable to insert `alias::` into the query bar.
  - **`VirtualResultPane.svelte`**:
    - Single-slot queries support both **Separate Tiled Panes** (`CmdOrCtrl+1`) and **Unified List** (`CmdOrCtrl+2`).
    - Multi-slot queries render aligned tuple columns (`held  /  upheld` or `Idaho  /  hairdo   [1=r]`, with optional balance pills `-S` / `+R` and subtle frequency bars), where clicking any individual word in a tuple highlights it and loads its definition/web lookups in `DefinitionPane.svelte` (`CmdOrCtrl+D`).

### `cmd/wordlawn` & Release Packaging (Commit 15)
- Hermetic Bazel `vite_build` rule (`cmd/wordlawn/frontend.bzl` + `cmd/wordlawn/internal/vitebuild`) compiling `frontend/dist` with pinned Node 22.14.0 and `WORDLAWN_VERSION`.
- Windows resource generator (`cmd/wordlawn/winrsrc.bzl` + `cmd/wordlawn/internal/winrsrc`) embedding `build/appicon.png`, Per-Monitor V2 DPI manifest, and `VERSION` quad into `wordlawn.exe` (`-H=windowsgui`).
- `cmd/wordlawn/main_test.go` reflection test verifying every FQN in `src/lib/bindings.ts` matches an exported method on the registered Go services and verifying `index.html` CSP & `/boot.js` serving.
- `release.bzl` (`internal/releasepkg`, `internal/wininstaller`) producing `linux-release.tar.gz`, `windows-release.zip`, and `wordlawn-setup.exe`.

---

## 7. Verification Plan

### Automated Verification (Run Before Every Commit)
```bash
# 1. Hermetic Bazel build & test suite (Go + Frontend + FQN bindings)
cd /home/brian/wordlawn && bazel test //...

# 2. Go race detector suite across all core packages, CLIs, and GUI services
cd /home/brian/wordlawn && CGO_ENABLED=0 go test -race ./pkg/... ./internal/... ./cmd/wordlawn-build ./cmd/wordlawn-cli ./cmd/wordlawn/app
cd /home/brian/wordlawn && CGO_ENABLED=0 go test -tags purego,gtk3 -v ./cmd/wordlawn

# 3. Frontend strict TypeScript / Svelte 5 check & Vitest suite
cd /home/brian/wordlawn/cmd/wordlawn/frontend && npm run check && npm test

# 4. Cross-platform Linux & Windows binary verification
cd /home/brian/wordlawn && bazel build //:linux //:windows
```

### End-to-End & Security Verification
1. **Cookbook & Performance**: Compile `/home/brian/tisane/dictionaries/*.tsd` into `.wld` files via `wordlawn-build`, verify all 17 Cookbook queries via `wordlawn-cli`, and confirm millisecond execution plans via `--explain`.
2. **Security Regression Tests (`services_test.go`)**:
   - Verify `-tags server` / `restrictHostIO = true` blocks every file-mutating and browser/directory-launching RPC unless `WORDLAWN_SERVER_ALLOW_HOST_IO=1`.
   - Verify `OpenWebLookup`, `OpenExternalURL`, and `UpdateConfig` reject `javascript:`, `file:`, `data:`, userinfo URLs, control/bidi characters, quotes, and `{entry}` in hostnames.
   - Verify `OpenDictionaryDirectory` only accepts registered dictionary IDs and rejects unknown IDs or raw paths.
   - Verify concurrent `StartSearch` + `RemoveDictionary` under `-race` never unmaps a `*wld.Dictionary` while a search goroutine is active.
3. **Manual Desktop & Server Mode Smoke Check**:
   - Launch `./wordlawn` (Linux GTK3 PureGo) and `go run -tags server ./cmd/wordlawn` (headless browser mode) to verify theme/zoom persistence without FOUC, keyboard navigation, tuple word definition lookup, and modal focus trapping.
