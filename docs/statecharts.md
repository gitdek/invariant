# Reader statecharts and bounded graph data

Invariant's `internal/statechart` package computes reader charts from the complete bounded TLC graph, a lock and TLC-evaluated rule evidence. [#586's ratified plan](../.invariant/plans/issue-586.json) delivers this computation. The graph foundation in `internal/tlc` comes from [#575's ratified plan](../.invariant/plans/issue-575.json). [#603's ratified plan](../.invariant/plans/issue-603.json) connects that evidence to modeled proposals, revisions and amendments. [#608's ratified plan](../.invariant/plans/issue-608.json) adds standalone SVG rendering through the shared Go API. [#631's ratified plan](../.invariant/plans/issue-631.json) connects receipt archives to [dashboard evidence cards](dashboard.md#reader-evidence), script-free pages and standalone SVG. Raw state graphs remain separate detail.

## Known-bug paths

[#669's ratified plan](../.invariant/plans/issue-669.json) retains each existing known-bug search's original TLC counterexample, even without an output directory. The reader never searches again to find a nicer route. It evaluates every locked invariant and the planted action against the captured model at each exact trace state and transition, including states outside the correct reachable graph. Consecutive occurrences with the same reader label stay separate numbered steps. State identity includes the complete set of false invariant rules, and hiding never removes a path step. Planted arrivals use the bug's locked `says` words; the violated rule's locked words remain visible.

Only breadth-first invariant counterexamples are described as TLC's shortest within the checked bounds. Temporal counterexamples retain their loop target or stuttering ending as infinite behaviors. A failed check, an uncaught bug (even one with a real trace), missing trace, invalid binding or evaluation failure has its own diagnostic, with the actual check message. It supplies no invented successful path.

Every drawable bug has a separate complete numbered Mermaid panel in full reports and a native script-free SVG panel in receipts and dashboard project, proposal, option and saved-draft pages. Bounds, check identity, model/include/view hashes, configuration and tools travel with each panel. A [compact comment](#compact-publication) gives each path one row instead, and its saved record keeps the path whole ([D-0558](../decisions/journal/D-0558.jsonl), #992). An unavailable correct chart retains its limitation and has no correct-chart poster; independently fitting bug paths still draw alongside it. They use reader labels where a state rule matches, and `TLC state N` otherwise. A failed lookup is an evaluation diagnostic, not an unmapped label. A proposal comparison shows each side's paths under that side's name, the candidate's first, so a baseline path never reads as part of the candidate. Paths never enter correct-graph membership or counts.

The additive version-1 wire contract is pinned by the acceptance tests:

| Record | Added optional evidence |
| --- | --- |
| `verify.Bug.counterexample` | Original `tlc.TraceFile`, independent of the existing `trace` filename and code replay. Excluded from the verification fingerprint. |
| `statechart.Input.bugs` | Checker-owned entries with `name`, `label`, `caught`, `outcome`, `violated`, `message`, `trace`, `source`, `snapshot`, `invariants`, `planted` and optional `loop_planted`. Never accepted from `view.json`. |
| `snapshot` | `model_sha256`, `view_sha256` and the `includes` filename/hash map. |
| `invariants`, `planted` | One complete locked-invariant Boolean row per trace state; one-based arrival indices where TLC evaluated the planted action true. `loop_planted` covers the temporal closing edge. |
| `Report.bug_paths`, `Limitation.bug_paths` | Same complete check records plus `says`, `expect`, `rule_says`, `status`, `kind`, `shortest` and ordered `states`. Diagnostics have a nonempty `code` and `message`, no drawn states and no shortest claim. |
| Path state | `index`, `id`, `label`, `action`, `action_says`, `planted`, `violated_rules`; IDs partition by label and false-rule set without collapsing occurrences. |
| Diagnostic provenance | Optional `check_message` and `evaluation_code` retain the original checker diagnostic separately from a derived mapping or size diagnostic. `violated_rule_words` retains the locked statements for all violated rules, including additional false invariants on a temporal path. |
| Native SVG | Each successful path is `g[data-bug-path="<name>"]`; its visible numbered nodes are `g[data-trace-index="N"]`. |

Reader identities bind the complete trace and evaluations as well as sources and checks. Publication, comparisons, archives and restart recovery validate those bindings; swapping a trace or changing a view cannot retain the old explanation. Historical records without these optional fields keep their original JSON, Markdown and SVG bytes and acquire no fabricated paths. Gate verdicts, catch criteria, code-replay obligations and verification fingerprints are unchanged. Independent path work and every complete emitted representation use the existing limits below; overflow is explicit and never clips a path.

Offline tests cover source swaps, publication and recovery. CI's existing integration shards register `TestKnownBug669PinnedTLCIntegration`, which calls `knownBug669Real` to check a shortest safety route against a longer alternative, proposal-to-receipt propagation, two violated-rule sets, loops and stuttering with pinned TLC. Missing pinned tools fail that lane.

## Reader limits

### Displays when the full chart is unavailable

[#984's ratified plan](../.invariant/plans/issue-984.json) completes step 10 of #571. An available full chart takes priority, including when the saved view supplies optional `display_bounds`. That input is a separate complete constant map of nonempty TLC configuration strings, for example `"display_bounds":{"Limit":"2"}`. Each string follows the ordinary bounds rules: one number, model value, quoted string, set or tuple on one line. Extra TLC directives, whether separated by spaces or line breaks, make the display bounds invalid and leave paths only without a display exploration. It never changes verification bounds, statements or pins. No display exploration runs beside an available full chart.

When the full chart is unavailable, a successful original design check permits at most one independent pinned-TLC exploration of the same source snapshot at the requested display bounds. A **smaller-bound chart** requires a completed graph of at most **500 concrete states**, invariant replay and valid mappings and hiding at that scope. This cutoff is concrete even if a larger display exploration would project to fewer states. The existing full-chart admission remains 500 projected states from up to 100,000 concrete states, under all the existing work and evidence limits.

Otherwise the display is **paths only**: successful original-bound reachability witnesses and checked known-bug counterexamples. Missing, invalid, unchanged, failed or still-large display bounds retain this mode and explain why. A failed original design has unknown original coverage and never acquires a smaller chart. Invalid views, failed lookups and dishonest hiding remain refusals at either evaluated scope; a display-only refusal names its display bounds. Partial DOT, missing completion counts and actions absent from selected paths establish no complete evidence. Numbered paths retain every occurrence, ignore hiding and make no global action-availability claim.

Under [#1005's ratified plan](../.invariant/plans/issue-1005.json), a display without a chart, witness paths or known-bug entries says **nothing to show**, while keeping the `paths_only` wire mode, original reason and both scopes. Detailed evidence explains that there are no entries to show in paths only mode. A known-bug diagnostic still counts as display evidence. Project presentations expose `empty_display: true` only for empty displays; public and `/act` tiles show that label without a state-count teaser. Standalone empty displays produce no SVG. A reader image containing a retained comparison or comparison diagnostic keeps an explicitly identified final-model display note even when the final display is empty, including its reason, bounds and coverage.

Compact display Markdown gives every reachability witness one escaped row with its name, locked wording, original bounds and number of states, and explains that complete numbered paths are in the saved record. Both comparison sides retain their own rows. Full Markdown, native SVG and saved evidence keep every path occurrence. Factory publication uses the same compact rendering with its saved-record link and unchanged 60,000-byte complete-comment limit.

When the final reader's module, model, view and include identities and complete display evidence match the retained candidate, the reader image explicitly identifies that candidate display as the independently checked final display and draws it once. Both comparison sides remain present. Any difference in final evidence, including its reason or tools, requires a separately identified final display. Rendering does not rewrite either record.

Archived receipts drawn before this layout change remain readable: the dashboard validates the previous native representation before redrawing it. If only the optional comparison is damaged, it checks a shared candidate drawing against the independently validated final display, including its text, geometry and complete evidence. A valid final display survives beside the comparison diagnostic; altered final drawings remain artifact mismatches. Archived SVG bytes are never served directly.

An optional display exploration that fails appends the stable sentence **Display exploration unavailable.** Its raw error, temporary paths and TLC output do not enter display evidence, so repeated failures with the same original evidence retain identical display JSON, Markdown, SVG and reader identity. Original verification results and diagnostics remain intact. Cancellation and invalid-view refusals still fail. Structured limitation outcomes retain their measured descriptions; other exploration errors, including a completed dump above 500 concrete states, use the stable sentence. Scope limits and tool protocols are unchanged.

Fresh unavailable readers and comparison snapshots add `display`, with `mode` (`smaller_bound` or `paths_only`), `requested_bounds`, `reason`, `original` and `shown` scopes, and source/tool/snapshot identities. Each scope has `bounds`, separately available `counts` (`tlc_states`, `tlc_generated_states`, `tlc_steps`) and `coverage`. Original coverage is `complete` or `unknown`; shown coverage is `complete`, `selected_paths` or `none`. Unknown counts are omitted. `display.chart` holds only the smaller complete chart; `reader.chart` remains the original full-chart slot. `display.paths` retains witness names, locked words and traces. `display.bug_paths` retains original check bounds even beside a smaller chart. Existing `limitation.bug_paths` stays intact; publishers draw each bug once, from the display when present: one complete inline entry or page panel, or one compact-comment row.

Every fresh successful `witnesses[].trace` is retained on receipts, including full-chart receipts and checks with no output directory. These traces are outside verification identity. Historical receipts acquire no synthesized traces. Full-chart reader and historical evidence bytes remain unchanged; fresh receipt witness traces are the explicit additive exception.

Either missing full graph makes comparison deltas unavailable and leaves both `visible` and `before_hiding` empty. Full and compact Markdown and native SVG name each side's actual mode, original and display scopes, counts and coverage, including smaller-bound versus paths-only and full-chart versus smaller-bound comparisons. Display evidence and requested inputs bind reader/comparison fingerprints, artifacts and cache URLs, independently of verification identity. Final checking recomputes evidence; a drafting session reuses only detached valid baseline evidence for identical sources and tools. Cancellation joins cleanup and publishes no partial or stale display. Refresh removes obsolete output, including an SVG when the selected paths are empty.

Both modes travel through proposals, previews, projects and synthesis, ordinary and compact factory publication, receipts, CI archives and dashboard project, proposal, option and saved-draft pages. Mermaid and native SVG remain script-free. The existing TLC resource and evidence budgets, tool-provenance comparison and receipt jar pin remain unchanged. Offline acceptance covers original-bound bug paths and single drawing; the existing integration shards register `TestLargeDisplay984PinnedTLCIntegration` against pinned TLC.

[#944's ratified plan](../.invariant/plans/issue-944.json), the first step of #943, refines D-0343 and D-0345 under D-0421. Every ceiling is inclusive: 500 projected partitions, 100,000 concrete states, 1,000,000 concrete step occurrences (duplicates and hidden steps included), and 1,000,000 state/locked-invariant cells. Verification bounds are unchanged and no members are sampled. A separate smaller display uses the contract above. The 20-arrow target remains advice.

Projection input has a 64 MiB compact `encoding/json` budget for `{graph,lock,view,temporal,invariants}`, including normal escaping and an all-false matrix reservation. Independent bug paths have the same input and work ceilings. Generated replay modules and configurations have a separate aggregate 64 MiB budget, counted across all batches before replay. Each complete serialized or rendered evidence entry has a 60 MiB ceiling, including paths, indentation, newlines, wrappers, SVG metadata/reports and both posters, leaving 4 MiB beneath the unchanged archive limit.

Cancellation, static view and full graph/provenance/lock validation precede admission. Concrete states, steps, invariant cells and input bytes are checked in that order; then source pins and replay bytes, replay, full runtime mapping/hiding validation, projected count and emitted bytes. Output precedence is compact JSON, indented JSON plus newline, Markdown, native SVG, animated poster, then still poster. Baseline and candidate are checked before combined comparison; independent final evidence precedes a comparison-plus-final stack. Rendering failures remain errors.

New limitations distinguish `projected_states`, `concrete_states` and `evidence_volume`. Volume dimensions are `steps`, `invariant_cells`, `input_bytes`, `replay_bytes` and `output_bytes`; units are occurrences, cells or bytes. Exact actual size is retained, with concrete count, known projected count and explicit `view_checked`. Historical records without `kind` keep their concrete-500 meaning and original bytes, and historical comparison fingerprints remain unchanged. Under [#963's ratified plan](../.invariant/plans/issue-963.json), dashboard pages give these records a concise sentence explicitly requiring a fresh projected-state check. Other unavailable charts name grouped concrete/projected counts or measured evidence size and units, the ceiling and view-check outcome. Complete literal source records and qualifications sit in closed native details immediately below the explanation. Fresh unavailable full charts carry the scoped displays described above; historical limitations retain their original presentation. An empty path selection has no image or image URL, and fallback displays have no correct-chart poster. Behavior deltas require both full graphs and combined evidence to fit; unavailable comparisons retain their scoped displays without substituting a candidate poster. Receipt status follows the independent final outcome, with independently drawable charts and bug paths exposed. The [dashboard regression matrix](dashboard.md#unavailable-chart-checks) covers these boundaries, cache recovery, HTTP and both browser entry points.

Overflow never produces a partial chart or delta. Independently fitting comparisons and snapshots can use only `reader-comparison.json`, `reader-baseline.json` and `reader-candidate.json`, with exact-byte digests and evidence fingerprints. Companions are fixed regular siblings, without chains or cycles. Missing or changed comparison companions retain independently valid final evidence with `comparison_evidence`. Saved drafts and downloads preserve original payload bytes. Factory comments remain limited to 60,000 bytes and expanded markers to 4 MiB; compact fallback still requires an explicitly configured dashboard.

The complete question set is measured together. When it overflows, each option's fixed companions live in its existing `previews/<fork>/<option>/` export directory; the containing option determines the directory, never a path in a reference. A drawn candidate's snapshot retains the model, includes and view as well as the chart. An output reference binds a drawn chart, so a limited candidate keeps its own outcome and sources inline, and a limited alternative's whole preview uses its option's `reader-candidate.json`. Repeated captured baseline sources can use the fixed baseline companion while their original locks, views and authority remain inline. Its reference binds a drawn chart in the same record; when every alternative of a question set is limited, it records only the record's exact transport size, as a limited alternative's preview does. Outside a question set, a record with no drawn chart, such as one whose comparison has two limited sides, has no reference to bind and is refused when it still exceeds 60 MiB, never saved in part. Loading restores every option, receipt and captured source before validating the original fingerprints. No partial question set becomes publishable.

The existing integration shards run `TestReader944HundredThousandRealIntegration`: pinned real TLC dumps and replays exactly 100,000 states in one 2 GiB container/1536 MiB heap slot under a 12-minute context. The raw graph runner is unchanged.

## Modeled proposals

The drafting agent writes a pure `view.json` beside the model and `proposal.json`, using the grammar below. Both the check tool and the independent final check snapshot the exact model, sibling TLA+ includes, view, statements and bounds. The existing model gate still checks pins, invariants, deadlock, witnesses, properties, fairness and known bugs. After it passes, the reader dumps the complete TLC graph at those bounds, replays invariants through TLC and computes the complete partition through **100,000 concrete states**, drawing up to **500 projected states**, inclusive. Missing, malformed or dishonest views refuse with the evaluator's actionable states, model actions and view-rule IDs. Derived files supplied by an agent are never evidence; final checking recomputes from the final source files.

Work or evidence above the [reader limits](#reader-limits) saves a successful dimension-aware `too_large` limitation with exact counts, module, configuration, Java image, jar hash and TLC version. Complete runtime view checks precede projected-state and output limits. Work/input overflow skips replay and runtime evaluation, never guessing a projected count. Drafting keeps **thousands of states, not millions**, without shrinking or sampling models.

`Proposal.view` holds the exact view text and `Proposal.includes` maps each sibling `.tla` filename to its exact bytes. `Proposal.reader` has `version:1`, a `sha256:` fingerprint and exactly one of `chart` or `limitation`. The fingerprint binds the full model, include names and bytes, exact view, bounds, pinned statements and wording, tool/configuration provenance and all artifact contents. It is separate from the proposal's statement hash and adds no proof claim. A change to any bound input or the artifact requires a fresh check.

The view, includes and snapshot survive `formalization.json`, compressed proposal markers, completed-run recovery, `previous/proposal.json` staging and amendments. The complete previous proposal is the sole derived evidence record in `previous/`; separate model, sibling includes and `view.json` remain editable source conveniences. There are no previous reader or comparison exports, and staged edits grant no checker authority. Ratification writes the model and includes under the manifest's model directory, and `.invariant/view.json` and `.invariant/reader.json` beside the lock. Project readers reference any comparison as described below; factory markers may reference a complete saved draft as described in [saved draft references](#saved-draft-references). Other saved records remain self-contained when they fit; the fixed, digest-bound companions described under Reader limits retain complete evidence when a combined record exceeds the byte budget. Existing lock and amendment identities stay unchanged. Older stored proposals without reader evidence remain readable and writable; publishing a new modeled proposal, including a recovered draft, requires valid reader evidence. The shared `tla.ValidIncludeName(name, module)` rule accepts only ASCII sibling identifiers (`[A-Za-z_][A-Za-z0-9_]*`) ending in `.tla`, distinct from the main module. Input reads additionally take only regular files, refusing symbolic and hard links without reading their contents.

Supported proposals render literal-safe Mermaid `stateDiagram-v2`: aliases are generated independently of labels, every displayed arrow comes from the computed chart and every initial chart state has an initial arrow. Tables retain exact rule wording, per-state unavailable actions, all hidden step occurrences and separately defined TLC and chart counts. Mermaid and Markdown escaping preserves literal labels and wording, including text that resembles markup. Above capacity the proposal keeps its statement or amendment table, existing checks and ratification instructions, with an exact size note naming the exceeded work, projection or evidence dimension and whether the view was checked. Plumbing proposals and plans of issues have no chart. Publication first tries the complete inline comment unchanged. With an explicitly configured dashboard, overflow uses the compact publication below; otherwise it refuses for human review. Both the comment and its marker must fit their existing limits, including the marker's 4 MiB expanded limit. A refusal offers no usable ratification or partial chart.

## Compact publication

Under [#911's ratified plan](../.invariant/plans/issue-911.json), `watch -dashboard-url BASE` enables a compact fallback for a modeled comment that exceeds 60,000 bytes or whose marker cannot read back within 4 MiB. There is no default: omitted or explicitly empty leaves overflow refused. The operator must supply the address of a dashboard serving this repository. Nonempty bases must be absolute HTTP(S) URLs whose host is a DNS name or an IP address, without credentials, query or fragment, validated before work. Links escape each locator component and keep a path prefix the base carries; constructing them never contacts the dashboard, which answers at the root of its address, so [a prefix needs a proxy that maps both ways](dashboard.md#saved-draft-evidence).

One compact comment retains every candidate statement's exact wording, kind and known-bug expectation, exact bounds, the existing TLC check account, prior decisions and original commands. Amendments retain removal and change warnings for invariants, properties and fairness, old and new wording and checking-scope changes, including unchanged candidate statements, and the old and new TLA+ of what changes as far as it fits. An amendment that doesn't fit with all of it leaves TLA+ to the saved record in a fixed order, only as far as it must: first the old TLA+ of the statements and definitions it removes, then the rest. The line beside the link says which TLA+ is in the record, and a warning that asks for old and new text to be compared points below only to text that is there, and to the record otherwise. A compact proposal or question leaves its statements' TLA+ to the saved record and says so beside the link, and the [saved-draft page](dashboard.md#saved-draft-evidence) shows all of it as TLA+. Questions retain all remaining questions and options verbatim, each option's statements and checks, and the original preview choices and unratified model-only qualification. Choosing still ratifies nothing and starts no build.

Every supported chart state, initial and labeled directed arrow remains, with the same literal escaping and generated aliases. Comparisons name the captured baseline and both scopes, keep material view/model/scope qualifications, additions, removals and legends, and show concise counts. Each known-bug path is one row: the bug's name, the rule it must break, the rule TLC found broken, whether it was caught, and the path's length and ending (TLC's shortest safety counterexample, a loop back to a step, or a stutter), or the diagnostic of a path that wasn't drawn. Each side of a comparison keeps its rows under its name, and the line beside the link says each path is complete in the saved record. Occurrence tables, full comparison evidence, hidden steps, provenance and complete known-bug paths move to the exact saved-draft dashboard locator. A dimension-aware overflow retains a faithful limitation; no source, view, comparison, bound, proposal hash or lock identity changes to reduce evidence.

The full result is saved and its run finished before an actionable post. The fallback validates that exact completed record through the shared resolver, reuses it after publication failure or restart, and retains its reference through answers, ratification and failed or resumed builds. If indispensable wording or complete charts still cannot fit, it refuses without actionable partial content, and the refusal names the limit the comment exceeds, its size against that limit and its three largest parts. It never clips, splits alternatives, raises limits or redrafts automatically to reduce evidence. Small comments, and compact ones that have no known-bug path and fit as they did before, retain their original bytes; legacy inline posts, plumbing plans, plans of issues and chart-free questions retain their existing behavior.

## Saved draft references

Under [#790's ratified plan](../.invariant/plans/issue-790.json), an authenticated factory marker may carry `proposal_ref` with `version:1`, `repository`, `issue`, `step`, `commit`, `sha256` and `proposal_hash`. The step is `draft-issue` or `draft-<positive comment ID>`. The commit is a full immutable Git object ID matching that completed run; the `sha256:` digest covers the exact complete `result.json` bytes, including whitespace. The proposal identity remains its existing hash, empty for unanswered forks. There is no path or URL field. Reference and envelope fields use canonical lowercase names; duplicates and case aliases refuse rather than selecting a value.

`factory.Marker.ResolveDraft` is shared by factory and dashboard callers. Callers authenticate the enclosing comment first and supply repository-confined run and blob readers. It reads only `result.json` at the pinned completed commit, validates the complete result against its saved caller-owned check context, and returns a detached hydrated marker and full formalization result. Sources, reader and preview fingerprints, model receipts, pins, bounds, tools, counts and required comparisons must agree. Selected models and alternative receipts require a successful result for every invariant, witness, bug, temporal property and fairness statement; a passing report flag or recomputed fingerprint cannot replace missing or failed outcomes. Malformed, conflicting, unavailable or corrupt evidence returns a retryable diagnostic and no usable proposal. The factory's own reads of an issue's posts keep a record's passed checks, known by its commit and the digest of its `result.json`, and use them only after that read's lookup finds the same commit and its read the same digest ([D-0537](../decisions/journal/D-0537.jsonl), #892). Every other caller validates the whole result each time. The factory does not fall back to an older proposal, answer a pending command, repeat a completed agent or build on failure.

Reference markers omit the inline proposal and keep only `{id}` entries for displayed forks. Resolution restores each remaining question from its original checked snapshot; current answers and command replies remain the marker's observations. Matching inline and reference evidence can be read together, but disagreement refuses. Re-encoding always retains the reference, including partial answers, ratification and stopped or failed posts. Revisions receive the complete previous proposal; final answers carry only its baseline and original amendment target into the next draft, without becoming revisions. If that draft fails or is refused, its marker sets `proposal_carrier:true` beside the unchanged reference. Resolution still validates and returns the complete saved result, but hydrates the marker with only the baseline and target. A later revision retains that carrier after restart, even when its capture exceeds 4 MiB.

New saved results contain the effective project directory, selected agent and caller-owned check context before the run finishes. Recovery publishes those saved values even if issue text changes. Legacy inline markers and completed records keep their existing recovery path: a completed record saved without its publication is never published by reference, so one that overflows is refused as it is without a dashboard, and a revision drafts a record a reference can name. Saved payloads have no 4 MiB limit; hostile marker decompression still does. New drafts first try inline publication; only the explicitly configured compact fallback above can publish overflowing evidence by reference. This optional transport changes neither proposal identity, human ratification, lease/refused-effect checks nor the proved cores.

This refines [D-0036](../decisions/D-0036-slice-4-plan.md), [D-0069](../decisions/D-0069-slice-9-plan.md), [D-0034](../decisions/journal/D-0034.jsonl), [D-0345](../decisions/journal/D-0345.jsonl), [D-0355](../decisions/journal/D-0355.jsonl), [D-0362](../decisions/journal/D-0362.jsonl) and [D-0387](../decisions/journal/D-0387.jsonl), and the plan is its own record of it. A saved proposal's directory, module, package and slug meet the rules [any proposal about to be ratified](factory.md#recovering-saved-drafts) meets, and a saved receipt's pins are read with the modules beside its model, as the gate reads them.

The dashboard implements the saved-reference reader under [#897's ratified plan](../.invariant/plans/issue-897.json). A known factory account's marker authorizes repository-confined GET reads of the completed run and its exact immutable `result.json`, through the shared resolver above; the [factory contract](factory.md#recovering-saved-drafts) remains authoritative for publication and recovery. Both Needs you views retain the complete proposal, original alternatives and prior-choice context separately from current answers, preserving the proposal's ratification identity. Unresolved evidence has a retryable diagnostic and no ratify or choose controls, rather than appearing as a legacy chart-free proposal.

The deterministic `/draft/<owner>/<repository>/<issue>/<full-result-commit>/<64-lowercase-payload-digest>` locator resolves only a retained authenticated reference. It returns 302 with no-cache to a script-free `/reader/<presentation-digest>.html`; the matching `.json` attachment downloads the exact saved bytes. Identity binds the reference, payload and current rendered contents, with representation-bound ETags, sandboxed security headers, GET and bodyless HEAD, and explicit non-success responses for invalid evidence. The page keeps the complete readable record, rules, bounds, TLC outcomes, tools and source identities, captured comparisons and their qualifications, all original alternatives and links to their option evidence, native SVG and both posters, or the checked `too_large` explanation. Current answers never edit those original snapshots.

Authenticated records and their retained factory-comment and completed-run authority outlive cards and generated presentations. Revision, answers, ratification and presentation eviction cannot retarget an old locator; offline restart can regenerate every original page. Restart revalidates sources and configured repository/factory authority, isolates damage and refuses to reseal altered bytes. Recovery retries the pinned source even without a timestamp change; failed reads, saves and snapshot replacement leave published healthy evidence available. Inline-marker retirement, sibling isolation, receipt recovery and the projected-state, work, evidence and publication limits apply without changing historical saved evidence. [Dashboard saved evidence](dashboard.md#saved-draft-evidence) describes the routes and retention, extending [D-0049](../decisions/journal/D-0049.jsonl), [D-0353](../decisions/journal/D-0353.jsonl), [D-0355](../decisions/journal/D-0355.jsonl), [D-0362](../decisions/journal/D-0362.jsonl), [D-0368](../decisions/journal/D-0368.jsonl), [D-0394](../decisions/journal/D-0394.jsonl) and [D-0414](../decisions/journal/D-0414.jsonl). [D-0469](../decisions/D-0469-saved-draft-locators.md) records the permanent locator and the retention it needs.

## Modeled alternatives

Under [#639's ratified plan](../.invariant/plans/issue-639.json), every option offering a different modeled behavior has a checked preview before a new decision request can publish. The alternatives remain unratified and model-only: checking them chooses nothing, ratifies no rules and starts no build. Plumbing and PRD forks stay chart-free. A fork with `kind: "step_fit"` is also chart-free only under caller-authenticated parent context, with two options: “Build the complete step as one change.” or a writer stopping that parent with `/invariant stop` and requesting a replacement plan on a new issue with `/invariant plan`. It cannot exempt a behavior choice. D-0328 and the one-level planning limit are unchanged.

The option wire schema is:

| Field | Input or saved result |
| :-- | :-- |
| `id`, `says` | The option ID and exact behavior words, inside a fork with its own `id` and `question` |
| `preview.fork`, `preview.option` | Exact containing IDs, also safe single path components for export |
| `preview.choices` | Every effective previously authorized fork ID mapped to its option ID; no invented answer for another unanswered fork |
| `preview.model` | Ordinary proposal snapshot: draft fields and candidate statements, exact `module_text`, `view` JSON text and `includes` mapping sibling .tla filenames to exact source text |
| `preview.receipt` | Computed model-only verification report, without ratification or code evidence |
| `preview.problem` | That option's diagnostic when checking failed |
| `preview.fingerprint` | Computed binding of containing IDs and words, choices, exact snapshot, diagnostics, receipt and reader evidence |

Models cannot contain nested forks, plans or authority. Each option is staged in its own temporary project, so sibling options may use identical module/include names without sharing files. Supplied pins, hashes, readers, receipts and fingerprints grant no authority: the check pins candidates and recomputes all evidence. The caller captures parent, prior choices and permitted revisions before the agent runs. The visible `check-context.json` is guidance; direct checks and independent final checking retain detached caller-memory copies. A revision must pass the existing writer, prior-fork and valid-option checks; its effective choices must match every preview exactly.

Under [#691's ratified plan](../.invariant/plans/issue-691.json), modeled formalization serves the exact captured `CheckContext` JSON from a caller-owned loopback HTTP service outside the drafting workspace. Each run has a fresh bearer credential; the service permits only authenticated GET requests and has no operation to replace its capture. The context includes the complete baseline model, sibling includes, view and lock, preserving exact source strings even when the JSON exceeds 128 KiB. Visible context, baseline, previous, proposal and reader files cannot replace authorized answers, revisions or comparison sources. The existing legacy `baseline/view.json` repair remains the sole exception for a captured baseline missing its view.

The MCP checker receives `-draft-context-endpoint`, `-draft-context-token` and `-draft-context-sha256`, preserving `-parent-plan`. The old inline `-draft-context` flag is retired. `formalize.CheckContextReference` holds `Endpoint`, `Token` and `SHA256` strings; `LoadCheckContext(context.Context, CheckContextReference, int) (CheckContext, error)` fetches the exact JSON bytes and verifies their `sha256:` digest and expected parent before the command constructs the check tool or prepares verifiers. The whole fetch is bounded by five seconds or the caller's earlier cancellation. Partial references, malformed or incomplete responses, wrong credentials, changed bytes, wrong parents and unavailable services refuse startup. Only an entirely absent reference preserves standalone checks. Fetches use no proxy and follow no redirects.

The caller keeps the same service and reference alive across provider retries and checker restarts, then closes and joins it on return, setup failure or cancellation. Separate runs have independent captures and credentials. Existing tool allowances and agent network and file restrictions remain; this transport does not enact the conditional OrbStack migration. This refines the caller-context transport under D-0014, D-0138, D-0139, D-0193, D-0355 and D-0362; [D-0378](../decisions/journal/D-0378.jsonl) records it.

All independent options run the ordinary model gate, complete graph exploration, rule replay and pure-view/hiding checks. One request consumes one existing check allowance and returns every option failure together. Healthy sibling evidence stays in failed results for repair, but partial success cannot publish or export. Repair the named option's model, includes or view and check again. Bounds stay faithful; above 500 projected states a successful `too_large` limitation replaces only that option's chart after complete mapping and hiding checks, with exact projected/concrete counts and provenance; work or byte overflows use their own explicit dimensions.

Checked previews retain `model.reader` and `receipt.reader` with the same chart or limitation and, when present, the same scoped display. The receipt reader and chart carry `preview: {fork, option, choices}`. `statechart.Result.Preview` is a value with `json:",omitzero"`; ordinary chart JSON and SVG metadata omit it. Candidate labels, IDs and rule wording are literal text in Mermaid, Markdown and native SVG. The complete report preserves bounds, unavailable actions, hidden occurrences, independent counts and pinned tools. Preview evidence has its own identity and changes no statement hash, lock or ordinary verification fingerprint.

Complete snapshots and diagnostics survive `formalization.json`, previous/proposal.json, saved factory runs, compressed markers and partial-answer/revision recovery. A partial answer removes the answered question from display while preserving the original checked choice context of every snapshot; a newly checked draft binds the new effective choices. New publication rejects missing, swapped or stale previews. An oversized complete request or unreadable expanded marker can use the configured compact fallback; indispensable content that still cannot fit refuses. It never clips preview alternatives into a usable decision request. A post reporting a failed check carries inline snapshots in the marker only while the marker reads back within 4 MiB and the post fits the comment limit; otherwise it leaves the proposal out, and the saved factory run keeps it whole. Preview-less comments retain their original text, clipping and closing instructions.

`Proposal.WritePreviews(out)` validates the complete set and writes `previews/<fork>/<option>/preview.json`, `receipt.json`, `receipt.md`, `reader.json` and, when drawable, `reader.svg`. Formalization exports successful sets automatically. Each receipt is model-only; Markdown and script-free SVG identify the unratified alternative and candidate rules. Export reuse removes obsolete options. Failed formalization removes previous exports while retaining its exact inputs and diagnostics in the saved result. Selecting an option does not reuse its evidence for project verification: the selected model's final files produce a new ordinary chart with no preview metadata.

The [dashboard comparison](dashboard.md#modeled-decisions) keeps separate immutable evidence for every option and diagnoses damaged cached options independently. This implements the ratified plan on D-0002, D-0094, D-0307, D-0328, D-0343, D-0345, D-0347, D-0351 and D-0353. D-0355 records the option-preview and cache policy.

The pinned-TLC integration covers distinct option bounds, complete graphs, candidate rules and exports. It remains a required affected real-tool CI check, including when Docker is unavailable to the builder:

```sh
go test -tags integration ./internal/formalize -run '^TestPreview639PinnedTLC$' -count=1 -timeout 5m
```

## Verification receipts

[#615's ratified plan](../.invariant/plans/issue-615.json) connects the same graph, invariant replay and view evaluation to modeled verification, synthesis and factory gate receipts. Before checks begin, verification captures the actual model, its sibling TLA+ includes, the loaded lock and the optional `.invariant/view.json`. All bounded model checks and the reader use those captured source bytes. A saved proposal's `.invariant/reader.json` is never substituted for the final model. Synthesis supplies the original project's view and sibling includes during preparation and assembly, discards workspace reader artifacts and recomputes after the model changes.

Verification JSON has an optional `reader` object. New modeled receipts use version 1, with a separate `sha256:` fingerprint and `inputs`: `module`, `model_sha256`, `view_sha256`, and `includes`, a map of sibling filenames to byte hashes. The reader fingerprint binds these exact inputs, the lock's bounds and statements, tool/configuration provenance and computed contents. It does not change the verification fingerprint, proposal identity, lock, pass/fail result or code assurance.

Exactly one outcome is present:

| Field | Contents |
| :-- | :-- |
| `chart` | The full `statechart.Result`, including all state memberships, hidden occurrences, exact says words, unavailable actions, counts and bounds |
| `limitation` | `code: "too_large"`, exact `actual`/`limit`, `kind`, `concrete_states`, optional known `projected_states`, explicit `view_checked`, and `source`; volume records also name dimension, representation, side and unit |
| `unavailable` | A diagnostic `code` and `message`, plus `source` tool/configuration provenance when a completed graph is available, without an invented or partial chart |

Complete explorations through 100,000 concrete states are eligible, subject to the work and evidence budgets and 500 projected-state limit. Impossible-action statements require complete exploration and are computed before hiding. The 20-arrow target never truncates a chart. Runtime view failures retain their specific diagnostics above 500 concrete states; only work/input overflow skips runtime checks. Missing views report `missing_view`; unsafe file links are refused without reading their contents. Malformed views, graph or invariant replay failures and SVG rendering failures retain separate reader diagnostics. A failed build can still carry a complete model chart, and remains failed. A failed design check carries no chart. Old reports without reader data still decode with their original evidence identity and explicitly explain that a view and a fresh verification are needed.

`verify -out DIR` and synthesis/factory `gate/` directories use the same writer:

| File | Contents |
| :-- | :-- |
| `receipt.json` | Complete verification report, including its reader record |
| `receipt.md` | Verification evidence plus literal-safe Mermaid and reader report, or a size/absence explanation |
| `reader.json` | The same standalone reader record, when one is present |
| `reader.svg` | A drawable chart and report from the native Go renderer, with the complete result as inert metadata; or, for a receipt that retains a proposal comparison, that comparison beside the final model's chart or its absence |

The SVG works offline and contains no active content or external resources. Reusing an output directory removes obsolete reader JSON and SVG before writing current artifacts. Ordinary filesystem output errors are still errors. Existing whole-directory CI uploads and archives retain these files without workflow changes. Factory pull request bodies use the final gate receipt, even when a proposal has a different chart; plumbing receipts remain chart-free. Reader diagnostics and rendering add no proof claim and never upgrade or fail the verification verdict. The dashboard validates these companions and their source snapshot at the receipt commit before presenting the chart.

## Example inventory

All ten modeled examples keep their original model bytes, and their ratified locks' statements, pins and bounds; their lock bytes are the ones [#814's migration](gate.md#layout-pins) left, which added each statement's layout pin ([D-0502](../decisions/journal/D-0502.jsonl)). Nine have a pure `.invariant/view.json`; language and synthesized siblings each carry their own view and receipt identity. Labels use the examples' ordinary vocabulary. Two-phase commit distinguishes preparing, a coordinator decision, all committed and all aborted; log buffers distinguish empty, buffered and awaiting retry; the connection pool distinguishes all connections free from clients holding connections. Only the pool requests hiding, for `Refuse` self-loops, which remain in the complete report. The common reader checks total mappings and hiding on complete exploration, never on a compacted graph or a sample.

Two of the factory's own models are small enough to draw, and carry views of their own at unchanged bounds (#671). `factory/decision-state` (43 states) charts a decision's lifecycle by status: nothing recorded, proposed, decided, ratified by a person and superseded. Only a two-way door reaches "decided", so its one-way rule shows in the picture. `factory/store-journal` (144 states) charts how many lines the store has journaled, from none to all four. Writing a line is the only step that moves forward, and taking lines in or abandoning a branch loops in place, so the chart shows that the store's journal only grows. It hides the `Done` stutter, which stays in the report. The other factory models and the rate limiter exceed the former 500-concrete-state boundary; existing missing views remain missing-view outcomes.

| Example | Unchanged ratified bounds | Reachable states | Saved view |
| :-- | :-- | --: | :-- |
| `02-twophase-commit` | `RM = {r1, r2, r3}` | 288 | Yes |
| `02-twophase-commit-py` | `RM = {r1, r2, r3}` | 288 | Yes |
| `02-twophase-commit-py-proved` | `RM = {r1, r2, r3}` | 288 | Yes |
| `02-twophase-commit-synthesized` | `RM = {r1, r2, r3}` | 288 | Yes |
| `02-twophase-commit-ts` | `RM = {r1, r2, r3}` | 288 | Yes |
| `03-log-buffer` | `Producers = {p1, p2}`, `Capacity = 2`, `MaxLines = 2` | 87 | Yes |
| `03-log-buffer-py` | `Producers = {p1, p2}`, `Capacity = 2`, `MaxLines = 2` | 87 | Yes |
| `03-log-buffer-ts` | `Producers = {p1, p2}`, `Capacity = 2`, `MaxLines = 2` | 87 | Yes |
| `04-api-rate-limiter` | `Apis = {a1, a2}`, `Capacity = 2`, `MaxCalls = 5`, `MaxTime = 3`, `MaxWaiting = 2` | 19,489 | No; above chart capacity |
| `05-connection-pool` | `Clients = {c1, c2, c3}`, `Size = 2` | 13 | Yes |

The default acceptance test checks the inventory, protected model/lock hashes, pure view grammar and vocabulary. It does **not** claim a completed TLC exploration. That is the pinned-tool validation with Docker, which the merger ran before the change merged:

```sh
INVARIANT_DASHBOARD_READER_REAL=1 go test ./internal/dashboard \
  -run '^TestReader631ExampleViews$' -count=1 -timeout 30m
```

The opt-in cannot skip missing tools. It completely explores every example at the unchanged bounds with pinned TLC, checks the inventoried counts, runs the model gate and common reader, and requires a drawable chart for every qualifying sibling. Production receipt writing then carries those records through a whole-directory ZIP archive into visible dashboard images and evidence pages with separate sibling identities. The rate limiter must retain its explicit missing-view diagnostic. The merge's full gate must also publish chart-bearing verification receipts for all nine qualifying siblings, with the existing real Python and TLAPS suites required where applicable. Docker validation that cannot run in the plumbing sandbox is merger work in this same change, not evidence supplied by the offline grammar check. On 2026-11-05 it passed on #634's merged head, after #636's replay fix, for all nine qualifying siblings.

The dashboard's [presentation and cache policy](dashboard.md#reader-evidence) rests on D-0343, D-0347, D-0349 and D-0351. [D-0353](../decisions/journal/D-0353.jsonl) records it, refining [D-0351](../decisions/journal/D-0351.jsonl).

## Reader computation

`Compute(context.Context, Input, []byte) (*Result, error)` is a pure evaluator. `Input` contains `Graph tlc.GraphResult`, `Lock project.Lock`, `Invariants map[string]map[string]bool` (concrete ID to invariant name to truth), and `Temporal []tlc.TraceFile`. The byte slice is a JSON view. Inputs and results share no mutable data; repeated and concurrent calls serialize identically when the graph entries are reordered. Callers must not mutate inputs during a call.

Each concrete state belongs to exactly one `State`, partitioned by its reader label and sorted false-invariant names. The stable `id` encodes that pair, independent of graph order. `members` lists every concrete identity; `initial_members` lists precisely those that are initial, and top-level `initial` lists their chart IDs. Equal labels cannot erase distinct invariant violations.

Every concrete step occurrence belongs to one `Arrow`, partitioned by `(from chart ID, reader label, to chart ID)` before hiding. `members` contains the original `tlc.GraphStep` occurrences, including duplicates, and `count` is their length. There are no shortcut edges, inferred stutters or sampled members. State collections sort by chart ID, concrete members and initial lists by ID, arrows by source/label/target and step members by source/action/target. Rule-name lists are sorted and unique. Locked statements retain lock order and wording; temporal traces sort by their JSON, preserving each trace's internal order.

`unavailable_actions` lists original model action names that occur elsewhere in the reachable graph but at no member of that chart state. It is computed before hiding: an action enabled at even one member is available, including when all its occurrences are hidden.

The drawing limit is **500 projected states**, inclusive, partitioned by label and violated-invariant set. Complete explorations through **100,000 concrete states** remain eligible under the work and evidence budgets below. Larger projections return `too_large` with exact projected and concrete counts after full runtime validation. The target of **20 visible arrows** is only advice (`arrow_target` and `over_arrow_target`); exceeding it never truncates evidence.

## Standalone SVG

`(*statechart.Result).SVG() (string, error)` renders a complete checked ordinary chart and its report as self-contained SVG XML. Call it on the result of `Compute`:

```go
chart, err := statechart.Compute(ctx, input, viewJSON)
if err != nil {
    return err
}
svg, err := chart.SVG()
if err != nil {
    return err
}
// The caller can save or serve svg as image/svg+xml.
```

Layout and XML serialization run entirely in Go, without host fonts, a browser, rendering executables, network access or external resources. Repeated and concurrent calls on the same input return identical bytes and never mutate any part of the result. Callers must not mutate it during rendering. The renderer checks structure and representability; the caller still owns the checked evidence, snapshot association, ratification and tool pins. Rendering a hand-built result does not authenticate it.

Rendering is processor-independent: the same checked input and options produce identical bytes for ordinary reader SVGs, comparison panels, animated posters and still posters. [#792's ratified plan](../.invariant/plans/issue-792.json) preserves the existing Go 1.27.3 arm64 output, including dashboard image identities. Arithmetic uses explicit `math.FMA` for the operations that compiler fused, preserving operands, signs and evaluation order; `float64` conversions force rounding elsewhere, including across temporary assignments and inlined helpers. This implements the deterministic rendering of [D-0347](../decisions/journal/D-0347.jsonl) and [D-0364](../decisions/journal/D-0364.jsonl).

Poster curve lengths and replay distances use the same explicit arithmetic for scaled hypotenuse calculations, preserving arm64's fused `1+q*q` and rounding the final product before accumulation. This keeps nearly equal segments in the same order when choosing arrow label positions; `math.Hypot` otherwise varies by processor and compiler fusion mode.

Poster arrow widths likewise preserve arm64's logarithm arithmetic for concrete step counts, including fusion inside the polynomial and reconstruction. Rounding the return value of `math.Log1p` alone cannot preserve widths at a decimal formatting boundary.

The ordinary package suite pins representative whole-image arm64 SHA-256 hashes and reruns the entire suite with implicit fusion disabled, using a recursion guard. It also checks poster label placement for nearly equal curve lengths and arrow widths at a logarithm rounding boundary, cross-compiles production code for arm64, rejects fused instructions without an explicit `math.FMA` source call and requires the same fused instruction inventory with implicit fusion disabled. Existing CI runs these checks automatically. From the repository root:

```sh
go test ./internal/statechart -count=1 -timeout 20m
go test ./internal/statechart -count=1 -timeout 20m -gcflags=all=-d=fmahash=n
go test ./internal/statechart -run '^TestStatechartOnlyExplicitFMA792$' -count=1 -timeout 5m
```

Every chart state, initial and visible arrow is drawn, including all self-loops, parallel arrows and reverse arrows. [#613's ratified plan](../.invariant/plans/issue-613.json) arranges states in left-to-right columns by their shortest visible-arrow distance from any initial state. Hidden arrows do not affect these distances. Stable neighbour-ordering passes reduce crossings within those columns; a forward chain has no crossings. Each rectangular state outline is sized from its own displayed text, independently of incident arrows and other states' labels. States are numbered in reading order, column by column and then top to bottom within a column, so initial states come first ([D-0354](../decisions/journal/D-0354.jsonl)). The drawing, each arrow's description, the initial indicators and the report use the same numbers, and the report lists states and arrows in that order.

Forward routes stay between adjacent columns. Same-column arrows and self-loops use separate side lanes, and back arrows return below the drawing. Each incidence has its own connection point; literal arrow labels occupy reserved areas on their own routes, clear of states and other labels. Vertical legs stay outside those label areas. Explicit newlines become positioned SVG lines, and long lines remain complete. The full report follows below the drawing in up to three balanced text columns at the same readable font size. State and occurrence captions use singular and plural wording. Large charts and long labels can still produce large images; the viewBox contains the entire drawing and report. The 500-projected-state drawing capacity and reader work/evidence budgets apply, with no additional arrow cutoff or sampling; the 20-arrow target remains visible advice.

The report displays bounded-model qualifications, constants, verbatim locked wording and pins, state membership and initial membership, violated invariant rules, unavailable model actions, every visible and hidden concrete step occurrence (including duplicates), hiding view-rule IDs, independent counts and their exact meanings, source configuration and tool provenance. Temporal counterexamples include their ordered states, values and loop or stutter as trace facts; they do not become state violations. Neither the image nor the report adds a proof claim. `metadata#statechart-data` contains the entire `Result` as inert JSON text, preserving all fields and occurrences.

The inspectable XML contract is:

| Element | Meaning |
| :-- | :-- |
| `g[data-state-id]` | One per checked state, with one rectangular outline, its exact label in `title`, and visible text |
| `g[data-initial]` | One per initial chart ID, with a directed path to its state |
| `g[data-from][data-to][data-label]` | One per visible arrow, with its exact label in `title`, visible text and a directed path |
| `metadata#statechart-data` | Full checked result as JSON, XML-escaped as text |
| Root `title` and `desc` | Meaningful accessible text, linked by `aria-labelledby` and `aria-describedby`; the root has `role="img"` |

This contract describes one chart's image. A proposal comparison's image, and a receipt's `reader.svg` that retains one, stack native panels: each panel keeps its own elements and metadata with its IDs prefixed `panelN-`, so `metadata#statechart-data` and the root `title` and `desc` belong to ordinary chart images only.

Element IDs are generated independently of reader labels and chart IDs. Text and attributes are XML-escaped, including markup-like text, quotes and URLs. Styling uses presentation attributes; arrowheads refer only to a local marker. There are no scripts, event handlers, stylesheets, links, foreign objects, embedded resources, DTDs or resource-loading attributes. Whitespace in rule wording and labels is preserved. Coordinates, ordering, colors, fonts and routing are implementation choices, not a pinned serialization format.

Nil or empty results, unsupported versions, missing or repeated initials, unknown endpoints, repeated state or arrow identities, inconsistent concrete membership, visibility or counts, and invalid reachability return an error and an empty string. Invalid UTF-8 and characters XML 1.0 cannot express also fail, including in metadata-only fields; nothing is silently replaced or dropped. Non-JSON temporal values fail too. Verification receipts save this SVG beside their JSON and Markdown. Modeled proposals retain Mermaid publication; the dashboard serves the same native SVG on modeled evidence cards.

## Posters

`(*statechart.Result).Poster(statechart.PosterOptions{Title, Animated}) (string, error)` draws the same checked chart for people to read. The complete report stays in the standalone SVG and the reader record; a poster leaves it out, so its size follows the chart, not the TLC graph. It validates the result exactly as `SVG` does, and refuses an unprintable title.

The subtitle keeps the reader label, checked-state count and bounds sorted by name. It wraps between whole items into as many lines as the final poster width needs, within the existing padding, with middle dots between items on each line. An item wider than a line is shortened at a Unicode character boundary with an ellipsis; its full literal text stays in the unchanged complete evidence image and reader record. Animated and still posters share this layout. Extra lines leave the title and exploration badge in place, move the whole chart, arrow labels, initial markers, replay and legend down together, and increase the canvas height. A subtitle that already fits leaves the poster bytes unchanged.

A poster reads top to bottom. States are layered by their longest path from the initial states and ordered within each layer by their neighbors. An arrow that skips layers threads through a slot of its own in each, clear of the cards it passes, and arrows that close a cycle sweep around the right, with their labels outside the arc. Each state is a card colored by its role: start, ordinary, final (no arrow leaves it) or breaking a rule. Its caption counts the concrete states it holds, and the steps that stay in it are chips inside the card, each with a small loop of its own and its count. An arrow's width follows its concrete steps, and its label pill carries its exact label and count. A poster keeps the standalone SVG's inspectable `g[data-state-id]`, `g[data-initial]` and `g[data-from][data-to][data-label]` elements, with exact labels in `title`, but not its `metadata`.

Animated, light flows along every arrow in its direction, the start pulses, a soft background drifts, and a token replays one real behavior: concrete steps the chart retains, chained from an initial concrete state. A small beam search keeps the walk that visits the most chart states, then the most arrows, then the shortest, and each card lights up as the token reaches it. The legend says how many steps the behavior takes. The motion is declarative SVG animation, with no script, stylesheet or outside resource. A still poster draws the same chart without motion, for readers who prefer reduced motion. The same chart always draws the same poster, and neither adds a proof claim. [D-0364](../decisions/journal/D-0364.jsonl) records posters, refining D-0353.

## JSON view version 1

The root requires `version`, `state` and `step`, and optionally accepts the separate `display_bounds` constant map described above:

```json
{
  "version": 1,
  "state": [
    {"id": "ready", "when": {"eq": [{"var": "phase"}, "\"idle\""]}, "label": "Ready"},
    {"id": "remaining", "when": true, "label": "Working"}
  ],
  "step": [
    {"id": "poll", "when": {"eq": [{"action": true}, "Poll"]}, "label": "Check progress", "hide": true},
    {"id": "remaining", "when": true, "label": "Continue"}
  ]
}
```

Both mappings are nonempty ordered rule arrays. Each rule has exactly `id`, `when`, `label`, and optionally `hide` for step rules. IDs and literal labels must be nonblank strings; IDs are unique within each mapping. `hide` must be boolean and defaults to false. State rules cannot hide states. The first matching rule wins; every concrete state and step must match.

| Expression | Meaning |
| :-- | :-- |
| `true`, `false` | Boolean literals |
| `{"eq":[term,term]}` | Equality of exactly two like-typed terms |
| `{"all":[when,...]}` | Conjunction; the empty array is true |
| `{"any":[when,...]}` | Disjunction; the empty array is false |
| `{"not":when}` | Boolean negation |

A term is a literal string or boolean, or exactly one lookup. State rules allow `{"var":"name"}`. Step rules allow `{"from":"name"}`, `{"to":"name"}` and `{"action":true}`. Variable lookups return exact TLC TLA+ **text**, including quotes and whitespace, as strings; the action lookup returns the original model action name. There is no numeric coercion. Missing variables refuse. Boolean expressions evaluate all operands, so an operand error cannot disappear behind a true disjunction or false conjunction. Later rules are not evaluated after a match, but all rules are structurally and statically type-checked before any mapping runs.

Views must be UTF-8 JSON, at most 1 MiB, with expression nesting at most 64 levels. Duplicate keys at any depth, unknown fields, trailing content, unsupported versions and ambiguous operators refuse, including in unreachable rules. The language has no imports, calls, loops, interpolation, mutation, environment, clock, randomness or host I/O. Text that resembles host code stays literal data. Views cannot supply graph, invariant or temporal evidence.

## Rule evidence

`EvaluateRules(context.Context, GraphDumper, dir string, graph tlc.GraphResult, lock project.Lock) (map[string]map[string]bool, error)` supplies the invariant matrix. `GraphDumper` has the existing `tlc.Runner.DumpGraph` signature, so a `tlc.Runner` satisfies it directly. The caller supplies the same immutable model snapshot used for the graph and the trusted lock and pinned toolchain.

The adapter validates graph completeness and counts, lock bounds and configured checks, then checks every locked statement's `tla.PinHash` against the source. It generates a temporary module extending the source, with one initial snapshot per concrete state, all original variable values, a fresh identity variable and a fresh record of invariant values. Only an explicit unchanged successor is permitted. TLC evaluates the original invariant operators; none are translated into Go. The replay uses the original constants and its own specification, with no invariant or property checks that could stop at the first false rule. A lock without invariants returns an empty row per concrete state without a replay.

The adapter calls `DumpGraph` once and inherits the runner's admission, isolation, memory limits and cancellation cleanup. Bare TLC model values receive fresh private constant aliases in the replay and its configuration; all original constants remain unchanged. It validates successful completion, the expected replay configuration and matching tool/version provenance. Every replay identity must join exactly once to an original state with the same variables. Comparison parses typed TLC values, ignoring layout whitespace outside strings and the order of set members, record fields and finite-function entries, including nested values. Tuple order, scalar types, function key types and quoted string contents remain exact. Printed integer intervals such as `1..2` are supported without expanding their members; equivalent enumerated integer sets compare equal. Malformed values and duplicate mapping keys refuse. Each rule record must contain exactly one boolean for every locked invariant. Unknown, duplicate, missing, changed or nonboolean evidence refuses with no matrix. Temporary source files are removed on every exit, and original model files, configuration and graph stay intact.

`Compute` requires this complete matrix, even when the graph itself checked some invariants. It refuses false values for invariants that the graph claims passed. Properties cannot appear in the state matrix. Temporal counterexamples must name locked properties, match the source module and TLC version, contain an ordered trace with a loop or stutter, and not contradict properties checked by the successful graph run. They remain trace facts in `report.temporal`; they never split states or become invented state violations. The report retains their JSON data without rounding integers.

These APIs validate evidence consistency; they do not authenticate an arbitrary caller's Go values or replace the gate. The caller owns the graph/source snapshot association, the lock's ratification and the tool pins. The pure evaluator cannot check source hashes itself. For a complete diagnostic graph containing failing invariants, dump without invariant/property checks, then evaluate rules separately. Verification still uses its original checks.

## Refusals and report

Every failed computation returns a nil result. `*Refusal` implements `error` with `Code`, `Message`, concrete `States`, concrete `Steps`, view `Rules`, and size `Actual`/`Limit`. Its diagnostic includes those fields. Cancellation preserves `context.Cause` through `errors.Is` and supplies no result.

| Code | Refused input |
| :-- | :-- |
| `invalid_view` | Malformed, unsupported, oversized or statically mistyped view |
| `invalid_graph` | Failed/inconsistent graph run, bad counts, identities, initials, endpoints, variables or concrete reachability |
| `invalid_evidence` | Incomplete or inconsistent lock, configuration, invariant matrix, replay or temporal facts |
| `unmapped_state`, `unmapped_step` | A concrete item matches no view rule |
| `evaluation` | A rule lookup fails, with its concrete item and rule ID |
| `partial_arrow` | Some occurrences in one source/label/target bucket hide while others show, even across original actions |
| `unreachable_chart` | Hiding disconnects a chart state from every chart initial |
| `empty_outgoing` | A chart state with outgoing buckets before hiding loses its last visible arrow |
| `too_large` | Projected states, concrete work or evidence volume exceeds its inclusive limit |

Hiding checks run in the table's order starting at `partial_arrow`. Refusals include offending concrete states, step occurrences and hiding rule IDs. A genuinely terminal state needs no synthetic arrow. Every fully hidden bucket appears in `report.hidden` with all members, multiplicity and sorted `hiding_rules`.

`report.rules` preserves all locked statements verbatim, including whitespace in `Says`. `report.source` records `module`, detached `config` (including bounds), `tool` (image and jar hash) and `tlc_version`. `report.counts` defines independent quantities, with the same explanations in `report.count_meanings`:

| Count | Meaning |
| :-- | :-- |
| `tlc_states` | Distinct reachable concrete states |
| `tlc_steps` | All dumped step occurrences, including duplicates and loops |
| `tlc_initial_states` | Distinct concrete initial states |
| `tlc_generated_states` | TLC initial generation, including duplicates, plus dumped steps |
| `chart_states` | Reader-label/violated-invariant partitions |
| `chart_arrows` | Visible source/label/target buckets |
| `chart_arrows_before_hiding` | All source/label/target buckets |
| `shown_steps`, `hidden_steps` | Concrete occurrences in visible and fully hidden buckets |

Shown plus hidden steps always equals `tlc_steps`; generated states are not steps.

## Complete graph foundation

`ParseGraphDOT(string) (*Graph, error)` reads the pinned TLC `dot,actionlabels` format. `Graph.States` contains `GraphState` entries with a fingerprint `ID`, the complete decoded `Label`, and a `Values` map from variable names to exact TLA+ text. Values preserve string escapes, whitespace and continuation indentation. `Graph.Initial` lists every initial fingerprint. `Graph.Steps` contains every `GraphStep{From, Action, To}` occurrence in dump order, including self-loops, repeated entries and different actions between the same endpoints. Labels never replace identities, and no states or steps are sampled or deduplicated.

The parser consumes the entire document and rejects truncated or malformed records, missing labels or initial states, duplicate state declarations or variable assignments, inconsistent variable sets, and steps with undeclared endpoints. Parsing alone establishes structural validity, not a completed search.

`Runner.DumpGraph(context.Context, dir, module string, Config) (*GraphResult, error)` runs TLC with the supplied specification, constants, invariants and temporal properties. Deadlock checking remains enabled. The returned result contains:

| Field | Meaning |
| :-- | :-- |
| `Graph` | All parsed states, initials and dumped steps |
| `Run` | The completed TLC `Result`, including version, outcome, generated and distinct states, and search depth |
| `StateCount`, `StepCount` | Independently counted graph states and step occurrences |
| `Module`, `Config` | The module name and a detached configuration snapshot; `Config.Constants` includes the supplied bounds |
| `Tool.Image`, `Tool.JarSHA256` | The supplied Java image and lowercase SHA-256 of the jar snapshot actually mounted for the run |

Completion requires balanced tool-message frames, version and initial-generation records, success, final statistics, search depth and finish records in order. Errors override an earlier success message. The final queue must be empty; distinct states must match `StateCount`, and distinct initial states must match `Graph.Initial`. Total generated states must equal initial states generated plus `StepCount`. Initial generation can include duplicates, so it is counted separately from distinct initial states. Generated states are never reported as the graph's step count. Numeric overflow, malformed or missing records, tool failures and cancellation return an error and no graph. Progress messages count toward nothing, including message 2269, which TLC can print while it computes initial states ([D-0338](../decisions/journal/D-0338.jsonl)). So does message 2143, `TLC_UNCHANGED_VARIABLE_CHANGED`, the warning TLC prints at class 3 when an `UNCHANGED` conjunct meets a variable that an earlier conjunct of the same step already primed to another value. The conjunct is false, as TLA+ says, so its branch adds no step and the counts above still reconcile. It is admitted only at class 3, after TLC's version record and before success, which is where TLC can print it: while it computes initial states, through an `ENABLED` in a state predicate, or while it explores steps. Every other warning, and that one at another class or place, still returns no graph ([D-0530](../decisions/journal/D-0530.jsonl)).

Both dump methods create a fresh temporary directory under the supplied model directory for configuration and output, and remove it on return. They consume only their own regular output file, refusing absent output or a symlink. Caller files such as `Invariant.cfg` and `states.dot` stay intact. `DumpGraph` also copies and hashes the jar there before running it. The caller still supplies the checksum-verified toolchain and digest-pinned Java image; the API records the actual jar hash rather than assuming the expected pin. The configuration snapshot has independent maps and slices.

Graph runs share the runner's TLC admission budget and container and Java heap limits. Canceled admission waits launch no container; running cancellation retains the caller's cause and joins Docker cleanup before releasing capacity. A canceled run never supplies graph evidence. The supplied context bounds the dump's lifetime.

These results describe the explored model within the supplied bounds, with TLC's fingerprint identities and guarantees. They are not an unbounded proof. The existing `Runner.Dump` returns raw DOT without claiming the completion guarantee. The dashboard continues to parse and compact its own display graph and match traces as before; its compaction does not alter this reusable graph.

## Proposal comparisons

`Compare(baseline, candidate ComparisonSnapshot) (*Comparison, error)` returns a detached, canonical version-1 comparison. Each snapshot contains `kind` (`proposal` or `ratification`), a human-readable `name`, module, exact model/includes/view bytes, captured lock and exactly one complete chart or explicit size limitation. Fresh unavailable snapshots also retain their scoped `display`. Neither snapshot contains earlier comparisons. The comparison fingerprint binds both snapshots, identities, deltas and qualifications. `Comparison.Validated() (*Comparison, error)` recomputes and checks every retained field and returns detached canonical evidence; `Validate()` delegates to it. Both check source pins, the complete lock, view, bounds, chart or limitation, occurrence multiplicities and fingerprints without running a verifier. A returned snapshot grants no continuing authority: standalone validation rechecks mutable inputs on every call. Each `Proposal.ValidateReader` recomputes one comparison against the current candidate, checks the entire retained record against it, and uses that call's detached result to check both `Target.baseline` and `comparison_baseline` independently. Canonical comparison bytes and proposal, lock, reader and verification identities are unchanged.

`baseline_identity` and `candidate_identity` contain SHA-256 identities for model, view, every include and the complete lock, plus the statement/bound proposal hash. `visible` and `before_hiding` contain added/removed states and arrows and changed records with complete `before`/`after` evidence. State identity is `State.ID`; arrow identity is `(From, Label, To)`. Members and step occurrences are sorted, preserving duplicates. Concrete members are TLC fingerprints, and TLC picks its fingerprint polynomial afresh on every run, so two explorations of one model name the same concrete states differently. A common state therefore changes only when its member or initial counts, violated rules or unavailable actions differ, and a common arrow only when its count, the multiset of its occurrences' actions or its hiding rules differ; changed records still keep complete `before`/`after` evidence. Before-hiding comparison combines visible and hidden buckets and ignores hiding rule IDs. A changed hidden model action remains evidence even when the reader label stays the same.

Revisions of new projects use the immediately preceding selected modeled proposal, including view-only revisions with the same statement hash. Only a proposal whose checked reader validates is selected: a draft that failed its checks is never a baseline, so after a failed first draft the revision starts afresh. An intervening question retains that selected source; a fork-only first draft is not an empty graph. Answering the last question carries the baseline and target on without making the next draft a revision, and a refused, oversized or unsupported draft keeps the previous proposal in its post, so the next revision keeps its baseline. Amendments capture the ratified project at one resolved commit, retaining it in `Target.baseline` across revisions, answers, saved results and restarts. Moving the branch does not change that baseline until another ratification of the project lands on it, or the issue names another project. The captured ratification could then never be ratified against, so the revision amends the project as it is now. Both drafting checks and the independent final check use detached caller-owned authority. Staged `baseline/` files, `previous/`, `proposal.json`, `reader.json` and `check-context.json` cannot replace it.

A legacy source without a view needs a drafting-supplied `baseline/view.json`. It is checked against the captured model/includes and original lock and bounds through the existing model gate, complete TLC graph, invariant replay and hiding checks. A missing or invalid supplied view produces actionable baseline diagnostics: supply or repair `baseline/view.json` and check again at the original bounds.

A nonempty captured amendment view is fixed, including when it is malformed or fails hiding checks. The prompt, drafting feedback and final diagnostic identify the project's saved `<project>/.invariant/view.json`; the diagnostic keeps the original reader refusal and its rule/action details. Repair the saved project view in a separate change, then open a new amendment issue to capture it. Replacing the staged `baseline/view.json` cannot repair this capture, and revising the existing issue cannot pick up a view-only branch fix. Saved results and markers retain the refused view through revisions and answers. Another ratification or a different project still resets the amendment as described above.

Both kinds of view guidance above are given only for the view's own refusals: a missing or invalid view, a rule that can't be evaluated, a state or step no rule maps, and hiding that disconnects the chart, removes a state's last outgoing arrow or hides only some occurrences of an arrow (`missing_view`, `invalid_view`, `evaluation`, `unmapped_state`, `unmapped_step`, `unreachable_chart`, `empty_outgoing` and `partial_arrow`). Any other baseline reader refusal, such as a refused TLC graph, a failed invariant replay, unreadable inputs or a render failure, keeps its cause and gets no view guidance. It says that a person has to look, because revising the draft retries the same captured baseline. The prompt, drafting feedback and final diagnostic make the same distinction ([D-0531](../decisions/journal/D-0531.jsonl)).

Each MCP checker and staged direct-check session has its own concurrency-safe memo of successful complete baseline model-gate and reader checks. Concurrent checks of the same inputs share the baseline work and receive detached evidence. Reuse requires the exact module and model, include names and bytes, effective view, complete captured lock and relevant pinned tool/configuration identity, including Java image and actual TLC jar bytes. Only the successfully checked chart or `too_large` evidence is retained; failed, canceled and incomplete work remains retryable. Cancellation is honored on hits, and the memo is discarded when the session exits. A new checker starts fresh, including after a checker restart using the same caller-context service. Every applicable candidate check runs again and every comparison is rebuilt, even for view-only revisions with an unchanged statement hash. Independent final validation starts with fresh caller-owned baseline validation, without using drafting caches or saved artifacts.

Keep faithful bounds: a successful `too_large` limitation records the exact exceeded reader dimension. Historical limitations without `kind` still mean more than 500 concrete states and unevaluated runtime views. A comparison with a limited side has no invented delta; it still retains the complete candidate when drawable and both scopes. These refinements follow [#701's ratified plan](../.invariant/plans/issue-701.json), preserving D-0362's sources and D-0378's caller-owned context transport. [D-0384](../decisions/journal/D-0384.jsonl) records F1-B, as [@gitdek's comment on #667](https://github.com/gitdek/invariant/issues/667#issuecomment-6693769970) chose, and [D-0385](../decisions/journal/D-0385.jsonl) the cache refinement.

`Comparison.Markdown()` and `Comparison.SVG()` present the complete candidate and baseline, exact identities, both bounds and a visible legend. Their report names each change once, by reader label, with its counts and actions rather than its concrete fingerprints, and lists before-hiding changes only where hiding makes them differ, so a report grows with the chart rather than the TLC graph. Source names must be printable, and verification turns a comparison that can't be drawn into a printable `comparison_diagnostic`. Added marks are green; removed marks are red and dashed. SVG groups retain ordinary state/arrow attributes and add `data-comparison-side="baseline|candidate"` and `data-change="added|removed|changed"`. All text stays literal; the shared native renderer adds no scripts or external resources. `Comparison.Qualifications()` supplies identical literal qualifications to check feedback, Markdown, SVG, receipt notes and artifacts, and dashboard proposal and receipt folded evidence under [#963's ratified plan](../.invariant/plans/issue-963.json). `view_changed` qualifies relabeling and hiding, `model_changed` identifies exact model or sibling include changes, differing bounds carry a displayed-scope qualification, and limited comparisons explain their unavailable delta. Equal charts do not establish behavioral equivalence, even with equal bounds; the comparison adds no proof claim.

`formalize.Reader.comparison` and `formalize.Changes.reader` retain the same checked comparison. Publication rejects missing or stale required evidence. The complete inline comment is tried first, with the configured compact fallback retaining the same comparison under the existing comment and marker limits. Ratification writes the comparison separately to `.invariant/comparison.json`; it does not enter the lock or statement hash. Synthesis protects and carries the original bytes, discarding replacement provenance from its workspace. Verification snapshots and validates this optional file before checks, retains it as `verify.Reader.comparison`, and recomputes `Reader.chart` from the final model as before. Damaged provenance produces `comparison_diagnostic` without displacing a healthy final chart. Comparison presence or damage never changes verdicts, assurance or verification fingerprints.

The project's `.invariant/reader.json` uses its original `comparison_ref` format: it remains an ordinary version-1 reader with `comparison_ref: {"version":1,"file":"comparison.json","fingerprint":"<comparison fingerprint>"}` and no inline `comparison`. `Current.ReadReader` resolves only that fixed sibling, requires regular unlinked evidence, validates its complete contents and fingerprint, and reconstructs the unchanged in-memory Reader. Missing, malformed, unsupported, unsafe or mismatched references refuse explicitly. Historical inline readers still load without a sibling, but any sibling must validate and agree with the inline evidence. A failed read never substitutes a different comparison or retains a previous reader. Ordinary and legacy rewrites remove stale comparisons, and legacy projects still need no reader. Proposals, formalization records and exports, inline factory markers, receipts and receipt reader companions remain self-contained when they fit. Under [#944's ratified plan](../.invariant/plans/issue-944.json), combined output overflow uses only the fixed digest-bound companions described under Reader limits, preserving independently fitting candidate and final evidence and original fingerprints. The optional `proposal_ref` references the whole saved formalization result, independently of project comparison storage.

These storage, staging and validation refinements implement [#717's ratified plan](../.invariant/plans/issue-717.json), preserving [D-0345](../decisions/journal/D-0345.jsonl)'s artifact bindings, [D-0351](../decisions/journal/D-0351.jsonl)'s independent receipt evidence, [D-0355](../decisions/journal/D-0355.jsonl)'s recovery and publication boundaries and [D-0362](../decisions/journal/D-0362.jsonl)'s comparison sources. [D-0387](../decisions/journal/D-0387.jsonl) records the new policy.

Structured receipts, Markdown, reader JSON/SVG companions and dashboard proposal and receipt pages retain both sources. When final model/include/view identities differ, they explicitly distinguish the retained proposal comparison from the independent final-model chart. Reusing output directories clears stale comparison exports. Dashboard immutable identities bind source snapshots and rendered contents, and restart revalidates saved comparisons; damage gets a visible diagnostic and no misleading comparison image.

Under [#730's ratified plan](../.invariant/plans/issue-730.json), dashboard comparisons and option previews share lookup, atomic saving, installation, restoration and retirement while keeping their typed validators and native script-free renderers. The complete detached input record and evidence kind/current validation and rendering contract key reuse, including all repository, issue, option, wording, source, choice, reader, comparison, receipt and diagnostic contents. Identical inputs skip further validation, rendering and successful evidence writes; changed inputs miss even with retained hashes and fingerprints, and failed saves retry without rebuilding. Published identities continue to bind both evidence and rendered bytes, preserving the same format's HTML/SVG, URLs and ETags.

Healthy saved proposal and option records are checked against their cards, built once and installed without rewriting their files, priming the same input lookup. A record that matches its card but draws under another identity, because pages are now drawn differently, is installed under the new identity alone and written there once, as long as it draws the card's outcome and words ([D-0557](../decisions/journal/D-0557.jsonl)). Existing memory entries cannot bypass restoration checks. Damage and obsolete formats produce isolated durable diagnostics while healthy siblings survive; receipt damage still rejects the whole saved snapshot and preserves archive retry. Only successful snapshot replacement or restart restoration reclaims unreachable proposal/preview pages, input entries and evidence files. Builds, publication and HTTP reads are coordinated so every live repository, sibling and receipt reference survives and an immutable URL never changes contents. [Dashboard retention](dashboard.md#modeled-decisions) describes this refinement of [D-0353](../decisions/journal/D-0353.jsonl), [D-0355](../decisions/journal/D-0355.jsonl), [D-0362](../decisions/journal/D-0362.jsonl) and [D-0368](../decisions/journal/D-0368.jsonl); source-snapshot trust and factory marker-author checks remain, and [D-0394](../decisions/journal/D-0394.jsonl) records it.

Under [#723's ratified plan](../.invariant/plans/issue-723.json), verification and the dashboard share captured-comparison validation and printable diagnostic wording. At the receipt commit the dashboard recomputes the expected comparison or diagnostic even when the receipt omits it. Presence and complete contents must agree symmetrically, including diagnostic code, message and source and candidate rules/bounds identity against the lock. Absence is distinct from an empty or damaged file. This adds no reader input-hash schema and does not require independently synthesized final sources to equal the retained proposal's sources.

Comparison-only failure leaves the complete independently checked final chart, report and posters available. Verification’s shared native renderer retains its original diagnostic panels and bytes. Under [#963's ratified plan](../.invariant/plans/issue-963.json), the dashboard validates those original panels, then shows a concise comparison-unavailable sentence with the complete literal `comparison_evidence` diagnostic in closed details, and draws only the independent final chart. The evidence page leads with the final model’s own outcome and puts that sentence in its retained proposal comparison section. All final model/include/view/lock, report and reader fingerprint, pin, bounds, tool, count, chart-consistency and companion checks remain required. The final drawing and report in the native SVG companion are checked separately from comparison presentation; intact metadata alone cannot excuse a forged drawing, and arbitrary archived SVG supplies no fallback. A final `too_large` or unavailable outcome keeps its specific cause and counts, with no invented chart. Public and `/act` rows, grouped implementation entries, table entries and evidence pages identify the affected project and fold the full literal diagnostic immediately below its concise reason.

Presentation URLs and ETags bind captured bytes, diagnostics and rendered contents, retaining unchanged no-comparison identities. Legitimate diagnostics survive restart; damaged cached fallback evidence still rejects the whole saved snapshot and its old images under D-0353, retries the archive and recovers from authoritative evidence. Verdicts, assurance, verification fingerprints, proposal hashes and locks remain unchanged. [D-0391](../decisions/journal/D-0391.jsonl) records this refinement of D-0351, D-0353, D-0362 and D-0364.

[D-0362](../decisions/journal/D-0362.jsonl) records the comparison and baseline policy for #648. The pinned-TLC coverage runs with:

```sh
go test -tags integration ./internal/formalize -run '^TestComparison648PinnedTLC$' -count=1 -timeout 10m
```

CI's integration shards run it, with the rest of the integration-tagged tests, on hand pull requests and the factory's plumbing pull requests, and invariant/gate needs them, so it isn't merger work ([D-0392](../decisions/journal/D-0392.jsonl)). The full gate and applicable real Python and TLAPS suites remain required.

The focused validation benchmark compares the pre-#717 validation algorithm,
retained in the test as `base`, with the candidate on identical detached
fixtures. Both amendment and carried baseline requirements are present, and
the graphs include duplicate hidden occurrences. Run it with:

```sh
go test ./internal/formalize -run '^$' -bench '^BenchmarkComparison717ValidateReader$' -benchmem -benchtime=200ms -count=3
```

Build measurements on Go 1.27.3, darwin/arm64, Apple M5 Pro (medians of three
runs; timing is evidence, not a test threshold):

| States | Base ms/op | Candidate ms/op | Base bytes/op | Candidate bytes/op | Base allocations/op | Candidate allocations/op |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 4 | 1.323 | 0.502 | 1,502,036 | 574,438 | 9,994 | 3,019 |
| 100 | 13.266 | 5.132 | 17,044,440 | 6,425,196 | 102,981 | 28,721 |
| 500 | 62.517 | 23.434 | 102,470,644 | 38,996,506 | 490,789 | 136,782 |

The merger ran the pinned-TLC `TestComparison648PinnedTLC` command above, with
`TestCheckRunsTheModelChecks` and `TestPreview639PinnedTLC`, on #720's head, and
all three passed. The offline acceptance, mutation, persistence, recovery and
receipt suites are build checks.

## Tests

SVG acceptance and regression tests inspect parsed XML for complete topology, actual endpoints, distinct routes, shortest-distance columns, branch ordering, independent state sizing, label and route clearance, compact complete reports, count grammar, literal multiline and Unicode text, accessible names, the full metadata snapshot, visible qualifications and local resource references. They render a 500-state, 999-arrow computed chart and exercise repeated and concurrent calls with no executables on PATH. Refusal cases include inconsistent structure and XML-inexpressible text in both drawn and metadata-only data. Factory acceptance checks compare the SVG's states, initials and labeled directed arrows with the unchanged published Mermaid:

```sh
go test -timeout 20m ./internal/statechart ./internal/factory
```

Reader acceptance and regression tests exercise total and typed mapping, complete concrete accounting, every hiding refusal, invariant signatures, temporal isolation, deterministic replay and concurrent evaluation, exact rule wording, detached snapshots, size boundaries and the advisory arrow target. Fake replay tests validate pins, generated TLA+ requests, complete identity/value joins, boolean evidence, cancellation and cleanup without changing the graph runner's fake contract. Value regressions cover intervals, reordered model-value sets, nested mappings and values TLC wraps over several lines, which the replay module joins onto one line so its junction lists still parse (#636), while refusing changed tuple order, types, string contents, interval endpoints and malformed values:

```sh
go test -timeout 20m ./internal/statechart ./internal/verify
```

Proposal tests exercise view repair, the independent final computation, fingerprint invalidation, persistence, recovery, amendments, ratification, literal rendering and above-capacity publication offline. The formalize integration test also checks the chart against pinned TLC:

```sh
go test -timeout 20m ./internal/formalize ./internal/factory ./cmd/invariant
go test -tags integration ./internal/formalize -run '^TestCheckRunsTheModelChecks$' -count=1 -timeout 5m
```

`TestReader586PinnedTLC` always exercises offline computation. Its opt-in real case evaluates two independently failing invariants and a structured payload, then checks that chart partitioning preserves both failures and all steps. `TestReader586ReplayValuesPinnedTLC` adds opt-in replay regressions for a one-state interval model, `RM = {z, a}` model values and a structured payload containing those values. Missing tools fail the opt-in cases. `TestReader586RealIntegration` and `TestReader586ReplayValuesRealIntegration` invoke them in CI's existing integration shards:

```sh
INVARIANT_STATECHART_REAL=1 go test ./internal/verify -run '^TestReader586(ReplayValues)?PinnedTLC$' -count=1 -timeout 5m
go test -tags integration ./internal/verify -run '^TestReader586(ReplayValues)?RealIntegration$' -count=1 -timeout 5m
```

The pinned-format fixtures, refusal cases, lifecycle tests and dashboard compatibility checks run without Docker:

```sh
go test -timeout 20m ./internal/tlc ./internal/dashboard ./internal/verify
```

To run the real graph case locally with Docker and the checksum-verified pinned TLC:

```sh
INVARIANT_TLC_GRAPH_REAL=1 go test ./internal/verify -run '^TestGraph575PinnedTLC$' -count=1 -timeout 5m
```

The existing integration shards discover `TestGraph575RealIntegration` under the `integration` tag. It calls the same real case, covering multiple initial states, structured values, loops, parallel actions, counts and provenance, and fails if the tools cannot run:

```sh
go test -tags integration ./internal/verify -run '^TestGraph575RealIntegration$' -count=1 -timeout 5m
go test -tags integration ./internal/verify/ ./internal/conformance/
```

This work rests on [D-0016](../decisions/journal/D-0016.jsonl), [D-0049](../decisions/journal/D-0049.jsonl), [D-0105](../decisions/journal/D-0105.jsonl), [D-0122](../decisions/journal/D-0122.jsonl) and [D-0294](../decisions/journal/D-0294.jsonl). [D-0335](../decisions/journal/D-0335.jsonl) records the graph-evidence policy. TLC ends its dump's cluster with `{rank = same; ...}` layout groups, one for each search depth, and the parser reads each strictly: every ID must name a state already listed.

[D-0343](../decisions/journal/D-0343.jsonl) records #586's JSON-view and rule-evidence policy, refining [D-0335](../decisions/journal/D-0335.jsonl).

Proposal identity and amendments also rest on [D-0034](../decisions/journal/D-0034.jsonl) and [D-0045](../decisions/journal/D-0045.jsonl). [D-0345](../decisions/journal/D-0345.jsonl) records #603's proposal-view, artifact-binding and publication policy, including the nonblocking size limitation, refining [D-0343](../decisions/journal/D-0343.jsonl).

Standalone SVG implements #608's ratified plan on the graph and reader contracts in D-0335 and D-0343, under D-0105, D-0122 and D-0294. [D-0347](../decisions/journal/D-0347.jsonl) records the native-rendering decision, refining [D-0343](../decisions/journal/D-0343.jsonl).

The reachability layout implements #613's ratified plan on D-0347 and D-0343, with documentation maintained under D-0122 and D-0294. [D-0349](../decisions/journal/D-0349.jsonl) records the layout choice, refining [D-0347](../decisions/journal/D-0347.jsonl).

Verification receipts implement #615's ratified plan on D-0343, D-0345 and D-0347, under D-0013, D-0105, D-0122 and D-0294. [D-0351](../decisions/journal/D-0351.jsonl) records the receipt policy, refining [D-0343](../decisions/journal/D-0343.jsonl).
