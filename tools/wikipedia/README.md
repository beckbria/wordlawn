# `tools/wikipedia` — Wikipedia Dictionary Generator

Builds a frequency-weighted Wordlawn (`.wld`) dictionary from full latest-revision Wikimedia article dumps (`pages-articles*.xml*.bz2`) or fast title-only dumps (`all-titles-in-ns-0.gz`).

> **Note:** This is a manually invoked developer/maintainer tool. It is tagged `manual` in Bazel and never runs during normal `wordlawn` builds or releases.

## Wikimedia Terms of Use Compliance

- **Identifying `User-Agent`**: Prompts for (or validates via `--contact-url` / `--contact-email`) a contact URL and email address, sending `WordlawnDictionary/<version> (<url>; <email>)` on every HTTP request.
- **Strictly sequential downloads (1 file at a time)**: Downloads one dump shard at a time using a serialized single-connection client—never parallel downloads—with polite request pacing (`--delay`, default `1s`) and `Retry-After` backoff on `429`/`503`.
- **Latest-revision only**: Refuses `meta-history` / `pages-meta-history` / `stub-meta-history` dumps, avoids downloading overlapping monolithic + sharded copies, and requires explicit `y`/`yes` confirmation of the full download plan before fetching files.
- **Bounded disk usage**: Processes each shard immediately and deletes it before downloading the next (unless `--keep-dump` is set).

## Modes

### 1. Full Corpus Mode (`--mode full`, default)
Targets `https://dumps.wikimedia.org/enwiki/` (resolving the latest completed `YYYYMMDD/` directory's numbered `pages-articles<N>.xml-p...bz2` shards):
- Extracts namespace-0 article titles (stripping trailing parenthetical disambiguators like `Mercury (planet)` → `Mercury` unless `--keep-disambig` is set).
- Strips MediaWiki markup in pure Go (`{{templates}}`, `{|tables|}`, `<ref>`, comments, `[[File:...]]`/`[[Category:...]]`), counts body-text word frequencies, boosts article titles (`×10`), and tallies incoming wikilinks (`[[Target]]`) and `#REDIRECT` targets so famous multi-word puzzle-hunt phrases (`New Hampshire`, `Galaxy Quest`, `Clint Eastwood`) receive strong popularity weights.
- Quantizes raw counts into `.wld` `LogFreq` weights (`HasFrequencies = true`) for single-word ranking, relational tuple joint-frequency ranking, and A\* `$phrase(...)` splicing.
- Optionally stores cleaned lead-sentence article summaries as `.wld` definitions (`--defs`).

### 2. Title-Only Mode (`--mode titles`)
Targets `https://dumps.wikimedia.org/other/pagetitles/` (or local `all-titles-in-ns-0.gz`):
- Fast title-only extraction with priority-tier canonical deduplication into `.wld`.

## Usage

```bash
# Download latest enwiki pages-articles shards sequentially and build a frequency-weighted .wld
go run ./tools/wikipedia
# or via Bazel:
bazel run //tools/wikipedia
# or generate and move into release/ as "English Wikipedia YYYY.wld":
./tools/wikipedia/generate.sh

# Build a compact top-500k frequency-ranked dictionary with lead-sentence definitions
go run ./tools/wikipedia --max-entries 500000 --defs

# Build from already-downloaded local dump shard(s)
go run ./tools/wikipedia enwiki-20261101-pages-articles1.xml-p1p41242.bz2

# Fast title-only build from pagetitles
go run ./tools/wikipedia --mode titles
```
