# `tools/wordnet` — Open English WordNet Dictionary Generator

Extracts lemmas, inflected forms, and synset definitions from Open English WordNet LMF XML dumps and compiles a Wordlawn (`.wld`) dictionary via `pkg/wld`.

> **Note:** This is a manually invoked developer/maintainer tool. It is tagged `manual` in Bazel and never runs during normal `wordlawn` builds or releases. When using Open English WordNet data, please mind their CC-BY 4.0 license at https://en-word.net/.

## Usage

```bash
# Download latest Open English WordNet (preferring -plus .xml.gz) and compile .wld with definitions
go run ./tools/wordnet
# or via Bazel:
bazel run //tools/wordnet
# or generate and move into release/ as "English Wordnet YYYY.wld":
./tools/wordnet/generate.sh

# Build from an already-downloaded local dump and overlay corpus frequencies
go run ./tools/wordnet --freq wiki-20261101.tsv english-wordnet-2025-plus.xml.gz

# Omit embedded definitions for a smaller word-only .wld
go run ./tools/wordnet --no-defs english-wordnet-2025-plus.xml.gz
```
