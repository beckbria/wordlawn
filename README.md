# Wordlawn

**Wordlawn** is a high-speed relational wordplay, crossword, anagram, and multi-word dictionary pattern-matching suite designed for puzzle-hunt solving and construction (MIT Mystery Hunt, Microsoft Puzzle Hunt, cryptic crosswords, and themed wordlists).

It ships as:
- **`wordlawn`** — Cross-platform desktop GUI (Pure-Go + Wails v3 + Svelte 5 + Tailwind CSS v4) and headless web server (`-tags server`).
- **`wordlawn-cli`** — High-speed CLI and interactive REPL supporting single-word queries, relational multi-word tuples, A\* phrase splicing, query-plan inspection (`--explain`), and dictionary definitions (`--defs`).
- **`wordlawn-build`** — Multi-index `.wld` dictionary compiler & inspector (imports `.txt`, `.tsv` frequency lists, and Tisane/TEA `.tsd` dictionaries).

## Query Highlights

- **Single-word regex, variables & anagrams**: `c.o..w.rd`, `@#@#@#`, `<listen>`, `123321`, `X .? ~X`
- **Multi-word relational tuples** (comma-separated slots with shared variables):
  - Prefix addition: `X, upX` → `held / upheld`, `stairs / upstairs`
  - Anagram + prefix: `X, p<X> & !pX` → `stray / pastry`
  - Cross-dictionary transaddition: `states::X, core::<1X>` → `Idaho / hairdo [1=r]`
  - Caesar shifts: `X: .{5,}, Y: $rot(X); X < Y` → `fusion / layout`, `cheery / jolly`
  - Multi-word anagrams: `X, Y, Z; <XYZ> = clinteastwood, X <= Y, Y <= Z`
  - Letter banks, alternating splits, spoonerisms, dropquotes, subsequences, and custom macros (`@`, `#`)
- **Phrase splicing**: `$phrase($bank(aehimnprsw))` → `new hampshire`

## Quick Start

```bash
# Build a .wld dictionary from a word list, frequency TSV, or Tisane .tsd file
wordlawn-build -in words.tsv -out core.wld -name "Core English"

# Search from the CLI
wordlawn-cli -d core.wld 'X, p<X> & !pX'

# Inspect the cost-based relational query plan
wordlawn-cli -d core.wld --explain 'X, upX'

# Start an interactive REPL
wordlawn-cli -d core.wld

# Launch the desktop GUI
wordlawn
```

## Documentation

- [docs/query_language_and_architecture.md](docs/query_language_and_architecture.md) — Complete query language specification and `.wld` multi-index binary format
- [docs/implementation_plan.md](docs/implementation_plan.md) — Architecture, security invariants, and implementation roadmap
- [DEVELOPMENT.md](DEVELOPMENT.md) — Prerequisites, Bazel/Go/npm build commands, server mode, and test workflows
