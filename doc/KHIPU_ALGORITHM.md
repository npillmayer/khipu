# Overall Algorithm to Shape Text into Type

This document describes how a styled paragraph of text is turned into lines of
positioned glyphs. It describes the intended design. How far the code has got,
known deviations from the design and limitations are collected in
[Implementation Status](#implementation-status) at the end.

For supported client calls, start with the [quick start](../README.md#encode-and-break-a-paragraph)
or [prepared-paragraph guide](PREPARED_PARAGRAPHS.md). This is an architecture
reference; the [contract index](README.md#contract-references) identifies the
canonical rules, and the [integration record](history/INTEGRATION_HISTORY.md) retains
the staged implementation history.

Jump to [knotting](#phase-1-khipu-knotting), [breaking](#phase-2-line-breaking),
[bidi ordering](#phase-3-line-local-bidi-ordering), [freezing](#phase-4-freezing-the-khipu),
or [the code map](#code-map).

The process has five phases:

1. **Knotting** converts the styled paragraph from characters into glyphs and
   groups the glyphs into an elastic, logically ordered sequence of knots, the
   *khipu* `K`.
2. **Line breaking** chooses a sequence of breakpoints in `K`.
3. **Line-local bidi ordering** computes the visual order of each chosen line.
4. **Freezing** distributes the remaining width of each line among its elastic
   knots and produces final, fixed-width lines.
5. **Visual representation** (box construction, glyph placement, rendering)
   happens later and is outside the scope of this module.


## Input Model

The input is a sequence of runes forming a styled paragraph of text. Styles are
nested, i.e. they form a hierarchy. Examples of styles are "*boldface*", a font
change or a color change. Styles are projected onto the runes out-of-band. In a
previous stage an HTML parser will have converted HTML and CSS into a styled
paragraph, where the style hierarchy is held in a tree-like structure. For every
rune in the input sequence, the style hierarchy can tell the exact style that
applies to it.

The paragraph carries a bidi resolution (UAX#9) computed for the whole
paragraph. Original source bytes are preserved as provenance throughout all
phases. Source ranges use half-open UTF-8 byte offsets or scalar indices into
the original paragraph; shaped discretionary replacements have separate local
input coordinates. See the [coordinate contract](FROZEN-API.md#replacement-coordinates).
If text is to be normalized, normalization must happen before styled ranges are
established.

Non-discardable inline items (e.g. inline-blocks or images) enter through
`ParagraphInput.Atomics`: anchors identify U+FFFC occurrences, and binding supplies
fixed signed advances. They bypass shaping and style resolution. See
[inline objects](#inline-objects) and the [prepared-paragraph guide](PREPARED_PARAGRAPHS.md).

The first phase converts the rune sequence into a sequence of glyphs. Glyphs are
selected from a font. Each glyph carries positioning information, sizing
information, a cluster ID and other metadata. In general, we translate from the
realm of characters (input paragraph) to the realm of glyphs (khipu).

The rune sequence is broken into runs. Runs are the input for text shaping
(with a tool like HarfBuzz). All runes of a single run share the same shaping
parameters.


### Param-Environments

Each run `R` is associated with a Param-Environment `P`, which determines
properties for each rune `c` in the run: `P(c) = P(R)` for every `c` in `R`.
The properties of `P` are:

- selected `font` and its `emSize`
- the font `features` to apply (OpenType feature settings, possibly limited to
  sub-ranges of the run)
- current script `script`
- current language `lang`
- current `bidi` direction (LTR or RTL)
- treatment of inter-word spaces: `spacing`, either `elastic` or `fixed`

The top-level paragraph has `P(¶)`, which provides default values for all
properties. Defaults are applied independently to every style span; they are
never inherited from the preceding span.

Example: for a rune `c`, `P(c).font` denotes the font associated with `c`
through the Param-Environment active for the run containing `c`.

Param-Environments result from the paragraph's style hierarchy. Logically, the
hierarchy is flattened into a sequence of property sets. This does not restrict
the memory layout, but conceptually every run is associated with a full set of
properties relevant for paragraph layout.

Styles are always translated into concrete properties by a style resolver, e.g.
"*bold*" is translated into a bold font face. `P(R)` is uniform for all
properties that influence shaping.

Script changes are expressed as style spans. Run preparation does not detect
scripts automatically or subdivide runs for them; the style resolver supplies
script and language.


### Bidi Intervals

Paragraphs may contain character sequences in mixed LTR and RTL scripts. These
sub-sequences are described as bidi intervals, denoted `B`. Bidi intervals are
independent of (orthogonal to) style spans. Each `B` has a direction, either
`LTR` or `RTL`. Isolates form intervals of their own, even if style and
direction agree with their neighbors.

The paragraph's resolved embedding levels are retained for line-local ordering
after line breaking. Runs do not store a numeric embedding level; they only
store the direction needed for shaping and later glyph placement.

Shaping runs are the intersections of bidi intervals with style spans. When a
style span crosses a bidi interval boundary, the span is split.

Example: a paragraph of English text contains two Hebrew words. The second
Hebrew word and the first English word after it are set in boldface. The bidi
interval boundary after the second Hebrew word splits the bold span in two: the
Hebrew word is still bold, and so is the following English word, but they are
shaped as two separate runs.

Bidi control characters are not passed to the shaper. They still occupy
positions in the source, so runs may be separated by gaps.


### Clusters

Every output glyph `g` "stems from" one or more characters `c` of `R`. This
relation is expressed through cluster IDs. A cluster ID is the original scalar
index of the first character of the cluster, so glyphs can always be related
back to the original source, across all runs.

A cluster is the smallest unit that may be associated with a source range.
Knots never split a cluster, and no line break may occur inside one.

Bidi interval boundaries and `P(R)` remain associated with every cluster for
later stages (reshaping for hyphenation, glyph placement).


### Unicode Annexes

Segmentation of the rune sequence follows the Unicode annexes. Three are
relevant:

- **UAX#14 (line breaking)** classifies the position after every character.
  `U(c)` denotes the line-break penalty after input character `c`: a prohibited
  break has `U(c) = ∞`, a mandatory break has `U(c) = -∞`, and every allowed
  break has `U(c) = 0`. Hard-break classes (BK, LF, NL, CR) are always
  mandatory, even where the additive rule contributions would cancel each other
  out; CR LF counts as one separator.

  The finite rule weights computed by UAX#14 only express "allowed"; they are
  not typographic preferences. Used as TeX penalties, their (negative) squares
  would reward every additional line. Preferences can still be expressed by
  penalties on hand-built knots or on discretionary fragments.
- **UAX#29 (word boundaries)** yields boolean word-boundary hints. These are
  kept separate from line-break penalties: a word boundary does not permit a
  line break, and a line-break opportunity need not coincide with a word
  boundary. Word hints only partition knots; they never influence demerits,
  glue classification, elasticity or discardability.
- **UAX#9 (bidi)** is used for run construction (see above) and again for
  line-local ordering after line breaking.

Interpreting the annexes belongs to the character realm. The analysis runs over
the complete, intact paragraph before shaping starts; style and bidi boundaries
never reset it. The result is a **source-boundary table** with one entry after
every original scalar, containing the byte and scalar end positions, the final
line-break penalty, the word-boundary flag, a soft-hyphen flag and an LF flag. Characters
not passed to the shaper (bidi controls) keep their entries. The end of the
paragraph has no entry of its own; generated fill closes remaining material.
A terminal LF already closes the paragraph and needs no additional fill knot.

The table is metadata. A finite penalty does not permit a break inside a shaped
cluster.


## Pseudo-Code Notation

- "[ … ]" denotes pseudo-code lines or blocks
- ":" introduces a sub-block
- "//" denotes code comments
- ":=" details a block into sub-blocks

The algorithm relies on a streaming shaper: it reads runes on the input end and
pushes glyph and positioning information into a buffered channel on the output
end. This decouples the character realm from the glyph realm and makes the
responsibilities of both sides easier to reason about. The shaper always
produces glyphs in logical order, also for RTL runs.


## Phase 1: Khipu-Knotting

Knotting is all-or-nothing: either the complete paragraph is published as a
khipu, or an error is returned and nothing is published.

### Character Input End

```
[ Analyze the complete original paragraph into the source-boundary table ]
[ Suppress ordinary breaks at soft hyphens (U+00AD); keep their positions ]
[ Intersect bidi intervals with style spans ]
[ Resolve each contributing style span once; prepare run parameters P(R) ]
[ Publish the immutable run and boundary tables before starting the producer ]
[ In the producer goroutine, for every prepared run `R` in logical order ] :
    [ Check cancellation and cluster-ID bounds ]
    [ Set the shaper's initial cluster to R's original scalar start ]
    [ Call Shape with P(R) and a reader over R's original text, omitting U+00AD ]
    // The shaper assigns cluster anchors; source penalties are already final
[ Finish the stream; report producer completion separately from glyph output ]
```

with

```
[ Intersect bidi intervals with style spans ] :=
    [ Use the paragraph's retained bidi resolution, without modifying it ]
    [ Obtain flattened style spans in original source-byte coordinates ]
    [ For each logical bidi segment B, including nested isolates ] :
        [ Visit style spans S overlapping B ]
        [ Compute from = max(B.From, S.From), to = min(B.To, S.To) ]
        [ For each nonempty intersection [from, to) ] :
            [ Record source byte/scalar ranges, originating style span and B.Dir ]
    [ Merge an intersection holding only soft hyphens into its neighbor ]
        // only within the same style span and direction, with contiguous source
    [ Retain the bidi resolution for splitting at the chosen line boundaries ]
```

Notes:

- Traversal uses the logical bidi segments. Splitting the bidi resolution is
  reserved for the line boundaries chosen by the line breaker.
- Feature ranges refer to scalar positions in the original style span. They are
  clipped and rebased for each shaping run, and once more when soft hyphens are
  removed from the shaper input. Empty overlaps are omitted.
- Soft hyphens are removed before shaping, not after, so that ligatures and
  joining across the marker are not disturbed. Glyph anchors returned by the
  shaper are mapped back to original scalar positions before cluster assembly.
- Setting the initial cluster for each run (rather than only for the first)
  keeps cluster IDs in original coordinates across omitted controls.

### Glyph Output End

The consumer runs on the calling execution path. It observes glyph output and
producer completion independently: channel closure does not imply success, and
producer success does not mean that buffered glyphs have been consumed.

```
[ Initialize cluster assembler and knot accumulator ]
[ Observe glyph output and producer completion ] :
    [ Map glyph anchors back to original scalar positions ]
    [ Validate glyph anchors and assemble complete clusters ]
    [ Associate each cluster with its run and original source span ]
    [ Reject mandatory breaks inside inseparable clusters ]
    [ Separate knots at line opportunities, word hints, run/class changes or gaps ]
    [ Preserve the source penalty and exact break position ]
    [ Accumulate fractional widths and retain owned glyph records ]
[ On any failure, cancel and join the producer; discard everything ]
[ After output is drained and producer and shaper succeeded ] :
    [ Complete the last cluster and the last knot ]
[ Merge independent source LF controls with clusters and atomics in logical order ]
[ Unless the last retained item is an LF control ] :
    [ Prohibit the break after the final content knot ]
    [ Append one non-discardable ParFillSkip knot carrying a mandatory break ]
[ Publish knot planes and the textbox shaping arena into a new khipu `K` ]
```

**Cluster assembly.** Consecutive glyphs sharing an anchor form a cluster.
Anchors must not decrease. A cluster ends at the next anchor in its run, or at
the end of its run; it never extends into the next run or across omitted
controls between runs. Glyph order and signed font-unit positions are preserved.
Each cluster records its run and the source penalty at its end.

Missing anchors cannot tell a ligature from characters the shaper omitted.
Interior and trailing omissions are therefore included in the preceding
cluster's span. Leading omissions and completely silent runs remain glyphless
*source gaps*; no glyph clusters are invented for them.

**Knot formation.** Completed clusters are grouped into knots. A new knot starts
at:

- a permitted line break (finite penalty) or a mandatory break,
- a word-boundary hint,
- a change of run,
- a change of whitespace class (see below),
- a glyphless source gap.

LF is excluded from shaping runs and retained as an independent control knot.
Cluster interiors are never split. For other glyphless source gaps, the strongest
penalty within the gap is attached to the preceding knot (the earliest position
on ties), and its exact source position is recorded separately from the knot's
glyph-bearing span. No placeholder knot is created, so optional alternatives
with identical geometry collapse into one.

**Knot classification.** Each knot's original source range (ignoring soft
hyphens) determines its kind and elasticity:

```
[ Create a knot `k` for the collected clusters ] :=
    [ If the source range consists only of whitespace ] :
        [ Create a discardable glue knot `k` with its shaped natural width ]
        [ If it consists only of U+0020 and P(R).spacing is elastic ] :
            [ Derive stretch and shrink as percentages of the natural width ]
        [ Else ] :  // NBSP, other or mixed whitespace
            [ Keep the width fixed ]
    [ Else ] :  // letters, punctuation, or clusters mixing text and space
        [ Create a non-discardable textbox `k` retaining its glyphs ]
```

Widths are accumulated from glyph advances in fractional design units and
rounded once per knot. Elastic bounds are computed from the unrounded natural
width. Glyph offsets position ink and do not contribute to width. See
[WHITESPACE.md](WHITESPACE.md) for the space-elasticity policy. Kerning is part
of the shaped advances, so the encoder produces no separate kern knots.

Source spaces are retained as knots. Line breakers trim discardable knots at
line edges.

**Mandatory breaks.** LF is a first-class `KTHardBreak` with exact source
provenance, zero fixed width and no discardable flag. It closes a line even
without glyphs. It separates shaping runs before cluster assembly, preserving
original source and feature coordinates. A terminal LF replaces generated fill,
so EOF cannot produce an extra line. Both breakers and intrinsic measurement
honor each control, and exact checkpoints advance past it on selection.
Other separators retain their existing narrower policy: unsupported glyphless
mandatory gaps or mandatory boundaries inside inseparable clusters fail with
`ErrUnrepresentableMandatoryBreak`. Optional interior breaks stay suppressed.

### Khipu Storage

The khipu stores knots in aligned struct-of-arrays planes: natural, minimum and
maximum width, penalty, source position and length, kind and flags. Line
breakers only read these planes. Everything needed by later phases is kept
out-of-band, in an arena owned by the khipu:

- flat glyph records, cluster-to-source mappings and box ranges for every
  textbox, in font units,
- shared run contexts (`P(R)` with its source range), so that a box can be
  reshaped later (e.g. for hyphenation); feature ranges remain relative to the
  original run and must be clipped and rebased for reshaping,
- source provenance and exact break position for every knot, including glue,
- the source-boundary table.

Arena entries are referenced by owner-local indices, not by pointers into
growable slices. Glue and the paragraph fill have no glyphs. Clusters mixing
text and space remain textboxes and keep all their glyphs. The original styled
paragraph and immutable font services are shared, not copied, and must stay
unchanged while the khipu is in use.

Glyphs are knotted in logical order.

#### Retained Storage Map

This is the current private storage layout, alongside the design pseudocode above.
One zero-based knot index addresses all working SOA planes. Box IDs are one-based;
zero means no retained text box, not the first box.

```mermaid
flowchart TB
    I["Knot index i"] --> V["W, MinW, MaxW, Penalty,<br/>Pos, Len, Kind, Flags at i"]
    I --> S["shaping.sources at i:<br/>original provenance, breakAfter, atomic ID"]
    I --> R["boxRefs at i"]
    R -->|0| N["No text box: glue, fill or atomic item"]
    R -->|b greater than 0| B["shaping.boxes at b-1"]
    B -->|context index| C["Prepared run:<br/>font, scale, features, input range"]
    B -->|cluster range: start..end| K["Stored clusters:<br/>input spans + glyph ranges"]
    B -->|glyph range: start..end| G["Flat retained glyph records"]
    K -->|glyph ranges| G
    V --> Q["KnotByIndex: detached elastic metrics"]
    B -. "selected records survive Freeze" .-> F["Frozen origins: source, box, atomic, fragment role"]
    F --> X["Knot: final value / CopyText: copied slices"]
```

All ranges are half-open. Context, cluster and glyph indices are zero-based,
private and arena-local. Box/source metadata describes original provenance;
replacement contexts and cluster inputs use replacement-local coordinates.
`CopyText` rebases cluster glyph ranges into its returned slice and keeps font
services shared. Silent replacement boxes can have empty glyph ranges; absence
of glyphs is not absence of a box. Frozen output keeps final widths and origins,
not the elastic W/MinW/MaxW planes or break opportunities.


## Phase 2: Line Breaking

**Prerequisites**:
- Khipu `K` holds the information used for line breaking in-band as knots.
  Information for later stages is held out-of-band.
- Knots are in logical order.
- UAX rules have been translated into knot penalties.
- Paragraph shape (target width per line number) and left/right skips are
  supplied as shared paragraph parameters. Line breaking and freezing must use
  the same parameters.

```
[ Find line breaks for `K` ] :=
    [ Obtain target line widths from the paragraph shape ]
    [ Run the chosen line-breaking algorithm over `K` in logical order ] :
        [ Consider permitted knot boundaries as candidate breakpoints ]
        [ Honor forced and prohibited breaks ]
        [ For each candidate line ] :
            [ Include any PostBreak fragment carried from its starting breakpoint ]
            [ Exclude discardable material at the line edges ]
            [ Include left/right skip dimensions ]
            [ Calculate natural width and available stretch/shrink ]
            [ Evaluate the candidate according to the chosen algorithm ]
            [ If the algorithm permits and requests discretionary lookup ] :
                [ Identify the textbox to consider ]
                [ Request candidates from the Khipukamayuq ]
                [ Evaluate each candidate using PreBreak instead of the full textbox ]
                [ Associate PostBreak with the continuation after that break ]
        [ Choose the breakpoint sequence according to the algorithm ]
        [ If no feasible sequence exists, fall back to over-/underfull lines ]
    [ On success ] :
        [ Replace the discretionary choices stored in `K` with the applied ones ]
        [ Return the ordered breakpoint sequence ]
    [ On failure, leave the choices of an earlier run untouched ]
```

Both first-fit and Knuth-Plass follow this outline. Choices are collected
during the run and published only when it succeeds; a failed run must not leave
a partial or cleared selection behind. Alternatives discovered during a failed
run may stay in the paragraph's cache.

### Width Model and Badness

A knot's elasticity is the triple (`MinW`, `W`, `MaxW`). Its stretch is
`MaxW - W`, its shrink `W - MinW`. Infinite stretch of order fil, fill and filll
is encoded by sentinel values of `MaxW`. Shrink is always finite.

For a candidate line with natural width `w`, target width `t`, total finite
stretch `Y` and total shrink `Z`, the adjustment ratio is, as in TeX:

- `r = (t - w) / Y` if the line is short (`w < t`),
- `r = (t - w) / Z` if the line is long (`w > t`),
- `r = 0` if `w = t`.

Freeze handles infinite stretch symbolically: the highest fill order absorbs
positive slack, leaving finite material unchanged and reporting ratio zero.
Knuth–Plass search uses numerical width summaries, including fill sentinels,
so its ratio is an approximation rather than exact symbolic fill arithmetic.
Search badness is `100·|r|³`, truncated and capped at 10000 (`inf_bad`). A short
line without any stretch has badness `inf_bad`.

For the implemented search:

- A line whose minimum width exceeds the target is **infeasible** regardless
  of tolerance. Retirement waits until discretionary rescue and boundary commit
  have finished, including insertion of any final-pass fallback. Early retirement
  is enabled only when nonnegative minima and bounded sums make it safe; signed
  inputs can become feasible at a later boundary. Forced boundaries still block
  every earlier state. A state is a breakpoint together with its completed-line
  count, which determines the next target width. Retiring working state preserves
  the predecessor history needed to reconstruct results.
- A line with `r > 1` is feasible, merely bad. Whether it is acceptable depends
  on the tolerance of the current pass.

### Knuth-Plass

```
[ Find line breaks using Knuth-Plass ] :=
    [ Run a first pass without discretionaries, using PreTolerance ]
    [ If no acceptable complete path was found ] :
        [ Run a fresh second pass with discretionaries enabled, using Tolerance ]
            // final pass if EmergencyStretch <= 0
    [ If still no acceptable path was found and EmergencyStretch > 0 ] :
        [ Run a fresh emergency pass like pass 2, adding EmergencyStretch ]
        [ to finite stretch for short-line badness calculation ]
            // always the final pass
    [ Choose the complete path with the lowest total demerits ]
    [ Collect its breakpoints backwards and reverse the sequence ]
```

Only the **final pass** may fall back to over-/underfull lines (see the pass
structure below). Earlier passes fail without a fallback, which triggers the
next pass. Fallback permits poor fits, but provider/geometry errors still abort
the call and an exhausted search returns `ErrNoBreakpoints`.

**Emergency pass.** Its purpose is to prefer loose lines over overfull ones:
text protruding into the margin is considered worse than wide spaces. The pass
relaxes exactly one constraint, the apparent stretchability of a line during
badness calculation. For a short line with shortfall `s` and real finite
stretch `Y`, badness becomes `100·(s/(Y+E))³` instead of `100·(s/Y)³`, where
`E` is `EmergencyStretch`. Consequently, loose lines whose badness exceeded the
tolerance may become acceptable, lines without any stretch get a finite
badness, and since `E` is the same for every line, looseness tends to be spread
evenly across the paragraph. Shrink is not relaxed
(minimum-width overflow remains infeasible under virtual stretch alone), and
tolerance, penalties, forced/prohibited breaks and demerits are the same as in
pass 2. Discretionary lookup works as in pass 2, but is triggered by the
emergency-adjusted badness (see below).

`E` only influences the choice of breakpoints. It is not added to any knot, and
freezing sets each line with its real glue only. A line chosen thanks to `E`
can still require more stretch than its real capacity and report `FitUnderfull`.
Emergency search improves the available path choices without promising a
physically well-fitting result.

Each pass has the following structure. The
[boundary diagram](KNUTH+PLASS.md#boundary-transaction-and-lifetimes) also shows
working-state and predecessor-history lifetimes.

```
[ Run a Knuth-Plass pass ] :=
    [ Initialize the root state before the first knot ]
    [ Initialize the set of active breakpoints with the root ]
    [ Scan knots in logical order ] :
        [ In passes 2/3, cache explicit candidates at the current textbox ]
        [ Snapshot the horizon; advance eligible existing states once ]
        [ In passes 2/3, evaluate discretionaries, request rescue, and activate successors ]
        [ At each permitted or forced breakpoint `E` ] :
            [ Snapshot the expanded horizon, including discovered successors ]
            [ For each predecessor state `S` that has reached this boundary ] :
                [ Evaluate the candidate line from `S` to `E` ]
                [ Remember the best fallback transition and any eligible retirement ]
                [ For an acceptable ordinary candidate ] :
                    [ Calculate line demerits and accumulated path cost ]
                    [ Keep the cheapest predecessor for this breakpoint and line count ]
            [ If `E` is unreached and forced or no working state can survive ] :
                [ In the final pass, insert the best fallback while its source is live ]
                [ Otherwise this pass has no complete path ]
            [ Retire eligible working states; preserve predecessor history ]
            [ If `E` is forced, retire all other states and require `E` to be reached ]
        [ For the built-in rectangular shape, compact the completed ordinary boundary ]
            [ Keep the cheapest completed-line state; equal costs prefer fewer lines ]
    [ Compare complete states reaching the paragraph end ]
    [ Report the best path and its quality, or failure ]
```

Demerits follow TeX: `(LinePenalty + b)² ± p²` for line badness `b` and break
penalty `p`, plus extra demerits for hyphenated lines. See
[KNUTH_PLASS_SCORING.md](KNUTH_PLASS_SCORING.md) and [KNUTH+PLASS.md](KNUTH+PLASS.md).

**Merging line counts.** States at the same breakpoint that differ only in the
number of lines before them face different futures only if the remaining lines
differ in width. Where the paragraph shape guarantees that all following lines
have the same target (TeX: after the last special line of `\parshape`), the
cheapest of these states dominates the others, which can be dropped (equal
costs keep the one with fewer lines). This keeps the number of states per
breakpoint constant instead of growing with the paragraph. Merging requires
that nothing else in the scoring depends on the line number, and it applies
only to breakpoints that cannot later receive a better predecessor
(discretionary breakpoints discovered retroactively can).

Discretionaries are discovered lazily. Shaping hyphenation alternatives is
costly, so passes 2 and 3 only request them where a line suggests that
hyphenation could help: a line whose badness exceeds `PreTolerance` or which is
overfull. For a loose line the next textbox that did not fit is considered, for
a tight or overfull line the last textbox on the line. The emergency pass uses
its emergency-adjusted badness for this decision. This is a deliberate
deviation from TeX, which hyphenates every word in pass 2; it may miss
solutions that hyphenate a different word. Explicit soft hyphens are requested
whenever the scan reaches a textbox that contains one. See
[HYPHENATION.md](HYPHENATION.md).

### First-Fit

First-fit scans knots once and greedily commits the last feasible breakpoint
when the current line no longer fits. If a single textbox overflows, it tries
to split it with a discretionary alternative. If nothing fits, the line is set
overfull. See [FIRSTFIT.md](FIRSTFIT.md).

### Over- and Underfull Lines

Poor fit alone need not cause failure. Both breakers can fall back to lines
that are overfull (too long even at maximum shrink) or
underfull (badness above the tolerance), and freezing sets those lines as
described [below](#over--and-underfull-lines-1). Invalid geometry, provider errors,
or an exhausted search still return an error without publishing partial choices.


## Phase 3: Line-Local Bidi Ordering

Line breaking operates entirely in logical order. Only after the final path has
been chosen is the retained bidi resolution split at the same source
boundaries. We split the resolved levels, not an already computed ordering, and
then compute an ordering separately for each line.

```
[ Map the chosen breakpoints to source byte positions `lineEnds`; stop on error ]
    // ordinary breaks via the source-boundary table,
    // selected discretionaries via their original source split position
[ Materialize logical lines, recording each line's trailing source-glue interval before trimming ]
[ Let `remaining` be a deep copy of the paragraph's resolved bidi levels ]
[ For every `lineEndByte` in `lineEnds`, in logical paragraph order ] :
    [ If this is not the final line ] :
        [ `lineLevels, remaining = remaining.Split(lineEndByte)` ]
    [ Else ] :
        [ `lineLevels = remaining` ]
    [ If this line has a trailing source-glue interval `[from, to)` ] :
        [ Reset its levels to the paragraph level (rule L1); stop on error ]
    [ Store the reordering of `lineLevels` as this line's `Ordering` ]
```

Then the knots of every line are arranged in physical left-to-right order,
independently of the paragraph's base direction:

```
[ Arrange the line's knots using its `Ordering` ] :=
    [ For every `run` in `Ordering.Runs` ] :
        [ For every source `segment` of `run`, in physical left-to-right order ] :
            [ Locate the knots associated with `[segment.From, segment.To)` ]
            [ Arrange them in the segment's directional traversal order ]
            [ Preserve the glyph sequence within each box and its direction ]
    [ Place the final ParFillSkip at the paragraph's trailing physical edge ]
        // right for LTR paragraphs, left for RTL paragraphs
    [ Reject unsupported source-less material rather than guessing its position ]
```

Design rules:

- All bidi positions are half-open UTF-8 byte offsets into the original
  paragraph, never knot indices or cluster IDs. Splitting preserves these
  coordinates across lines. A run can consist of noncontiguous source
  intervals.
- A selected discretionary needs its original source split position and the
  provenance of its fragments. The length of the shaped PreBreak text is no
  substitute: substitutions or inserted glyphs may change it. The final
  ParFillSkip maps to the paragraph end, not to an additional character.
- Source coverage and the L1 glue interval are recorded before trimming:
  discarded spaces still take part in bidi line-boundary calculation even
  though their knots are not emitted.
- Boxes must not cross directional segment boundaries. A segment may cover
  several boxes, which are ordered directionally, but glyph arrays inside boxes
  are not reversed here. Later placement must honor their direction, because
  the shaper emits glyphs in logical order.
- Selected fragments with original provenance, even those without glyphs, are
  placed as indivisible boxes.
- The paragraph direction used for placing the final fill comes from the
  paragraph's bidi resolution, not from a run or a configured default.
- The paragraph's bidi resolution and the logical lines are not modified, so
  ordering can be retried.


## Phase 4: Freezing the Khipu

**Prerequisites**:
- A sequence of breakpoints into `K`, as returned by a line breaker.
- The selected discretionaries of that same line-breaking run.
- A line-local bidi `Ordering` for each line.
- The same paragraph shape and left/right skips used during line breaking.

```
[ Make the first knot of `K` the start `S` of the current line ]
[ For every breakpoint `E` ] :
    // The sub-khipu from `S` to `E` is the current line
    [ Remove discardable knots at both line edges ]
    [ Replace a selected discretionary textbox, if present ]
    [ Arrange the line's knots using its `Ordering` ]
    [ Place the left/right skips in explicit physical edge slots ]
    [ Snapshot the target width `LineLength(lineNumber)`, line numbers starting at 1 ]
    [ Calculate delta = target width - natural width, both including the skips ]
    [ Distribute delta among the elastic knots of the line ]
    [ Record the line's adjustment ratio, badness and over-/underfull status ]
    [ Package a frozen line ]
    [ Make `E+1` the new `S` ]
```

with

```
[ Replace a selected discretionary textbox, if present ] :=
    [ Substitute PreBreak for the last box on the broken line ]
    [ Prepend PostBreak to the following line ]
```

and

```
[ Distribute delta among the elastic knots of the line ] :=
    [ If delta > 0 ] :  // stretch
        [ If knots with infinite stretch are present ] :
            [ Distribute delta evenly among the knots of the highest order present ]
                // filll before fill before fil
            [ All other knots keep their natural width ]
        [ Else if the total finite stretch Y > 0 ] :
            [ Distribute delta proportionally to each knot's stretch MaxW - W ]
                // r = delta / Y may exceed 1: knots then grow beyond MaxW
            [ If r > 1, mark the line underfull ]
        [ Else ] :
            [ Keep all knots at natural width; mark the line underfull ]
            [ The unfilled remainder stays at the line's trailing edge ]
    [ If delta < 0 ] :  // shrink
        [ If the total shrink Z >= |delta| ] :
            [ Distribute delta proportionally to each knot's shrink W - MinW ]
        [ Else ] :
            [ Set every knot to its MinW ]
            [ Mark the line overfull by |delta| - Z ]
            [ The excess protrudes at the line's trailing edge ]
```

Shares are calculated with exact integer arithmetic: proportional shares are
rounded down and the remaining design units are assigned by largest remainder,
ties in physical left-to-right order. The widths of a line always sum exactly
to the target, except for overfull lines and underfull lines without any
stretch.

The trailing edge is the right edge for LTR paragraphs and the left edge for
RTL paragraphs, matching the placement of the final ParFillSkip.

Only glue and physical side skips adjust in the current implementation.
Elastic textboxes (e.g. kashida justification) return `ErrUnsupportedAdjustment`,
even when the target would require no change. Supporting them would require
a target-width shaping service that supplies matching glyphs and provenance.

### Over- and Underfull Lines

As in TeX, freezing does not fail because a line cannot meet its target width.
Such a line is set as well as possible and reported:

- **Underfull:** stretchable knots are stretched beyond their maximum in
  proportion to their stretch (TeX's glue set ratio greater than 1). Lines
  without any stretch keep their natural width and leave the remainder at the
  trailing edge.
- **Overfull:** every knot is shrunk to its minimum and the line protrudes
  beyond the target width at its trailing edge.

Each frozen line records its adjustment ratio, its badness and, for overfull
lines, the excess width, so that a report can be produced. Clients choose
reporting thresholds and presentation; the module exposes result diagnostics
without a callback/reporting service. See
[reporting over- and underfull lines](#reporting-over--and-underfull-lines).

The frozen result is final layout data: it has fixed widths per knot, retains
glyphs and provenance, and has no elastic widths or penalties. There is no
unfreeze operation; the elastic khipu remains available for freezing another
break decision.


## Phase 5: Visual Representation

Box creation, directional glyph placement and rendering are outside the
responsibility of this module. A frozen line already has its knots arranged for
physical traversal. This does not reverse glyph sequences within boxes or remove
the need for direction-aware placement later; paragraph bidi ordering must not
be applied a second time.


## Resolved Decisions And Remaining Limits

### Reporting Over- and Underfull Lines

Physical fit diagnostics are available on each `FrozenLine`: target and actual
width, residual, ratio, badness, fill order, and fit status. Capacity shortfalls
are successful results. These diagnostics differ from the linebreaker's internal
path quality, particularly when emergency stretch influenced the search.
See [frozen publication](FREEZE.md#frozen-publication). Application-level reporting
thresholds remain the caller's choice.

### Inline Objects

Fixed-size atomic occurrences are implemented. Attach paragraph-local IDs to
U+FFFC byte offsets in `ParagraphInput`, call `PrepareParagraph`, then supply
signed advances to `BindParagraph`. Atomics participate in boundary/bidi analysis
but bypass shaping. `FrozenKhipu.Atomic` exposes their IDs in visual order;
vertical geometry and payloads remain with the caller. See the
[root usage guide](../README.md#fixed-size-atomic-inline-items).

### Blank Lines and Glyphless Mandatory Breaks

Source-backed LF controls now represent leading, repeated and terminal blank
lines independently of glyph production. `FrozenLine.HardBreak` retains their
line association. Typography still has to assemble their struts/source-style
metrics and coordinate Unicode bidi paragraphs. Other separators and generated
breaks remain outside this LF contract.

### Tabs

A tab is currently treated as ordinary whitespace glue with its shaped advance.
There is no concept of tab stops.

### Storage of Break Decisions

Line breakers store their selected discretionaries in the khipu. Consumers
cannot detect whether these selections belong to the breakpoints they are
holding. Returning selections together with the breakpoints would make break
results self-contained.

### Infinite Shrink and Fill Magnitudes

The width model has no infinite shrink, and all knots of the same fill order
receive equal shares (there is no "2fil"). Both are simplifications compared
to TeX.


## Implementation Status

### Overview

| Phase | Status |
|---|---|
| Knotting | Implemented: `Khipukamayuq.EncodeParagraph`. |
| Line breaking | Implemented: `linebreak/firstfit` and `linebreak/knuthplass`, with lazy explicit and automatic discretionaries. Known deviations listed below. |
| Bidi ordering | Implemented internally; no public API. |
| Freezing | Public `Khipukamayuq.Freeze` and opaque `FrozenKhipu` queries, with cancellation and glue-only adjustment. Over-/underfull outcomes retain actual widths, residuals and physical quality diagnostics. |
| Visual representation | Out of scope. |

`Config{}` provides a synthetic streaming backend for unstyled text; this is
deterministic test/simple-layout shaping, not real font shaping. Applications
supply a complete `Config.Streaming` with shaper factory, style resolver and
defaults. There is no metric-only encoding path. See
[the integration guide](../README.md#integration-and-ownership).

### Code Map

| Design step | Code |
|---|---|
| Owner and services | `Khipukamayuq`, `Config`, `NewKhipukamayuq` (`config.go`), typed-nil checks (`service_validation.go`) |
| Knot model and flags | `KnotCore`, `KnotType`, `KnotFlags`, trimming/access operations (`knot_types.go`) |
| Source-boundary table | `prepareParagraphBoundaries` (`boundary_preparation.go`) |
| Bidi/style intersection | `intersectParagraphRuns` (`run_intersection.go`) |
| Run parameters `P(R)` | `prepareMixedRuns`, `preparedRun` (`run_preparation.go`, `prepared_run.go`) |
| Soft-hyphen handling | `coalesceMarkerIntersections`, `prepareNoBreakRuns`, `restoreNoBreakAnchor` (`stream_nobreak.go`) |
| Producer | `produceNoBreakRuns` (`run_producer.go`) |
| Cluster assembly | `glyphClusterAssembler` (`glyph_clusters.go`) |
| Knot formation and classification | `candidateKnotAccumulator`, `classifyCandidateSource`, `candidateWidth` (`candidate_knots.go`, `candidate_metrics.go`) |
| Connected pipeline | `streamCandidateParagraph`, `streamMixedCandidateParagraph` (`stream_candidates.go`) |
| Mixed input and binding | `PrepareParagraph`, `BindParagraph` (`paragraph_input.go`), atomic validation (`atomic_preparation.go`) |
| Intrinsic measurement | `MeasureIntrinsic` (`intrinsic.go`), explicit preparation cache (`discretionary_prepared.go`) |
| Khipu storage | `Khipu`, allocation and SOA access (`khipu.go`); `publishCandidateParagraph`, `shapingArena` (`shaping_storage.go`) |
| Lazy discretionaries | `Khipukamayuq.DiscretionaryCandidates` (`discretionary*.go`) |
| Breakpoint positions | `Khipu.BreakpointPositions` (`breakpoint_positions.go`) |
| Linebreaking | [First-fit source map](FIRSTFIT.md#code-reading-guide), [Knuth–Plass source map](KNUTH+PLASS.md#code-reading-guide) |
| Logical lines | `materializeLogicalLines` (`logical_lines.go`) |
| Bidi ordering | `lineOrderings`, `trailingGlueL1` (`line_ordering.go`), `mapOrdering` (`knot_ordering.go`), `placeGenerated` (`generated_placement.go`), `materializeVisualLines` (`visual_lines.go`) |
| Line geometry | `materializeLineGeometry`, `prepareGeometry` (`line_geometry.go`) |
| Width distribution | `planWidths`, `allocateWidths` (`width_allocation.go`) |
| Freezing | `Freeze`, `FrozenKhipu` (`frozen.go`), result queries (`frozen_result.go`) |

### Knotting

- No dictionary-based or language-specific word segmentation (e.g. Thai
  tailoring); word hints use default UAX#29 rules.
- Source NUL is classified as U+FFFD for UAX#14, without changing its source
  coordinates.
- An omitted U+200B whose boundary is already a cluster end uses the normal
  source-penalty path.
- Source LF uses independent hard-break knots. Other unrepresentable glyphless
  mandatory breaks and mandatory boundaries inside clusters still return
  `ErrUnrepresentableMandatoryBreak`.
- A knot's source length is stored in 16 bits, so a run of more than 64 KiB
  without a break opportunity or word boundary cannot be encoded.
- Preparation checks cancellation between stages, not within them. A shaper
  blocked in a source read is subject to the streaming contract's cancellation
  limits.
- Arena compaction is not implemented. `FrozenKhipu.CopyText` provides retained
  glyph snapshots; renderer boxes and drawing remain outside this module.
- Fixed-size atomic inline items are supported through preparation/binding.
  Tab stops are not supported.

### Line Breaking

Both breakers implement the outline above, including failure-atomic
publication of discretionary choices. Details are in
[KNUTH+PLASS.md](KNUTH+PLASS.md) and [FIRSTFIT.md](FIRSTFIT.md).

Remaining deviations in `linebreak/knuthplass`:

- **No fitness classes** (TeX's `\adjdemerits`) and **no demerits for
  consecutive hyphenated lines** (`\doublehyphendemerits`). See
  [KNUTH_PLASS_SCORING.md](KNUTH_PLASS_SCORING.md).
- **Merging line counts only for the built-in rectangle.** The `LineShape`
  interface cannot state that all lines from some number on have the same
  width, so only `linebreak.RectangularParShape` is recognized. Custom shapes,
  including shapes that differ only in their first lines, keep all line counts
  and become superlinear.
- **Discretionary breakpoints are never merged**, so productive hyphenation
  still makes the number of states grow with the paragraph.
- **Fill orders are approximated numerically.** Width summaries do not separate
  finite stretch from fil, fill and filll; emergency stretch is not added to
  lines whose summed maximum width reaches the fill range.
- **Retirement requires nonnegative minimum widths.** Paragraphs with negative
  widths are broken correctly, but without early retirement.
- **Pass 1 always runs**, even with a negative `PreTolerance` (TeX skips it).
- **Path quality is internal**: callers cannot see which pass succeeded or how
  bad its lines are (see [Reporting](#reporting-over--and-underfull-lines)).

First-fit (`linebreak/firstfit`) is greedy by design: no badness, tolerance,
demerits or passes, and hyphenation only for a textbox that makes the line
overflow. Lines fit by minimum width, so supplied shrink is used before an
earlier break is taken. See [FIRSTFIT.md](FIRSTFIT.md#limits).

Both breakers can fall back to overfull lines when nothing fits. Freezing
represents those lines with actual widths and fit diagnostics (see below).

### Bidi Ordering

- `BreakpointPositions` maps ordinary breaks through the source-boundary table
  and selected discretionaries through `SourceSplit`. Metric-only candidates
  without a known source split are rejected.
- Rule L1 is approximated by resetting the trailing source-glue interval of
  each line. This is not full UAX#9 L1: NBSP glue or suppressed soft hyphens
  can be over-reset; omitted controls, whitespace embedded in text clusters and
  segment separators (tabs) can be missed. See
  [FREEZE.md](FREEZE.md#accepted-l1-approximation).
- Genuinely zero-source fragments fail until an attachment contract exists.
- Successive splits inside isolates are tested together with the sibling
  `uax/bidi` package. This does not establish full L1 conformance.

### Freezing

- Public `Freeze` and `FrozenKhipu` implement [FROZEN-API.md](FROZEN-API.md),
  including cancellation without partial publication.
- Only glue may change width. Non-glue knots must have `MinW == W == MaxW`;
  elastic textboxes are rejected until a target-width shaping service exists (kashida).
- Over-/underfull lines are published with physical adjustment outcomes.
  Finite stretch may exceed MaxW; shrink stops at MinW. Zero stretch preserves
  natural width. Lines retain target/actual width, signed residual, ratio,
  badness, fill order and fit status. Malformed or unrepresentable geometry
  and unsupported non-glue adjustment remain errors.
- Fill precedence, finite stretch/shrink and largest-remainder rounding are
  implemented as designed. See [FREEZE.md](FREEZE.md#frozen-publication).
