# <img src="./build/appicon.png" alt="Wordlawn logo" width="80" align="center" /> Wordlawn

**Wordlawn** is a high-speed relational wordplay, crossword, anagram, and multi-word dictionary pattern-matching suite designed for puzzle-hunt solving and construction (MIT Mystery Hunt, Microsoft Puzzle Hunt, cryptic crosswords, and themed wordlists).

It ships as:
- **`wordlawn`** — Cross-platform desktop GUI (Pure-Go + Wails v3 + Svelte 5 + Tailwind CSS v4) and headless web server (`-tags server`).
- **`wordlawn-cli`** — High-speed CLI and interactive REPL supporting single-word queries, relational multi-word tuples, A\* phrase splicing, query-plan inspection (`--explain`), and dictionary definitions (`--defs`).
- **`wordlawn-build`** — Multi-index `.wld` dictionary compiler & inspector (imports `.txt`, `.tsv` frequency lists, and Tisane/TEA `.tsd` dictionaries).

## Query Language Constructs

Every single-word query is simply a 1-slot query; adding `, second_slot` turns any query into a multi-word relational join without changing the meaning of any token inside a pattern.

| Construct | Wordlawn Syntax | Tisane Equivalent | Nutrimatic Equivalent | Notes |
| :--- | :--- | :--- | :--- | :--- |
| **Case-folded literal letter** | `a`–`z` | `a`–`z` / `A`–`Z` | `a`–`z` | Lowercase literals (`up`, `ing`, `stray`) free uppercase `A`–`Z` for juxtaposition-safe span variables. |
| **Case/accent-exact literal** | `\A`, `\é`, `\-`, `\'` | `\A`, `\é`, `\-`, `\'` | *(unsupported)* | `\M` matches uppercase `M` byte-for-byte; `\-` and `\'` match literal punctuation. |
| **Any single letter** | `.` | `.` or `?` | `A` (or `_` / `.`) | Universal across both Tisane and standard regular expressions (`c.o..w.rd`). |
| **Vowel / Consonant shorthand** | `@` (`[aeiou]`), `#` (`[^aeiou]`) | `@`, `#` | `V`, `C` | Preserves `C`, `V`, `A` as span variable names while keeping 1-keystroke macros (`@#@#`, `#+`). |
| **Character classes** | `[abc]`, `[^abc]`, `[a-m]` | `[abc]`, `[^abc]` | `[abc]`, `[^abc]`, `[a-m]` | Standard regex/Tisane/Nutrimatic character classes with letter ranges. |
| **Postfix quantifiers** | `*`, `+`, `?`, `{m}`, `{m,}`, `{m,n}` | *(glob `*` only)* | `*`, `+`, `?`, `{m,n}` | Standard regex quantifiers unlock `[rstlne]+`, `#+`, `(un)?`, and `.{7}` without counting dots. Leading bare `*` (e.g., `*ing`) emits an actionable diagnostic: `Use .*ing`. |
| **Single-letter variable (`len = 1`)** | `0`–`9` | `0`–`9` | *(unsupported)* | Preserves Tisane palindromes/doublets (`123321`, `.*1122.*`) and unifies across slots (`1X, X1`). |
| **Span variable (`len >= 1` default)** | `A`–`Z` | *(unsupported)* | *(unsupported)* | Single-character uppercase variables juxtapose cleanly (`upX`, `p<X>`, `<pX>`, `AB, Y, AYB`). |
| **Constrained / Named capture** | `(X: pattern)` or slot `X: pattern` | *(unsupported)* | *(unsupported)* | Constrains `X` on binding (`(A:#+)` for consonant clusters, `(X:.*)` for `0+` letters) or captures a matched word (`B: <pA>`). |
| **Anagrams / Multisets** | `<expr>`, `<expr - omit>` | `;anagram` | `<expr>` | Composable `<...>` delimiters allow `p<X>` vs. `<pX>`, include the identity permutation by default, and support `-` for sub-anagrams and transdeletions (`<pastes - .>`). |
| **Reversal** | `~expr` (or `$rev(expr)`) | *(unsupported)* | *(unsupported)* | Unary `~` expresses arbitrary-length palindromes (`X .? ~X`) and semordnilaps (`X, ~X & !X`). |
| **Wordplay transforms** | `$fn(arg, ...)` | *(unsupported)* | *(unsupported)* | `$` sigil (`$bank`, `$subbank`, `$rot`, `$iso`, `$alt`, `$odd`, `$even`, `$subseq`, `$superseq`, `$drop`, `$phrase`) never collides with literal prefixes. |
| **Boolean operators** | `&` (AND), `\|` (OR), `!` (NOT) | `&`, `\|`, `!` | `&`, `\|` | Composable boolean logic within any slot (`p<X> & !pX`). |
| **Tuple slot separator** | `,` | *(single-word only)* | *(single-string only)* | Top-level `,` separates multi-word slots cleanly without shell escaping (`X, upX`). |
| **Per-slot dictionary selector** | `dict::pattern` | `-d` (global only) | *(single corpus)* | Enables cross-lexicon joins (`states::X, core::<1X>`). |
| **Side-constraint (`where`) clause** | `; constraint, ...` | *(unsupported)* | *(unsupported)* | Appends non-dictionary fodder equations and symmetry-breaking predicates (`; <XYZ> = clinteastwood, X <= Y`). |

## Example Puzzle Queries

| # | Puzzle Mechanic & Origin | Wordlawn Query | Example Output(s) |
| :- | :--- | :--- | :--- |
| **1** | **Prefix Addition** | `X, upX` | `held / upheld`, `stairs / upstairs`, `roar / uproar` |
| **2** | **Anagram + Prefix** *(inclusive)* | `X, p<X>` | `stray / pastry`, `late / plate`, `real / pearl` |
| **3** | **Anagram + Prefix** *(non-trivial)* | `X, p<X> & !pX` | `stray / pastry`, `real / pearl`, `ears / parse`, `sale / pales` |
| **4** | **Transaddition + Extraction** *(Hunt feeder)* | `states::X, core::<1X>` | `Idaho / hairdo [1=r]`, `Maine / marine [1=r]`, `Texas / taxed [1=d]` |
| **5** | **Multi-Step Chain** *(Transadd `'p'`, reverse)* | `A, B: <pA>, ~B` | `star / parts / strap`, `art / part / trap`, `at / pat / tap` |
| **6** | **Beheadment & Curtailment** *(NPL Flats)* | `1X2, X` | `spark / par [1=s, 2=k]`, `swine / win [1=s, 2=e]`, `board / oar [1=b, 2=d]` |
| **7** | **Cyclic Head-to-Tail Shift** | `1X, X1; 1X != X1` | `eat / tea [1=e]`, `name / amen [1=n]`, `reap / pear [1=r]` |
| **8** | **Cryptic Container** *(Word inside word)* | `AB, Y, AYB` | `cat / he / cheat`, `pi / ant / paint`, `sin / at / satin` |
| **9** | **4-Word Re-segmentation** *(`W1 W2 = W3 W4`)* | `AX, Y, A, XY` | `superb / owl / super / bowl`, `mans / laughter / man / slaughter` |
| **10** | **Orthographic Spoonerisms** | `(A:#+)(X:@.*), (B:#+)(Y:@.*), BX, AY; A < B` | `crushing / blow / blushing / crow`, `trail / snack / snail / track` |
| **11** | **Unknown Caesar-Shift Pairs** | `X: .{5,}, Y: $rot(X); X < Y` | `cheer / jolly [rot=7]`, `fusion / layout [rot=6]`, `pecan / tiger [rot=4]` |
| **12** | **Alternating-Letter Split** | `X: .{3,}, Y: .{3,}, $alt(X, Y)` | `shoe / cold / schooled`, `ale / lid / allied`, `tun / rat / truant` |
| **13** | **Non-Anagram Letter-Bank Pairs** | `X: .{5,}, Y: $bank(X); len(X) < len(Y)` | `desert / stressed`, `learns / arsenal`, `master / mattress` |
| **14** | **MSPH 12(3) *Dice*** *(Phrase from bank)* | `$phrase($bank(aehimnprsw))` | `new hampshire` |
| **15** | **MSPH 12(3) *Walk of Fame*** *(Drop 1 each)* | `$phrase($drop(charm,1)$drop(elton,1)$drop(chest,1)$drop(one,1))` | `charlton heston` |
| **16** | **MSPH 12(3) *Murder By Depth*** | `$phrase(<waterhegm> & $superseq(water))` | `wheat germ` |
| **17** | **Multi-Word Fodder Anagram** *(3 words)* | `X, Y, Z; <XYZ> = clinteastwood, X <= Y, Y <= Z` | `action / old / west` |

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
