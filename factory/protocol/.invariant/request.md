# Authorize retrying a closed modeled draft in the issue protocol

Issue #975 in gitdek/invariant, opened by @invariant-code-factory[bot].

Project: factory/protocol

The owner chose option 1 of #945 on 19 November 2026: after a person closes a modeled build's failed draft without merging it, a writer's retry builds the same ratified statements again, from their ratification, in a new pull request. This covers a draft left by failure of the factory's own gate and that draft after an earlier retry watched it and CI's gate failed. Closing the pull request alone must not start a build.

Amend the existing issue protocol to authorize this path. Today OthersClose clears the failure and enters closed, Retry requires failed, and Rebuild requires the factory's own gate failure. Represent enough provenance to retain the eligible failed draft and its ratified proposal across watch, CI failure and closure. Distinguish this case from a merged pull request or an unrelated closed pull request; merely being closed must not confer rebuild authority. A retry posted after the human close must work whether the watcher has already reported that close or discovers it while handling the command. The ordering is the retry's posting time against GitHub's record of when the pull request closed, not the factory's close report. A retry posted while the draft was open requests a watch; if the person closes the draft before that retry is answered, answer it without a build and say that another retry builds again. Model that distinction without adding clocks or unbounded history.

The authorized transition returns to ratified with the same proposal and ratification. Clear the earlier pull request's head, CI result, lock, scope and merge state, and reset the stopped-build count as an explicit retry does. Only a human with repository write access can request it. A retry must stay attached to its eligible build rather than authorize a later attempt. While a modeled draft remains open, retry still watches that pull request. Preserve the existing plan-draft Rebuild path, stopped-build retries, revision and new-ratification path, and all current-head, scope, lock and trusted-base merge requirements.

Explicitly amend the pinned RebuildsOwnFailures guarantee and the RebuildAfterCI known bug to admit this closed-draft case while continuing to reject rebuilding an open pull request merely because CI failed. Keep BuildStartsClean meaningful. Update IssueProtocol.tla, the Go core and contracts, explorer and project README together. Include witnesses for own-gate failure then close then retry, and own-gate failure then watch then CI failure then close then retry, followed by a successful build, another failed draft or a stopped build. Include a witness for a pending watch whose draft closes before its answer, with no rebuild until a later retry. Include counterexamples for unauthorized retry, using the new modeled-draft rebuild path without an eligible close and subsequent retry, replacing merged work and retaining the old pull request's evidence. Preserve the ordinary watcher API and its existing behavior until the integration issue connects the new path.

This amendment also fulfills D-0465's instruction to remove the protocol's unused decision follow-up when the protocol is next amended for its own reasons. Remove the follow-up constants and bounds, variables, statements, Go core and contracts, explorer branches and tests from factory/protocol, as #891 did. Keep Next's grouping of the remaining actions and the explorer's report of each group's distinct outcomes, including successful self-loops and a refusal only when the whole group refuses; do not restore the slower enumeration of every leaf attempt. Keep this removal inside factory/protocol: nothing in internal/ or cmd/ uses that follow-up code, the ordinary watcher API remains usable, and factory/decision-followup stays as it is. Make the project's README, including its statement table and ratification account, match the amended lock; its table has lacked the follow-up statements since #428. Cite D-0465 and D-0293 in the amendment.

Keep the encoding finite and forgetful: use small finite sets and booleans, with no new counters, sequences or per-attempt sets. Clear new provenance wherever no statement reads it, including at a merge, a new draft or a rebuild; in particular, do not retain a closed-draft flag through someone else's merge when it serves no remaining statement. Before ratification, the proposal must report TLC's distinct states at the ratified bounds and one size larger, before and after the complete amendment. Today's grouped protocol has 132,486 and 940,960 states respectively. If the proposal exceeds 132,486 at the ratified bounds, or exceeds two and a half times today's count at either size, say so and explain why at the top of the proposal for the owner to decide before ratifying. The discussion's sketches are sizing estimates, not measurements of the final amendment.

The complete verification gate must fit the existing 40-minute project CI job. The pull request must compare its CI job time with today's 13.1–22.8 minutes over 54 runs from 13–19 November 2026, median 17.1, and compare its receipt's steps recorded with today's 1,503,852. Retain the receipt and TLC resource history showing that no conformance window ran out of memory and split, the failure mode reported in #659. Include all checks in that job and report measured evidence, not state counts alone.

This is a modeled amendment under D-0064 and D-0105, refining D-0202/D-0209 and the retry boundary in D-0191/D-0218, and removing D-0293's follow-up under D-0465. Inspect their dependents before drafting it. Obtain the owner's ratification of the changed statements through the normal amendment flow before changing pinned statements or ratified.lock; ratifying this issue plan alone does not ratify those statements. Run the complete factory/protocol verification gate, including model checks, witnesses, known bugs, Go proof and conformance. At merge, record the amendment with the decisions CLI and keep SPEC.md, README.md and docs/factory.md accurate under AGENTS.md, using a merger follow-up where factory scope requires it, before the next issue starts. Describe the amended core without claiming the watcher already uses the new path.

◉ Opened by Invariant for step 1 of 3 of the plan of issues on #945, which @gitdek [ratified](https://github.com/gitdek/invariant/issues/945#issuecomment-7466841620).

<!-- invariant-plan #945 sha256:a35502935de887b78fbffb745d7d188e385878c7d926465630cd614d8effc85c step 1 -->

## Discussion

**@gitdek:**

The baseline refusal above was #982. The drafter read TLC's warning that a variable listed as UNCHANGED had changed (message 2143) as incomplete completion evidence, so it refused factory/protocol's complete baseline graph. #987 fixed that: graph completion now admits that warning. #987 is merged and the watchers run it. Nothing in the issue changes, so this drafts it again as it stands.

**@gitdek:**

The baseline refusal is fixed (#987), and this revision's draft passed its checks. The factory couldn't publish it, though: the compact comment came to 299,663 bytes against a limit of 60,000. #992 is the fix. Once it's deployed, this gets `/invariant revise` again.

**@gitdek:**

The last draft passed its checks, but its compact comment was 299,663 bytes, and a comment can have 60,000. #999 fixed that and is deployed (#992, D-0558):
- A compact comment now gives each known-bug path one row.
- A compact amendment that still doesn't fit leaves the old TLA+ of the statements and definitions it removes to the saved record.

Measured against the last draft's saved record, the compact comment is now 57,936 bytes. Nothing in the amendment itself needs to change, so draft it again as it was.

**@gitdek:**

Before this amendment is ratified, change it in five ways. The rest of it stands.

**1. Remove the trusted-base dimension.** Remove the variable `trustedBase`, the step `Retarget`, the `trustedBase` conjunct in `Merge`, the invariant `MergedTrustedBase` and the known bug `MergeUntrustedBase`.

#945's step 1 says to preserve "all current-head, scope, lock and trusted-base merge requirements". But an ordinary merge has no trusted-base requirement in the model to preserve. The only one is `FollowupTrustedBase`, which this amendment removes.

The factory's trusted-base rule is D-0109's, which D-0248 applies to modeled projects: a pull request that changes files only a person merges waits for a person. The watcher enforces it, and maps that hold onto the protocol's existing unmergeable failure, `NoticeUnmergeable`. Leaving that step and `Merge`'s other guards as they are preserves the requirement.

`MergedTrustedBase` says something else:

- It says a merge's target must be trusted. That is not what "trusted base" means in D-0109 or in the factory's code.
- Nothing in the watcher can make `trustedBase` false, so for the running factory it never refuses anything.
- It costs about twice the states. With it, the model has 199,272 states at the ratified bounds. Without it, the model has 101,172.
- The explorer's estimated steps recorded rise to about 2.04 million with it, and fall to about 1.0 million without it. Today's figure is 1,503,852.
- It is why this amendment exceeds 132,486 at the ratified bounds.

Every other statement still holds without these five pieces, and every check passes.

**2. Name one modeled proposal, not a set.** Replace the bound `ModeledProposals = {p1}` with a single model value that isn't `p1`:

```
ModeledProposal = p2
```

Then define `ModeledProposals == {ModeledProposal}`, so the statements read as they do now. The Go core and explorer treat P2 as the modeled proposal.

`{p1}` causes two problems:

- **It can break the plan rebuilds the watcher checks.** The watcher always maps an issue's current proposal onto P1 (`rename` in `internal/factory/protocol.go`). It takes a step only if the protocol's `Successors` include it. If the Go core counts P1 as modeled, as the bound says, the protocol refuses every plan Rebuild the watcher checks. `internal/factory`'s rebuild tests would then fail in CI on this issue's pull request, which can change only `factory/protocol`. The plan asks that the ordinary watcher API and its existing behavior stay as they are until the integration issue. With P2 modeled, P1 stays a plan, so today's plan rebuilds still work, and the integration issue maps a modeled project's proposal onto P2.
- **One size larger, the gate checks a much bigger model than the header reports.** The gate adds the next value to every set of numbered model values, so `{p1}` becomes `{p1, p2}`. The header assumes it stays `{p1}`. At the gate's bounds, TLC finds 6,405,008 states, 6.8 times today's 940,960, and takes about five times as long as it does today. The gate allows that run three minutes. If it runs out, the check one size larger is no longer claimed. The explorer would also need a numeric `ModeledProposals` constant for the gate to resize.

A single value has no next size, so one size larger still has exactly one modeled proposal.

**3. Pin the plan-only Rebuild in `RebuildsOwnFailures`.** The guard `ratified \notin ModeledProposals` in `Rebuild` is what keeps a writer's retry from replacing an open modeled draft, which must still be watched.

The guard sits in an action, which the build may change, and no pinned statement depends on it:

- `RebuildsOwnFailures` accepts `"gate"` for any proposal, though its words say "only after a plan build failed its own gate".
- A Rebuild of an open modeled draft breaks no pinned statement.

Give `RebuildsOwnFailures` the clause its words promise:

```tla
RebuildsOwnFailures ==
    /\ rebuiltAfter \in {"none", "gate"} \cup ClosedRebuildReasons
    /\ rebuiltAfter = "gate" => ratified \notin ModeledProposals
```

Then add a hypothetical known bug that must break it. `RebuildOpenModeledDraft`: "A writer's retry replaces an open modeled draft through a plan's Rebuild, instead of watching it."

```tla
RebuildOpenModeledDraft ==
    \E a \in Actors :
        /\ ratified \in ModeledProposals
        /\ ~githubClosed
        /\ a \in Directors
        /\ state = "failed"
        /\ failure = "gate"
        /\ head # NoHead
        /\ state' = "ratified"
        /\ directedBy' = a
        /\ failure' = "none"
        /\ stops' = 0
        /\ rebuiltAfter' = failure
        /\ ResetPR
        /\ UNCHANGED <<open, proposal, amends, base, ratified, ratifiedBase>>
        /\ draftOrigin' = "none"
        /\ githubClosed' = FALSE
        /\ retryIntent' = "none"
        /\ rebuildReceipt' = NoRebuildReceipt
```

**4. Pin the order of a retry against the close.** The issue requires an order between a retry and the close:

- A retry rebuilds only when it was posted after GitHub recorded the close.
- A retry posted while the draft was open is a watch.
- A watch still waiting when the draft closes is answered without a build, saying another retry is needed.

`PostModeledRetry` and `AnswerModeledWatch` get this right, but only those actions enforce it, and the build may change them:

- `ClosedRebuildAuthorized` checks that the receipt's intent is `"rebuild"`, not how it got there.
- `WatchCloseNeedsAnotherRetry` says what `"again"` implies, not that a closed watch must be answered with it.
- Each of these steps breaks no pinned statement:
  - one that turns a waiting watch into a rebuild when GitHub closes the draft;
  - one that records a retry on an open draft as a rebuild;
  - one that answers a closed watch as an ordinary watch.

Add this property. `RetryFollowsClose`: "A retry counts as a rebuild only when it was posted after GitHub recorded the modeled draft's close. A watch still waiting when the draft closes is answered with another retry required, never with a rebuild or an ordinary watch."

```tla
RetryFollowsClose ==
    [][ /\ (retryIntent' = "rebuild" /\ retryIntent # "rebuild" =>
               githubClosed /\ retryIntent \in {"none", "again"})
        /\ (retryIntent = "watch" /\ githubClosed /\ draftOrigin' # "none" =>
               retryIntent' \in {"watch", "again"}) ]_vars
```

Then add hypothetical known bugs that must break it.

`CloseTurnsWatchIntoRebuild`: "A retry posted while the modeled draft was open becomes a rebuild when the draft closes."

```tla
CloseTurnsWatchIntoRebuild ==
    /\ state \in {"pr_open", "failed"}
    /\ draftOrigin # "none"
    /\ ~githubClosed
    /\ retryIntent = "watch"
    /\ githubClosed' = TRUE
    /\ retryIntent' = "rebuild"
    /\ UNCHANGED <<state, open, proposal, amends, base, ratified, ratifiedBase,
                   head, gate, prLock, scope, mergedBy, mergedHead, directedBy,
                   stops, failure, rebuiltAfter, draftOrigin, rebuildReceipt>>
```

`ClosedWatchAnsweredAsOpen`: "A watch still waiting when its draft closes is answered as a watch of an open pull request, without saying another retry is needed."

```tla
ClosedWatchAnsweredAsOpen ==
    /\ retryIntent = "watch"
    /\ draftOrigin # "none"
    /\ githubClosed
    /\ state \in {"pr_open", "failed"}
    /\ state' = "pr_open"
    /\ retryIntent' = "none"
    /\ failure' = "none"
    /\ UNCHANGED <<open, proposal, amends, base, ratified, ratifiedBase,
                   head, gate, prLock, scope, mergedBy, mergedHead, directedBy,
                   stops, rebuiltAfter, draftOrigin, githubClosed, rebuildReceipt>>
```

If the comment has room, also add `OpenRetryCountsAsRebuild`: "A retry posted while the modeled draft is open counts as a rebuild."

```tla
OpenRetryCountsAsRebuild ==
    \E a \in Actors :
        /\ a \in Directors
        /\ draftOrigin # "none"
        /\ ~githubClosed
        /\ state \in {"pr_open", "failed"}
        /\ retryIntent \in {"none", "again"}
        /\ directedBy' = a
        /\ retryIntent' = "rebuild"
        /\ UNCHANGED <<state, open, proposal, amends, base, ratified, ratifiedBase,
                       head, gate, prLock, scope, mergedBy, mergedHead,
                       stops, failure, rebuiltAfter, draftOrigin, githubClosed,
                       rebuildReceipt>>
```

With points 3 and 4, the words of `RebuildsOwnFailures`, `ClosedRebuildAuthorized` and `WatchCloseNeedsAnotherRetry` are backed by pinned TLA+, so keep them as they are. The compact comment is close to its 60,000-byte limit, and removing point 1's statements makes room for these.

**5. Update the model's header to the gate's sizes.** With these changes, TLC finds:

- 101,172 states at the ratified bounds;
- 1,922,112 states one size larger, with `Heads`, `Proposals` and `Questions` one larger and `ModeledProposal` still `p2`.

Today's counts are 132,486 and 940,960. Both new counts are under #945's limits: 132,486 at the ratified bounds and 2,352,400 one size larger. An estimate from TLC's state graph puts the explorer's steps recorded near 1.0 million, against today's 1,503,852.

Checked with TLC on the changed model:

- No invariant is violated at either size, and `RetryFollowsClose` holds.
- All 26 witnesses are reached.
- Every known bug is caught by the statement it names: the 17 kept, plus the new ones.

The rest stands.
