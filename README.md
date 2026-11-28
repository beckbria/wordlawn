# Wordlawn

**Wordlawn** is a high-speed relational wordplay, crossword, anagram, and multi-word dictionary pattern-matching suite designed for puzzle-hunt solving and construction.

## Query Highlights

- **Single-word regex & anagrams**: `c.o..w.rd`, `@#@#@#`, `<listen>`, `123321`, `X .? ~X`
- **Multi-word relational tuples**:
  - Prefix addition: `X, upX` → `held / upheld`, `stairs / upstairs`
  - Anagram + prefix: `X, p<X> & !pX` → `stray / pastry`
  - Cross-dictionary transaddition: `states::X, core::<1X>` → `Idaho / hairdo [1=r]`
  - Caesar shifts, letter banks, alternating splits, spoonerisms, and multi-word fodder anagrams (`X, Y, Z; <XYZ> = clinteastwood`)
- **Phrase splicing**: `$phrase($bank(aehimnprsw))` → `new hampshire`

See [docs/query_language_and_architecture.md](docs/query_language_and_architecture.md) for the complete query language and `.wld` index specification.

## Development

See [DEVELOPMENT.md](DEVELOPMENT.md) for prerequisites, Bazel/Go build commands, and test workflows.
