# Wordlawn Query Language & Engine Architecture Specification

## 1. Overview & Motivation

**Wordlawn** is a pattern-matching and relational wordplay search engine designed for puzzle-hunt solving and construction (such as the **MIT Mystery Hunt**, **Microsoft Puzzle Hunt**, cryptic crosswords, and **National Puzzlers' League** flats).

Solvers routinely encounter mechanics that relate **two or more valid words** via structural, positional, or multiset transformations:

- *"Find words that remain valid when prepended with `up`"* → `held / upheld`, `stairs / upstairs`
- *"Find words that can be anagrammed and prepended with `p` to form new words"* → `stray / pastry`, `late / plate`
- *"Find two words whose alternating letters interleave to form a third word"* → `shoe / cold / schooled`
- *"Find pairs of words related by an unknown Caesar shift"* → `cheer / jolly`, `pecan / tiger`
- *"Find US states that transadd one letter to form a common English word"* → `Idaho / hairdo [1=r]`, `Maine / marine [1=r]`

Existing puzzle tools leave a gap when solving multi-word relational mechanics:
1. **Tisane / TEA**: Provides fast, exhaustive single-entry search over curated `.tsd` dictionaries with templates, `;anagram` pools, and `0`–`9` single-letter variables, but evaluates strictly one entry at a time using glob `*` rather than regex quantifiers, with no multi-letter span variables or cross-word joins.
2. **Nutrimatic**: Provides corpus-frequency-ranked regex + `<anagram>` search over a Wikipedia phrase trie, but compiles every query into a single OpenFST **Deterministic Finite Automaton (DFA)**. Because regular languages cannot express backreferences or cross-word variable equality (such as $\{w \text{ up}w\}$ or $\{w_1 \text{ p}\pi(w_1)\}$), relational queries are inexpressible, while suffix-constrained queries (`_*est`) and `12+`-letter anagrams suffer node and DFA state blowups.
3. **Qat / Custom Scripts**: Qat's equation solver handles multi-word splits, but switches lexical rules between single-word and equation modes, lacks corpus frequency ranking, and still requires ad-hoc Python scripts for Caesar shifts, letter banks, kangaroo words, or cross-dictionary joins.

Wordlawn bridges these paradigms through:
1. **A unified regex + relational wordplay query language** that scales seamlessly from single-word queries (`c.o..w.rd`, `<listen>`) to multi-word relational tuples (`X, upX`, `X, p<X>`) and multi-step puzzle chains (`A, B: <pA>, ~B`).
2. **An `mmap`-ready multi-index binary dictionary format (`.wld`) and cost-based relational join engine** capable of executing multi-word queries in milliseconds with joint corpus-frequency ranking.
3. **A Pure-Go (`CGO_ENABLED=0`) codebase** (`wordlawn-cli`, `wordlawn-build`, and core `pkg/...` libraries) with first-class importers for plain/TSV frequency wordlists and Tisane `.tsd` dictionaries.

---

## 2. Query Language Specification

### 2.1 Core Design Principles & Lexical Choices

**Zero Mode-Switch Surprise**: Every single-word query is simply a 1-slot query. Adding `, second_slot` turns any query into a multi-word relational join without changing the meaning of any token inside a pattern.

Because **concatenation in word patterns is juxtaposition** (`upX` means `'u'` + `'p'` + `X`), variable names must never collide with literal letters or require verbose delimiters:

| Construct | Wordlawn Syntax | Tisane Equivalent | Nutrimatic Equivalent | Design Rationale |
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
| **Wordplay transforms** | `$fn(arg, ...)` | *(unsupported)* | *(unsupported)* | `$` sigil (`$bank`, `$rot`, `$iso`, `$alt`, `$subseq`, `$drop`, `$phrase`) never collides with literal prefixes like `rev(...)` or `pre(...)`. |
| **Boolean operators** | `&` (AND), `\|` (OR), `!` (NOT) | `&`, `\|`, `!` | `&`, `\|` | Composable boolean logic within any slot (`p<X> & !pX`). |
| **Tuple slot separator** | `,` | *(single-word only)* | *(single-string only)* | Top-level `,` is unused in regex, Tisane, and Nutrimatic patterns, making multi-word slots visually distinct without shell escaping (`X, upX`). |
| **Per-slot dictionary selector** | `dict::pattern` | `-d` (global only) | *(single corpus)* | Enables cross-lexicon joins (`states::X, core::<1X>`). |
| **Side-constraint (`where`) clause** | `; constraint, ...` | *(unsupported)* | *(unsupported)* | Appends non-dictionary fodder equations and symmetry-breaking predicates (`; <XYZ> = clinteastwood, X <= Y`). |

---

### 2.2 Formal Grammar (EBNF) & Operator Precedence

```ebnf
Query          ::= SlotList ( ';' ConstraintList )?

SlotList       ::= Slot ( ',' Slot )*
Slot           ::= ( Ident '::' )? ( VarBind | OrExpr )
VarBind        ::= SpanVar ':' OrExpr

OrExpr         ::= AndExpr ( '|' AndExpr )*
AndExpr        ::= UnaryExpr ( '&' UnaryExpr )*
UnaryExpr      ::= '!' UnaryExpr | ConcatExpr

ConcatExpr     ::= Quantified+
Quantified     ::= PrefixAtom Quantifier?
Quantifier     ::= '*' | '+' | '?'
                 | '{' Int ( ',' Int? )? '}'

PrefixAtom     ::= '~' PrefixAtom
                 | Atom

Atom           ::= LowerLetter            (* 'a'..'z', case/accent-folded *)
                 | '.'                    (* any single canonical letter *)
                 | '@' | '#'              (* vowel / consonant macro *)
                 | '\' AnyChar            (* case-exact letter or literal punct/digit *)
                 | ' ' | '-' | '\''       (* explicit boundary punctuation when quoted/spaced *)
                 | CharClass              (* '[' '^'? (ClassItem | Range)+ ']' *)
                 | DigitVar               (* '0'..'9': 1-letter unification variable *)
                 | SpanVar                (* 'A'..'Z': 1+-letter unification variable *)
                 | '(' SpanVar ':' OrExpr ')'
                 | '(' OrExpr ')'
                 | '"' OrExpr '"'         (* phrase-literal / exact-space group *)
                 | AnagramExpr
                 | TransformCall

AnagramExpr    ::= '<' ConcatExpr ( ( '+' | '-' ) ConcatExpr )* '>'
TransformCall  ::= '$' Ident '(' ArgList? ')'
ArgList        ::= Arg ( ',' Arg )*
Arg            ::= OrExpr | Int '..' Int | Int

ConstraintList ::= Constraint ( ',' Constraint )*
Constraint     ::= PatternSide ( '=' | '!=' | '<' | '<=' | '>' | '>=' | '~' ) PatternSide
                 | 'distinct' '(' VarList ')'
PatternSide    ::= ConcatExpr | 'len' '(' Var ')'
```

#### Operator Precedence (Tightest to Loosest)
1. **Escapes, character classes & delimited groups**: `\c`, `[abc]`, `<...>`, `$fn(...)`, `(...)`, `"..."`
2. **Postfix quantifiers**: `*`, `+`, `?`, `{m,n}`
3. **Unary reversal**: `~` (`~X*` parses as `~(X*)`; write `(~X)*` to repeat a reversal)
4. **Concatenation (juxtaposition)**: `upX`, `p<X>`, `AYB`
5. **Boolean NOT**: `!` (`!pX` negates the concatenated pattern `pX`)
6. **Boolean AND**: `&` (`p<X> & !pX`)
7. **Boolean OR**: `|` (`unX | reX` — `&` binds tighter than `|`)
8. **Slot capture & dictionary qualifier**: `B: <pA>`, `states::X`
9. **Word slot separator**: `,`
10. **Side-constraint clause**: `;`

---

### 2.3 Variable Unification, Captures & Extraction Bindings

Variables share a **single query-wide unification scope** across slots and `&` conjunctions:

1. **Digit Variables (`0`–`9`)**: Bind to **1 canonical letter** (equivalent to `(0: .)`).
2. **Span Variables (`A`–`Z`)**: Bind to **`1..∞` canonical letters** by default (equivalent to `(X: .+)`).

#### Declarative Semantics & Captures
- **Order-Independent Unification**: Variables are declarative unknowns—`upX, X` and `X, upX` match the exact same pairs of words (only reversing the column order in the output: `upheld / held` vs. `held / upheld`). Every occurrence of `X` unifies to the same canonical letter sequence, allowing the planner to drive execution from whichever slot is most selective.
- **Length & Pattern Constraints on Span Variables**:
  - Quantifying a span variable constrains its canonical letter length: `X{4}` (`|X| = 4`), `X{3,6}` (`3 <= |X| <= 6`), or `(X: .*)` (`|X| >= 0`, permitting empty bindings `""`).
  - Inline pattern captures `(A: #+)` restrict `A` to match `#+` (`1+` consonants) while binding `A` for reuse in other slots.
- **Whole-Slot Captures (`B: expr`)**:
  - When a slot applies a nondeterministic transform such as `<pA>`, binding the slot to a variable (`B: <pA>`) captures the specific dictionary word matched by that slot:
    ```text
    A, B: <pA>, ~B
    ```
    For `A = "star"`, `<pA>` matches `"parts"` (binding `B = "parts"`), and `~B` verifies `"strap"`, emitting `star / parts / strap`.
- **Branching Across `|`**:
  - Variables referenced outside a disjunction (`X` in `X, unX | reX`) remain unified across both branches; variables occurring exclusively inside one branch of `|` are scoped locally to that branch.
- **Automatic Variable Extraction Metadata**:
  - Any bound variable that does not appear as its own standalone top-level slot (such as `1` in `states::X, core::<1X>` or `1, 2` in `1X2, X`) is emitted alongside each matched tuple (e.g., `Idaho / hairdo [1=r]`), automating feeder answer extraction during puzzle hunts.

---

### 2.4 Anagram Algebra (`<...>`) & Wordplay Transforms (`$fn`)

#### Multiset Anagram Expressions (`<...>`)
Inside `<...>`, concatenation builds a canonical letter multiset, `+` (implicit on concatenation) adds items to the multiset, `-` subtracts items from the multiset, and parenthesized `(subpattern)` items require a contiguous slice matching `subpattern` within the matched word.

**Identity Permutation Rule**: By default, `<X>` includes **all** permutations of `X`'s letters, **including the identity permutation `X` itself** (so `X, p<X>` matches both `late / plate` and `stray / pastry`). When a puzzle requires a strict non-identity rearrangement, combine with boolean negation (`X, p<X> & !pX`) or a constraint (`X, Y: <X>; X < Y`).

| Syntax | Meaning | Example |
| :--- | :--- | :--- |
| `<listen>` | Exact anagram of `listen` | `enlist`, `inlets`, `listen`, `silent`, `tinsel` |
| `<pear.>` (or `<pear + .>`) | Transaddition of 1 arbitrary letter ("blank tile") | `parse +S`, `reaps +S`, `spare +S` |
| `<post.*>` | Super-anagram (`0+` extra letters) | `post`, `stop`, `sports +RS` |
| `<pastes - .>` | Transdeletion (drop 1 letter from `pastes` and anagram) | `paste -S`, `pates -S`, `spate -S`, `tapes -S` |
| `<aadmort - .*>` | Sub-anagram (use any subset of rack `aadmort`) | `matador`, `armada -OT`, `drama -OT` |
| `<ehiktt. - .?>` | Rack `ehiktt` + 1 blank, omitting 0 or 1 rack letter | `thicket +C`, `hitter -K+R` |
| `<balderd(ash)>` | Rearrangement containing contiguous slice `"ash"` | `balderdash` |
| `p<X>` vs. `<pX>` | Prepend `'p'` to anagram of `X` vs. transadd `'p'` anywhere | `stray / pastry` vs. `star / parts` |

#### Built-In `$fn(...)` Transforms

| Transform | Semantics | Example |
| :--- | :--- | :--- |
| `~expr` / `$rev(expr)` | Exact canonical letter reversal of `expr`. | `X, ~X & !X` → `desserts / stressed` |
| `$bank(expr)` | Matches strings whose **set of distinct letters** equals that of `expr` (each distinct letter used `>= 1` time). | `X, $bank(X) & !<X>` → `desert / stressed` |
| `$subbank(expr)` | Uses only letters present in `expr` (subset of letter bank). | `X, Y: $subbank(X); len(Y) > len(X)` |
| `$rot(expr)` / `$rot(expr, k)` | Caesar-shifts `expr` by `k` (`1..25`), or by any uniform `k` in `1..25` when `k` is omitted (recording `[rot=k]`). | `X: .{5,}, $rot(X)` → `cheer / jolly [rot=7]` |
| `$iso(expr)` | Matches strings with the exact same letter-repetition pattern (cryptogram isomorph, enforcing distinctness across distinct positions). | `$iso(people)` → `proper`; `$iso(banana)` → `rococo` |
| `$alt(X, Y)` | Interleaves `X` and `Y` (`X[0] Y[0] X[1] Y[1] ...`, with `\|X\| == \|Y\|` or `\|X\| == \|Y\| + 1`). | `X, Y, $alt(X, Y)` → `shoe / cold / schooled` |
| `$odd(W)` / `$even(W)` | Extracts 1-indexed odd (`W[0]W[2]...`) or even (`W[1]W[3]...`) letters of `W`. | `W, $odd(W), $even(W)` → `schooled / shoe / cold` |
| `$subseq(expr)` / `$superseq(expr)` | Matches strings that are an ordered (non-contiguous) subsequence or supersequence of `expr`. | `X: .{4,}, $superseq(X) & !.*X.*` (kangaroo words) |
| `$drop(expr, k)` | Drops exactly `k` letters from `expr` while preserving the order of remaining letters. | `$drop(charm, 1)` → `char`, `chrm`, `carm`, `cham`, `harm` |
| `$phrase(expr)` | Allows `expr` to span **1 or more space-separated dictionary words** (Nutrimatic-style word splicing), scored by joint corpus frequency. | `$phrase($bank(aehimnprsw))` → `new hampshire` |

---

### 2.5 Single-Word vs. Multi-Word Queries

In puzzle solving, **"multi-word"** encompasses two distinct concepts that Wordlawn separates cleanly:

#### 1. Single-Slot Queries vs. Multi-Slot Tuple Queries (`,` and `;`)
- **Single-Slot Query** (no top-level `,` or `;`):
  - Evaluates one `OrExpr` and emits a 1-column ranked/sorted list of entries (`c.o..w.rd`, `<listen>`, `X .? ~X`, `(X:.{3,}).*X`).
- **Multi-Slot Relational Query** (top-level `,` present):
  - Splits into $k \ge 2$ ordered slots $S_1, S_2, \dots, S_k$. Every slot must independently match a valid dictionary entry in its target dictionary, emitting $k$-tuples `(w_1, ..., w_k)` under a shared variable binding environment:
    - `X, unX | reX` → **2-word pairs** where either `unX` or `reX` is valid (`tie / untie`, `write / rewrite`).
    - `X, unX, reX` → **3-word triples** where both `unX` and `reX` are valid (`do / undo / redo`, `wind / unwind / rewind`, `lock / unlock / relock`).
- **Side-Constraint `;` Clause**:
  - Every `,`-separated slot must exist in a dictionary, whereas puzzle fodder (such as `"clinteastwood"` or `"waterhegm"`) usually does not.
  - `;` introduces non-dictionary relational predicates over bound variables:
    - **Fodder equations (`=` / `~`)**: `X, Y, Z; <XYZ> = clinteastwood` constrains `X + Y + Z` to anagram `"clinteastwood"` without requiring `"clinteastwood"` to be a dictionary word.
    - **Inequalities & Symmetry Breaking (`!=`, `<`, `<=`)**: Eliminates self-pairs (`X, Y: <X>; X < Y`) and duplicate tuple orderings (`X <= Y, Y <= Z`).
    - **Length & Distinctness Predicates**: `len(X) < len(Y)`, `distinct(1, 2, 3)`.

#### 2. Single-Lexeme Slots vs. Multi-Word Phrases (`"..."` and `$phrase(...)`)
If unquoted slots implicitly spliced arbitrary space-separated phrases (as Nutrimatic does), `X, upX` would produce trivial grammatical fragments (`"the hill" / "up the hill"`) rather than lexical pairs (`held / upheld`). Wordlawn therefore defines three explicit space-handling tiers:

1. **Unspaced Slot (Default — Single-Lexeme Mode)**:
   - Matches single-word dictionary entries (`' '` excluded by default; internal hyphens/apostrophes such as `don't` are ignored during canonical letter matching unless escaped `\'`, `\-`).
2. **Quoted / Spaced Slot (`".{3} .{4}"` or `"new .*"`)**:
   - Explicit spaces `' '` match multi-word dictionary headwords (e.g., `"New York"`, `"ice cream"`) with word breaks at the exact specified positions (`-` inside `"..."` matches an optional space `' '?`).
3. **`$phrase(expr)` (or CLI `-p` / Phrase Mode)**:
   - Explicitly enables dynamic multi-word splicing across dictionary words, scored by corpus log-frequency with word-boundary penalties.

---

### 2.6 Puzzle-Hunt Query Cookbook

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
| **9** | **4-Word Re-segmentation** *($W_1 W_2 = W_3 W_4$)* | `AX, Y, A, XY` | `superb / owl / super / bowl`, `mans / laughter / man / slaughter` |
| **10** | **Orthographic Spoonerisms** | `(A:#+)(X:@.*), (B:#+)(Y:@.*), BX, AY; A < B` | `crushing / blow / blushing / crow`, `trail / snack / snail / track` |
| **11** | **Unknown Caesar-Shift Pairs** | `X: .{5,}, Y: $rot(X); X < Y` | `cheer / jolly [rot=7]`, `fusion / layout [rot=6]`, `pecan / tiger [rot=4]` |
| **12** | **Alternating-Letter Split** | `X: .{3,}, Y: .{3,}, $alt(X, Y)` | `shoe / cold / schooled`, `ale / lid / allied`, `tun / rat / truant` |
| **13** | **Non-Anagram Letter-Bank Pairs** | `X: .{5,}, Y: $bank(X); len(X) < len(Y)` | `desert / stressed`, `learns / arsenal`, `master / mattress` |
| **14** | **MSPH 12(3) *Dice*** *(Phrase from bank)* | `$phrase($bank(aehimnprsw))` | `new hampshire` |
| **15** | **MSPH 12(3) *Walk of Fame*** *(Drop 1 each)* | `$phrase($drop(charm,1)$drop(elton,1)$drop(chest,1)$drop(one,1))` | `charlton heston` |
| **16** | **MSPH 12(3) *Murder By Depth*** | `$phrase(<waterhegm> & $superseq(water))` | `wheat germ` |
| **17** | **Multi-Word Fodder Anagram** *(3 words)* | `X, Y, Z; <XYZ> = clinteastwood, X <= Y, Y <= Z` | `action / old / west` |

---

## 3. Dictionary Data Structures & Query Execution Engine

### 3.1 Limitations of `.tsd` and Nutrimatic `.index` for Relational Joins

On a dictionary $D$ of $N = 300{,}000$ curated words or $N = 6{,}000{,}000$ Wikipedia entries, naive multi-word evaluation requires $O(N^2)$–$O(N^4)$ work unless the dictionary provides sub-linear indexed probes across multiple projections:

- **Tisane `.tsd`**: Compresses words into sequential per-length Huffman bitstreams. It provides no $O(1)$ word-existence lookup, no prefix or suffix trie, no anagram multiset table, no letter-bank bitmask index, and no frequency scores.
- **Nutrimatic `.index`**: Stores a forward-only byte-packed frequency trie. It cannot walk suffixes (`.*ing`, `~X`), cannot jump directly to length buckets (`c.o..w.rd`), lacks anagram and letter-bank indexes, and discards display casing and punctuation metadata.

---

### 3.2 Unified Multi-Index Binary Format (`.wld`)

Wordlawn compiles dictionaries into an immutable, little-endian, 64-byte-aligned binary format (`.wld`) designed for zero-copy `mmap` loading (`mmap` on Linux/macOS, `CreateFileMapping` on Windows, and `io.ReaderAt` fallback). Every unique entry receives a dense `WordID` (`0 .. N-1`) ordered by `(canonLen, canonBytes, -logFreq)` so each canonical length $L$ occupies a contiguous `[startID, endID)` range:

```mermaid
flowchart TD
    subgraph WLD["Immutable mmap Dictionary File (.wld)"]
        HDR["Header + Alphabet Map + Length Bucket Ranges (L = 1..64)"]
        ARENA["Entry Arena: Canonical Bytes + UTF-8 Display + uint16 LogFreq + Category Flags"]
        FDAWG["Forward Minimized DAFSA (Prefix Walks + A* MaxSubtreeFreq)"]
        RDAWG["Reverse Minimized DAFSA (Suffix Walks + Reversal Joins)"]
        BITS["Bit-Sliced Position Masks: posBits[L][pos][letter] (64-bit Bitset Filtering)"]
        SIGS["Algebraic CSR Indexes: alphaMask (uint32 Bank) + anagIndex (64-bit Multiset) + diffIndex (Caesar)"]
    end

    QP["Cost-Based Relational Query Planner"] --> FDAWG
    QP --> RDAWG
    QP --> BITS
    QP --> SIGS
    FDAWG --> ARENA
    RDAWG --> ARENA
    BITS --> ARENA
    SIGS --> ARENA
```

#### Physical Index Components

1. **Length-Contiguous Entry Table & Frequency Scores (`ARENA`)**:
   - Stores packed canonical letter indices (`0..25`), deduplicated UTF-8 display strings (omitted when identical to ASCII lowercase canonical bytes), `logFreq: uint16` quantized log-probability scores, and `flags: uint8` (`IsLower`, `IsCapitalized`, `HasPunct`, `IsPhrase`).
   - Supports $O(L)$ exact membership lookup (`LookupWord(canon) -> (WordID, bool)`) via binary/interpolation search within `bucketRange[L]` or DAFSA path traversal.

2. **Forward & Reverse Minimized DAFSAs (`FDAWG` & `RDAWG`)**:
   - Minimized Deterministic Acyclic Finite State Automata share both prefixes and suffixes, reducing node counts by 4×–7× compared to unminimized tries.
   - Transitions are packed with a 26-bit `childMask: uint32` per state; `bits.OnesCount32(childMask & ((1 << c) - 1))` indexes the target transition in **$O(1)$** without binary search.
   - Each state records `maxLogFreq: uint16` across its reachable subtree, driving exact **A\* best-first enumeration** for `$phrase(...)` and top-$K$ queries.
   - `RDAWG` indexes reversed canonical words so suffix patterns (`.*tion`, `X, Xed`) and reversal joins (`X, ~X`) execute from the root without full-dictionary scans.

3. **Length-Partitioned Bit-Sliced Position Masks (`posBits[L][pos][c]`)**:
   - For each length $L \le 32$, position `pos` $\in 0..L-1$, and letter $c \in 0..25$, stores a `[]uint64` bitset over `bucketRange[L]`.
   - Fixed-length templates (`c.o..w.rd`, `@#@#@#`) intersect 64 candidate words per CPU bitwise `AND` instruction before decoding any strings.

4. **Algebraic Signature CSR (`Compressed Sparse Row`) Tables**:
   - **`alphaMask[WordID] -> uint32` + `bankIndex` (`uint32 -> []WordID`)**:
     - Encodes each word's distinct letter set in 26 bits of a `uint32`.
     - Answers `$bank(X)` in **$O(1)$** via `bankIndex[mask]` and prunes >98% of sub-anagram (`(wordMask & ~poolMask) == 0`) and super-anagram (`(wordMask & reqMask) == reqMask`) candidates in a single bitwise instruction.
   - **`anagIndex` (`uint64` Multiset Hash $\to$ `[]WordID`)**:
     - Maps 64-bit multiset hashes of letter-count vectors `cnt[0..25]` via CSR offsets to matching `WordID`s (verifying exact counts on lookup), making `<listen>`, `X, p<X>`, and `X, <1X>` **$O(1)$** probes.
   - **`diffIndex` (`uint64` Zero-Normalized Caesar Signature $\to$ `[]WordID`)**:
     - Maps `[(w[i] - w[0]) mod 26]` to `[]WordID`, finding Caesar-shift pairs (`$rot(X)`) in **$O(1)$** per candidate rather than 25 separate trie lookups.

#### Estimated `.wld` Footprint

| Component | 300k Curated Words | 6M Entries (Wikipedia) |
| :--- | :---: | :---: |
| Header + Bucket Metadata | 8 KB | 8 KB |
| Entry Arena + Offsets + `logFreq` + Flags | ~4.4 MB | ~95 MB |
| Forward + Reverse Minimized DAFSA | ~3.2 MB | ~68 MB |
| Bit-Sliced `posBits` | ~1.6 MB | ~32 MB |
| `alphaMask` + `bankIndex` CSR | ~2.8 MB | ~48 MB |
| `anagIndex` + `diffIndex` CSR | ~3.4 MB | ~55 MB |
| **Total `.wld` Size (`mmap`-ready)** | **~15.4 MB** | **~298 MB** |

---

### 3.3 Cost-Based Relational Query Planner

Queries compile into a **Constraint Hypergraph** (variables and word slots connected by prefix/suffix, concatenation, multiset, bank, shift, or subsequence relations). Using exact `.wld` cardinality metadata (`bucketCounts[L]`, subtrie sizes, bitset popcounts), the planner chooses physical join operators that minimize intermediate cardinalities:

```mermaid
flowchart LR
    Q["Query String"] --> P["Lexer & Parser"]
    P --> BIND["Variable Unification & Length-Interval Solver"]
    BIND --> OPT["Cost-Based Join Planner"]
    OPT --> EXEC["Streaming Join Operators (Subtrie Lockstep / CSR Hash Join / Partitioned Split / Exact Cover)"]
    EXEC --> RANK["Joint Log-Frequency Top-K Priority Queue / Stream"]
```

- **Prefix/Suffix Subtrie Lockstep (`X, upX`)**: Walks the `"up"` subtrie of `FDAWG` (~1,400 words rather than 300,000) in lockstep with the root of `FDAWG` to validate `X` simultaneously.
- **CSR Signature Hash Join (`X, p<X>`)**: Walks the `'p'` subtrie (~24,000 words), computes the multiset hash of the suffix after `'p'`, and probes `anagIndex` in $O(1)$ to emit `(X, pY)`.
- **Small-to-Large Cross-Dictionary Join (`states::X, core::<1X>`)**: Scans the 50 entries of `states` and probes `core.anagIndex` for each `c` in `'a'..'z'` (`1,300` $O(1)$ lookups).
- **Partitioned Split Hash Join (`(A:#+)(X:@.*), (B:#+)(Y:@.*), BX, AY; A < B`)**: Scans words once to group valid onsets by rime (`rime -> []onset`), then pairs rimes sharing at least two distinct onsets `(A, B)`.
- **Pruned Sub-Anagram Exact Cover (`X, Y, Z; <XYZ> = clinteastwood`)**: Walks `FDAWG` bounded by `fodderCounts[26]` to extract the ~300–800 valid sub-anagram words of `"clinteastwood"`, then solves exact multiset cover branching on rarest remaining letters first.

---

## 4. Codebase Architecture

Wordlawn is structured as a standalone **Pure-Go (`CGO_ENABLED=0`)** repository orchestrated with **Bazel (Bzlmod)** alongside standard `go build` / `go test -race` compatibility:

- **`pkg/syntax`**: Zero-dependency lexer, recursive-descent parser, macro expander, variable scope resolver, and length-interval static analyzer with exact byte-span diagnostics.
- **`pkg/wld`**: `.wld` binary builder, cross-platform `mmap` / `io.ReaderAt` reader, minimal DAFSA compiler, bit-sliced mask builder, CSR signature indexes, and importers for plain/TSV frequency wordlists and Tisane `.tsd` files.
- **`pkg/match`**: Single-word & sub-span evaluator (bit-sliced pre-filter, DAFSA walker, backtracking/unification VM, `<...>` multiset matcher, and `$fn` transforms).
- **`pkg/plan` & `pkg/search`**: Constraint hypergraph builder, cost-based join order optimizer, physical relational join executors, `$phrase` A\* splicer, and joint-frequency ranking engine.
- **`cmd/wordlawn-cli`**: Command-line and interactive REPL search utility supporting human-readable `w1 / w2 [var=val]` output, `--format json|jsonl|csv`, dictionary alias bindings (`-d core=core.wld`), and `-p` phrase mode.
- **`cmd/wordlawn-build`**: Compiler and inspector CLI converting `.txt`, `.tsv` (word + frequency), and `.tsd` dictionaries into indexed `.wld` files.
