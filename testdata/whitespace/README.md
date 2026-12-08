# Source-backed LF acceptance (KHIPU-WS-01)

`explicit-breaks.json` is an exact copy of the reviewed WS-00 fixture in
`typography/glyphing/paragraph/testdata/whitespace/`. Expected data was not
regenerated from the implementation. Source ranges are processed UTF-8 bytes;
continuation offsets are observations, never resumption tokens.

`TestHardBreakFixturesBothBreakers` executes line/control provenance and intrinsic
width targets with FirstFit and Knuth–Plass. A guarded synthetic shaper rejects
LF input, proving that blank lines do not depend on fictional glyphs. The
five-unit fixture advance is represented by five BP; no CSS conversion is implied.
Empty input retains khipu's existing EOF-only plan; typography owns suppression
of its empty assembled vlist.

`TestHardBreakFixtureContinuations` checks accepted versus uncommitted source
ranges and retries through real knot checkpoints, including KP prefixes resumed
with FirstFit. Khipu does not fit heights: fixture height budgets/zero-height
struts remain TYPE-WS-01 assertions. Additional tests cover changed soft wrapping,
manual discretionaries, atomic neighbors, zero atomic advances, supplied RTL
levels, feature origins, cancellation and atomic failure/retry. LF-only source
styles cause no font resolution here; typography's source metrics remain separate.

CSS admission, new whitespace modes, tabs, other Unicode separators and generated
breaks are unchanged. No public/test bypass was added to the loader.
