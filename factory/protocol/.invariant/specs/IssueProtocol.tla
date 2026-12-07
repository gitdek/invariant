---- MODULE IssueProtocol ----

\* Sizing for owner review before statement ratification (#975).
\* Distinct TLC states, before -> complete amendment:
\*   Ratified bounds: 132,486 -> 101,172 (0.764x).
\*   One size larger: 940,960 -> 1,922,112 (2.043x).
\* Both counts are below the issue's limits: 132,486 at ratified bounds
\* and 2,352,400 one size larger. BEFORE counts are the issue's measured
\* grouped baseline; fresh complete TLC checks reproduce both AFTER counts.
\* Larger bounds add h3, p3 and f3 to Heads, Proposals and Questions;
\* all other bounds stay fixed, including the single ModeledProposal = p2.
\* ModeledProposals == {ModeledProposal}; P1 stays on the ordinary plan path,
\* preserving the watcher's current proposal renaming and plan Rebuild API.
\* The Go core and explorer must likewise treat P2 as the modeled proposal.
\* D-0465/D-0293's follow-up removal is complete in this model. No ordinary
\* trusted-base dimension is added: D-0109/D-0248's human-merge file hold is
\* enforced by the watcher and mapped to NoticeUnmergeable, not target trust.
\* The revision pins plan-only Rebuild and retry/close ordering, with 26
\* witnesses and 21 hypothetical bugs; RetryFollowsClose is a safety property
\* and assumes no fairness or promise of a future human command.
\* Both candidate sizes passed invariants, deadlock, witness, property and
\* known-bug checks. Each TLC resource history reports one attempt per check,
\* memory 2048 MiB and heap 1536 MiB, with no OOM retry; no code replay ran.
\* The owner's graph estimate is near 1.0 million explorer steps recorded;
\* it is an estimate, not a measured Go conformance receipt.
\* Reader replay exceeds 100,000 states: no chart, full view mapping/hiding check
\* or behavioral-equivalence conclusion is supplied by the size comparison.
\* The required complete Go/Gobra/conformance gate is a build-stage obligation
\* after statement ratification, with all checks in the 40-minute project job.
\* Compare measured CI time against 13.1--22.8 minutes (54 runs on 13--19
\* November 2026, median 17.1) and receipt steps against 1,503,852;
\* retain the receipt and TLC resource history,
\* including evidence that no conformance window exhausted memory and split.
\* These formalization checks do not run Go/Gobra/conformance or measure that
\* CI job or its receipt steps; those requirements remain unverified here.
\* Build the Go core, contracts, grouped explorer and project README together.
\* The explorer reports distinct outcomes for each Next group, including
\* successful self-loops, and refusal only when the whole group refuses.
\* Delete follow-up-only code and tests inside factory/protocol only; retain
\* ordinary watcher signatures and keep new-path integration for parent #945.
\* README's complete statement table and ratification account must match the
\* amended lock. Do not update ratified.lock before owner statement ratification.
\* At merge, use the decisions CLI and keep SPEC.md, README.md and
\* docs/factory.md accurate under AGENTS.md, with a scoped merger follow-up
\* before another issue starts. Decision dependents were not supplied here;
\* dependency review remains required before ratification.
EXTENDS Naturals, FiniteSets, Sequences

CONSTANTS Actors, Writers, Bots, Questions, Proposals, ModeledProposal,
          Heads, NoP, NoHead, NoActor, NoRebuildReceipt

VARIABLES state, open, proposal, amends, base, ratified, ratifiedBase,
          head, gate, prLock, scope, mergedBy, mergedHead, directedBy,
          stops, failure, rebuiltAfter,
          draftOrigin, githubClosed, retryIntent, rebuildReceipt

vars == <<state, open, proposal, amends, base, ratified, ratifiedBase,
          head, gate, prLock, scope, mergedBy, mergedHead, directedBy,
          stops, failure, rebuiltAfter,
          draftOrigin, githubClosed, retryIntent, rebuildReceipt>>

\* Issue #975, parent #945 option 1: an unmerged modeled failed draft can
\* be rebuilt only for a writer's retry posted after GitHub's close event.
\* D-0064/D-0105: these changed statements require separate ratification.
\* Refines D-0202/D-0209 and the retry boundary of D-0191/D-0218.
\* D-0465 removes D-0293's unused decision-follow-up adapter here only;
\* factory/decision-followup and ordinary watcher integration are separate.
\* No new clocks, counters, histories or sets of attempts are introduced.
\* ModeledProposals partitions ratified proposals from the existing plan path.
\* A current draft has one origin; a retry intent belongs only to that draft.
\* githubClosed records the external close, independently of the factory post.
\* A later observation of a merge consumes all pending close/retry authority.
\* rebuildReceipt is a one-step audit, discarded when the next build runs;
\* rebuiltAfter alone survives long enough to witness that build's outcome.

Kinds == {"none", "asked", "proposed", "stuck", "unsupported",
          "ratified", "pr_open", "failed", "merged", "closed"}

Failures == {"none", "stopped", "limit", "gate", "ci", "unmergeable"}

MaxStops == 2

Directors == Writers \ Bots

ModeledProposals == {ModeledProposal}

Locks == Proposals \cup {NoP}

Building == {"ratified", "pr_open", "failed", "merged"}

FactoryMerged == state = "merged" /\ mergedBy = "factory"


ClosedRebuildReasons == {"closed-gate", "closed-ci"}

RebuildReasons == Failures \cup ClosedRebuildReasons

DraftOrigins == {"none", "gate", "ci"}

RetryIntents == {"none", "watch", "rebuild", "again"}

RebuildReceiptType ==
    [eligible : BOOLEAN, closed : BOOLEAN, intent : RetryIntents,
     merged : BOOLEAN, proposal : Locks, ratification : Locks, basis : Locks]

\* This is evidence of the immediately preceding transition, never authority
\* for a later attempt, and it contains no old head, CI, lock or scope data.
ClosedRebuildRecorded == state = "ratified" /\ rebuiltAfter \in ClosedRebuildReasons

TypeOK ==
    /\ state \in Kinds
    /\ open \subseteq Questions
    /\ proposal \in Locks
    /\ amends \in Locks
    /\ base \in Locks
    /\ ratified \in Locks
    /\ ratifiedBase \in Locks
    /\ head \in Heads \cup {NoHead}
    /\ gate \in [Heads -> {"none", "pending", "pass", "fail"}]
    /\ prLock \in Locks
    /\ scope \in {"one", "many"}
    /\ mergedBy \in {"nobody", "factory", "other"}
    /\ mergedHead \in Heads \cup {NoHead}
    /\ directedBy \in Actors \cup {NoActor}
    /\ stops \in Nat
    /\ failure \in Failures
    /\ rebuiltAfter \in RebuildReasons
    /\ draftOrigin \in DraftOrigins
    /\ githubClosed \in BOOLEAN
    /\ retryIntent \in RetryIntents
    /\ rebuildReceipt \in {NoRebuildReceipt} \cup RebuildReceiptType

OnlyDirectorsDirect == directedBy \in Directors \cup {NoActor}

RatifiesCurrentProposal ==
    state \in Building => (ratified # NoP /\ ratified = proposal)

NoOpenQuestionsWhenRatified == state \in Building => open = {}

AmendsHeldLock == state \in Building => ratifiedBase = amends

MergedGatePassed == FactoryMerged => gate[mergedHead] = "pass"

MergedCurrentHead == FactoryMerged => mergedHead = head

MergedOneProject == FactoryMerged => scope = "one"

MergedLockRatified == FactoryMerged => prLock = ratified

StopLimit == stops <= MaxStops

StoppedHasNoPullRequest == failure \in {"stopped", "limit"} => head = NoHead

BuildStartsClean ==
    state = "ratified" =>
        /\ head = NoHead
        /\ gate = [h \in Heads |-> "none"]
        /\ prLock = NoP
        /\ scope = "one"
        /\ mergedBy = "nobody"
        /\ mergedHead = NoHead

RebuildsOwnFailures ==
    /\ rebuiltAfter \in {"none", "gate"} \cup ClosedRebuildReasons
    /\ rebuiltAfter = "gate" => ratified \notin ModeledProposals

QuestionsAsked == state = "asked"

GotStuck == state = "stuck"

FoundUnsupported == state = "unsupported"

PullRequestFailed == state = "failed"

OthersClosed == state = "closed"

OthersMerged == state = "merged" /\ mergedBy = "other"

FactoryMerges == FactoryMerged

AmendmentMerges == FactoryMerged /\ ratifiedBase # NoP

BuildStopped == state = "failed" /\ failure = "stopped"

BuildRefusedAtLimit == state = "failed" /\ failure = "limit"

OwnGateFailed == state = "failed" /\ failure = "gate" /\ head # NoHead

CannotMerge == state = "failed" /\ failure = "unmergeable"

RebuiltAndMerged == rebuiltAfter = "gate" /\ FactoryMerged

RebuiltAndStopped == rebuiltAfter = "gate" /\ state = "failed" /\ failure = "stopped"

RebuiltFailedAgain == rebuiltAfter = "gate" /\ state = "failed" /\ failure = "gate" /\ head # NoHead


ClosedRebuildAuthorized ==
    ClosedRebuildRecorded =>
        /\ rebuildReceipt # NoRebuildReceipt
        /\ rebuildReceipt.eligible
        /\ rebuildReceipt.closed
        /\ rebuildReceipt.intent = "rebuild"
        /\ ~rebuildReceipt.merged

ClosedRebuildKeepsRatification ==
    ClosedRebuildRecorded =>
        /\ proposal = rebuildReceipt.proposal
        /\ ratified = rebuildReceipt.ratification
        /\ ratifiedBase = rebuildReceipt.basis

ClosedRebuildResetsStops == ClosedRebuildRecorded => stops = 0

RetryAttachedToDraft ==
    retryIntent # "none" =>
        /\ draftOrigin # "none"
        /\ head # NoHead
        /\ state \in {"failed", "pr_open", "closed"}
        /\ proposal = ratified
        /\ ratified \in ModeledProposals
        /\ mergedBy = "nobody"

WatchCloseNeedsAnotherRetry ==
    retryIntent = "again" => state = "closed" /\ githubClosed

DraftProvenanceIsLive ==
    /\ (draftOrigin # "none" =>
           /\ ratified \in ModeledProposals
           /\ proposal = ratified
           /\ head # NoHead
           /\ state \in {"pr_open", "failed", "closed"}
           /\ mergedBy = "nobody")
    /\ (githubClosed => draftOrigin # "none")
    /\ (rebuildReceipt # NoRebuildReceipt => ClosedRebuildRecorded)

\* Temporal safety: classify a posted retry against GitHub's close record,
\* and do not promote or silently consume a pending watch after that close.
RetryFollowsClose ==
    [][ /\ (retryIntent' = "rebuild" /\ retryIntent # "rebuild" =>
               githubClosed /\ retryIntent \in {"none", "again"})
        /\ (retryIntent = "watch" /\ githubClosed /\ draftOrigin' # "none" =>
               retryIntent' \in {"watch", "again"}) ]_vars

ClosedOwnGateRetryReady == rebuiltAfter = "closed-gate" /\ state = "ratified"

ClosedCIRetryReady == rebuiltAfter = "closed-ci" /\ state = "ratified"

ClosedOwnGateRetryMerges == rebuiltAfter = "closed-gate" /\ FactoryMerged

ClosedOwnGateRetryFailsAgain == rebuiltAfter = "closed-gate" /\ OwnGateFailed

ClosedOwnGateRetryStops == rebuiltAfter = "closed-gate" /\ BuildStopped

ClosedCIRetryMerges == rebuiltAfter = "closed-ci" /\ FactoryMerged

ClosedCIRetryFailsAgain == rebuiltAfter = "closed-ci" /\ OwnGateFailed

ClosedCIRetryStops == rebuiltAfter = "closed-ci" /\ BuildStopped

PendingWatchAnsweredClosed == retryIntent = "again" /\ state = "closed"

RetryPostedBeforeCloseReport == retryIntent = "rebuild" /\ state # "closed"

RetryPostedAfterCloseReport == retryIntent = "rebuild" /\ state = "closed"

Init ==
    /\ state = "none"
    /\ open = {}
    /\ proposal = NoP
    /\ amends = NoP
    /\ base = NoP
    /\ ratified = NoP
    /\ ratifiedBase = NoP
    /\ head = NoHead
    /\ gate = [h \in Heads |-> "none"]
    /\ prLock = NoP
    /\ scope = "one"
    /\ mergedBy = "nobody"
    /\ mergedHead = NoHead
    /\ directedBy = NoActor
    /\ stops = 0
    /\ failure = "none"
    /\ rebuiltAfter = "none"
    /\ draftOrigin = "none"
    /\ githubClosed = FALSE
    /\ retryIntent = "none"
    /\ rebuildReceipt = NoRebuildReceipt

ResetPR ==
    /\ head' = NoHead
    /\ gate' = [h \in Heads |-> "none"]
    /\ prLock' = NoP
    /\ scope' = "one"
    /\ mergedBy' = "nobody"
    /\ mergedHead' = NoHead

\* A build stopped before it made a pull request.
StoppedBuild == state = "failed" /\ head = NoHead

\* Every draft the factory can post: questions, statements, stuck or unsupported.
Drafts ==
    {[kind |-> "asked", open |-> Q, p |-> NoP] : Q \in (SUBSET Questions) \ {{}}}
    \cup {[kind |-> "proposed", open |-> {}, p |-> p] : p \in Proposals}
    \cup {[kind |-> k, open |-> {}, p |-> NoP] : k \in {"stuck", "unsupported"}}

\* The factory posts draft d: it asks questions, proposes statements against
\* the base branch's current lock, gets stuck, or finds the issue unsupported.
Draft(d) ==
    /\ ResetPR
    /\ ratified' = NoP
    /\ ratifiedBase' = NoP
    /\ failure' = "none"
    /\ rebuiltAfter' = "none"
    /\ UNCHANGED <<base, stops>>
    /\ state' = d.kind
    /\ open' = d.open
    /\ proposal' = d.p
    /\ amends' = IF d.kind = "proposed" THEN base ELSE NoP
    /\ draftOrigin' = "none"
    /\ githubClosed' = FALSE
    /\ retryIntent' = "none"
    /\ rebuildReceipt' = NoRebuildReceipt

Solve(a, d) ==
    /\ a \in Directors
    /\ state \in {"none", "stuck", "unsupported", "closed"} \/ StoppedBuild
    /\ directedBy' = a
    /\ Draft(d)

Revise(a, d) ==
    /\ a \in Directors
    /\ state \in {"asked", "proposed", "stuck", "unsupported", "closed"} \/ StoppedBuild
    /\ directedBy' = a
    /\ Draft(d)

\* Answering the last open question drafts again, as d.
Choose(a, q, d) ==
    /\ a \in Directors
    /\ state = "asked"
    /\ q \in open
    /\ directedBy' = a
    /\ IF open = {q}
          THEN Draft(d)
          ELSE /\ open' = open \ {q}
               /\ UNCHANGED <<state, proposal, amends, base, ratified, ratifiedBase,
                              head, gate, prLock, scope, mergedBy, mergedHead,
                              stops, failure, rebuiltAfter,
                              draftOrigin, githubClosed, retryIntent, rebuildReceipt>>

Ratify(a, p) ==
    /\ a \in Directors
    /\ state = "proposed"
    /\ open = {}
    /\ p = proposal
    /\ base = amends
    /\ state' = "ratified"
    /\ ratified' = p
    /\ ratifiedBase' = base
    /\ directedBy' = a
    /\ UNCHANGED <<open, proposal, amends, base,
                   head, gate, prLock, scope, mergedBy, mergedHead,
                   stops, failure, rebuiltAfter>>
    /\ UNCHANGED <<draftOrigin, githubClosed, retryIntent, rebuildReceipt>>

Build(h) ==
    /\ state = "ratified"
    /\ stops < MaxStops
    /\ h \in Heads
    /\ state' = "pr_open"
    /\ head' = h
    /\ gate' = [gate EXCEPT ![h] = "pending"]
    /\ prLock' = ratified
    /\ scope' = "one"
    /\ UNCHANGED <<open, proposal, amends, base, ratified, ratifiedBase,
                   mergedBy, mergedHead, directedBy, stops, failure, rebuiltAfter>>
    /\ draftOrigin' = "none"
    /\ githubClosed' = FALSE
    /\ retryIntent' = "none"
    /\ rebuildReceipt' = NoRebuildReceipt

\* The build starts, then stops before it makes a pull request.
StopBuild ==
    /\ state = "ratified"
    /\ stops < MaxStops
    /\ state' = "failed"
    /\ stops' = stops + 1
    /\ failure' = "stopped"
    /\ UNCHANGED <<open, proposal, amends, base, ratified, ratifiedBase,
                   head, gate, prLock, scope, mergedBy, mergedHead, directedBy, rebuiltAfter>>
    /\ draftOrigin' = "none"
    /\ githubClosed' = FALSE
    /\ retryIntent' = "none"
    /\ rebuildReceipt' = NoRebuildReceipt

\* Two builds have already stopped partway, so the factory won't start another.
RefuseBuild ==
    /\ state = "ratified"
    /\ stops = MaxStops
    /\ state' = "failed"
    /\ failure' = "limit"
    /\ UNCHANGED <<open, proposal, amends, base, ratified, ratifiedBase,
                   head, gate, prLock, scope, mergedBy, mergedHead, directedBy,
                   stops, rebuiltAfter>>
    /\ draftOrigin' = "none"
    /\ githubClosed' = FALSE
    /\ retryIntent' = "none"
    /\ rebuildReceipt' = NoRebuildReceipt

\* The code fails the gate in the factory's own run: it opens a draft pull
\* request and posts that the build failed.
BuildFailsGate(h) ==
    /\ state = "ratified"
    /\ stops < MaxStops
    /\ h \in Heads
    /\ state' = "failed"
    /\ head' = h
    /\ gate' = [gate EXCEPT ![h] = "pending"]
    /\ prLock' = ratified
    /\ scope' = "one"
    /\ failure' = "gate"
    /\ UNCHANGED <<open, proposal, amends, base, ratified, ratifiedBase,
                   mergedBy, mergedHead, directedBy, stops, rebuiltAfter>>
    /\ draftOrigin' = IF ratified \in ModeledProposals THEN "gate" ELSE "none"
    /\ githubClosed' = FALSE
    /\ retryIntent' = "none"
    /\ rebuildReceipt' = NoRebuildReceipt

\* Someone pushes a new head commit to the pull request, with any content.
Push(h, l, s) ==
    /\ ~githubClosed
    /\ state \in {"pr_open", "failed"}
    /\ head # NoHead
    /\ h # head
    /\ head' = h
    /\ gate' = [gate EXCEPT ![h] = "pending"]
    /\ prLock' = l
    /\ scope' = s
    /\ rebuiltAfter' = "none"
    /\ UNCHANGED <<state, open, proposal, amends, base, ratified, ratifiedBase,
                   mergedBy, mergedHead, directedBy, stops, failure>>
    /\ UNCHANGED <<draftOrigin, githubClosed, retryIntent, rebuildReceipt>>

\* CI's gate reports result r on the pull request's current head.
CIGate(r) ==
    /\ ~githubClosed
    /\ state \in {"pr_open", "failed"}
    /\ head # NoHead
    /\ gate[head] = "pending"
    /\ r \in {"pass", "fail"}
    /\ gate' = [gate EXCEPT ![head] = r]
    /\ UNCHANGED <<state, open, proposal, amends, base, ratified, ratifiedBase,
                   head, prLock, scope, mergedBy, mergedHead, directedBy,
                   stops, failure, rebuiltAfter>>
    /\ UNCHANGED <<draftOrigin, githubClosed, retryIntent, rebuildReceipt>>

NoticeFail ==
    /\ ~githubClosed
    /\ state = "pr_open"
    /\ gate[head] = "fail"
    /\ state' = "failed"
    /\ failure' = "ci"
    /\ UNCHANGED <<open, proposal, amends, base, ratified, ratifiedBase,
                   head, gate, prLock, scope, mergedBy, mergedHead, directedBy,
                   stops, rebuiltAfter>>
    /\ draftOrigin' = IF draftOrigin # "none" THEN "ci" ELSE "none"
    /\ UNCHANGED <<githubClosed, retryIntent, rebuildReceipt>>

\* CI's gate passed, but the pull request changes more than its one project
\* or its lock isn't the ratified proposal.
NoticeUnmergeable ==
    /\ ~githubClosed
    /\ state = "pr_open"
    /\ gate[head] = "pass"
    /\ (scope # "one" \/ prLock # ratified)
    /\ state' = "failed"
    /\ failure' = "unmergeable"
    /\ UNCHANGED <<open, proposal, amends, base, ratified, ratifiedBase,
                   head, gate, prLock, scope, mergedBy, mergedHead, directedBy,
                   stops, rebuiltAfter>>
    /\ UNCHANGED <<draftOrigin, githubClosed, retryIntent, rebuildReceipt>>

\* Retry reopens a failed pull request, or builds a stopped build's ratified
\* proposal again with the stop limit reset.
Retry(a) ==
    /\ ~githubClosed
    /\ retryIntent = "none"
    /\ a \in Directors
    /\ state = "failed"
    /\ directedBy' = a
    /\ rebuiltAfter' = IF head = NoHead THEN "none" ELSE rebuiltAfter
    /\ failure' = "none"
    /\ IF head = NoHead
          THEN state' = "ratified" /\ stops' = 0
          ELSE state' = "pr_open" /\ UNCHANGED stops
    /\ UNCHANGED <<open, proposal, amends, base, ratified, ratifiedBase,
                   head, gate, prLock, scope, mergedBy, mergedHead>>
    /\ UNCHANGED <<draftOrigin, githubClosed, retryIntent, rebuildReceipt>>

\* Rebuild builds the ratified proposal again after the build failed its own
\* gate in the factory's run and left a draft pull request. The ratification
\* stands; the draft, its head and CI's result there are retired, so none of
\* them stands for the next build, and the stops are counted afresh.
Rebuild(a) ==
    /\ ratified \notin ModeledProposals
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

Merge ==
    /\ ~githubClosed
    /\ state = "pr_open"
    /\ gate[head] = "pass"
    /\ scope = "one"
    /\ prLock = ratified
    /\ state' = "merged"
    /\ mergedBy' = "factory"
    /\ mergedHead' = head
    /\ base' = prLock
    /\ UNCHANGED <<open, proposal, amends, ratified, ratifiedBase,
                   head, gate, prLock, scope, directedBy, stops, failure, rebuiltAfter>>
    /\ draftOrigin' = "none"
    /\ githubClosed' = FALSE
    /\ retryIntent' = "none"
    /\ rebuildReceipt' = NoRebuildReceipt

OthersMerge ==
    /\ state \in {"pr_open", "failed"}
    /\ head # NoHead
    /\ state' = "merged"
    /\ mergedBy' = "other"
    /\ mergedHead' = head
    /\ base' = prLock
    /\ failure' = "none"
    /\ UNCHANGED <<open, proposal, amends, ratified, ratifiedBase,
                   head, gate, prLock, scope, directedBy, stops, rebuiltAfter>>
    /\ draftOrigin' = "none"
    /\ githubClosed' = FALSE
    /\ retryIntent' = "none"
    /\ rebuildReceipt' = NoRebuildReceipt

OthersClose ==
    /\ state \in {"pr_open", "failed"}
    /\ head # NoHead
    /\ state' = "closed"
    /\ failure' = "none"
    /\ UNCHANGED <<open, proposal, amends, base, ratified, ratifiedBase,
                   head, gate, prLock, scope, mergedBy, mergedHead, directedBy,
                   stops, rebuiltAfter>>
    /\ githubClosed' = (draftOrigin # "none")
    /\ UNCHANGED <<draftOrigin, retryIntent, rebuildReceipt>>

\* The base branch's lock changes elsewhere.
BaseMoves(l) ==
    /\ l # base
    /\ base' = l
    /\ rebuiltAfter' = "none"
    /\ UNCHANGED <<state, open, proposal, amends, ratified, ratifiedBase,
                   head, gate, prLock, scope, mergedBy, mergedHead, directedBy,
                   stops, failure>>
    /\ rebuildReceipt' = NoRebuildReceipt
    /\ UNCHANGED <<draftOrigin, githubClosed, retryIntent>>

Finished == state = "merged" /\ UNCHANGED vars



\* A human's close in GitHub precedes or follows the comment's posting; the
\* watcher need not yet have reported it. No timestamp or history is stored.
GitHubClosesDraft ==
    /\ state \in {"pr_open", "failed"}
    /\ draftOrigin # "none"
    /\ ~githubClosed
    /\ githubClosed' = TRUE
    /\ UNCHANGED <<state, open, proposal, amends, base, ratified, ratifiedBase,
                   head, gate, prLock, scope, mergedBy, mergedHead, directedBy,
                   stops, failure, rebuiltAfter, draftOrigin, retryIntent,
                   rebuildReceipt>>

\* Posting and answering are separate. The command is classified against
\* GitHub's close record at posting time, never the time of OthersClose.
PostModeledRetry(a) ==
    /\ a \in Directors
    /\ draftOrigin # "none"
    /\ state \in {"pr_open", "failed", "closed"}
    /\ retryIntent \in {"none", "again"}
    /\ directedBy' = a
    /\ retryIntent' = IF githubClosed THEN "rebuild" ELSE "watch"
    /\ UNCHANGED <<state, open, proposal, amends, base, ratified, ratifiedBase,
                   head, gate, prLock, scope, mergedBy, mergedHead,
                   stops, failure, rebuiltAfter, draftOrigin, githubClosed,
                   rebuildReceipt>>

AnswerModeledWatch ==
    /\ retryIntent = "watch"
    /\ draftOrigin # "none"
    /\ state' = IF githubClosed THEN "closed" ELSE "pr_open"
    /\ retryIntent' = IF githubClosed THEN "again" ELSE "none"
    /\ failure' = "none"
    /\ UNCHANGED <<open, proposal, amends, base, ratified, ratifiedBase,
                   head, gate, prLock, scope, mergedBy, mergedHead, directedBy,
                   stops, rebuiltAfter, draftOrigin, githubClosed,
                   rebuildReceipt>>

\* Capture actual pre-transition facts, including the old proposal and
\* ratification; this helper conveys no authority and performs no transition.
ClosedRebuildEvidence ==
    [eligible |-> draftOrigin # "none" /\ ratified \in ModeledProposals,
     closed |-> githubClosed, intent |-> retryIntent,
     merged |-> state = "merged" \/ mergedBy # "nobody",
     proposal |-> proposal, ratification |-> ratified, basis |-> ratifiedBase]

RebuildClosedDraft ==
    /\ directedBy \in Directors
    /\ retryIntent = "rebuild"
    /\ draftOrigin # "none"
    /\ githubClosed
    /\ state \in {"pr_open", "failed", "closed"}
    /\ ratified \in ModeledProposals
    /\ ratified = proposal
    /\ mergedBy = "nobody"
    /\ state' = "ratified"
    /\ failure' = "none"
    /\ stops' = 0
    /\ rebuiltAfter' = IF draftOrigin = "ci" THEN "closed-ci" ELSE "closed-gate"
    /\ rebuildReceipt' = ClosedRebuildEvidence
    /\ draftOrigin' = "none"
    /\ githubClosed' = FALSE
    /\ retryIntent' = "none"
    /\ ResetPR
    /\ UNCHANGED <<open, proposal, amends, base, ratified, ratifiedBase, directedBy>>

Wait == UNCHANGED vars

OrdinaryNext ==
    \/ \E a \in Actors :
        \/ \E d \in Drafts : Solve(a, d) \/ Revise(a, d)
        \/ Retry(a)
        \/ Rebuild(a)
        \/ PostModeledRetry(a)
        \/ \E q \in Questions, d \in Drafts : Choose(a, q, d)
        \/ \E p \in Proposals : Ratify(a, p)
    \/ \E h \in Heads : Build(h) \/ BuildFailsGate(h)
    \/ StopBuild
    \/ RefuseBuild
    \/ \E h \in Heads, l \in Locks, s \in {"one", "many"} : Push(h, l, s)
    \/ \E r \in {"pass", "fail"} : CIGate(r)
    \/ NoticeFail
    \/ NoticeUnmergeable
    \/ Merge
    \/ OthersClose
    \/ GitHubClosesDraft
    \/ AnswerModeledWatch \/ RebuildClosedDraft
    \/ \E l \in Locks : BaseMoves(l)
    \/ Finished


OrdinaryStep == OrdinaryNext \/ OthersMerge

Next ==
    \/ OrdinaryStep
    \/ Wait

ObeyAnyone ==
    /\ UNCHANGED <<draftOrigin, githubClosed, retryIntent, rebuildReceipt>>
    /\ (
        \E a \in Actors \ Directors :
            /\ state \in {"none", "stuck", "unsupported", "closed"}
            /\ state' = "stuck"
            /\ directedBy' = a
            /\ UNCHANGED <<open, proposal, amends, base, ratified, ratifiedBase,
                           head, gate, prLock, scope, mergedBy, mergedHead,
                           stops, failure, rebuiltAfter>>
        )

RatifyEarlier ==
    /\ UNCHANGED <<draftOrigin, githubClosed, retryIntent, rebuildReceipt>>
    /\ (
        \E a \in Directors, p \in Proposals \ {proposal} :
            /\ state = "proposed"
            /\ base = amends
            /\ state' = "ratified"
            /\ ratified' = p
            /\ ratifiedBase' = base
            /\ directedBy' = a
            /\ UNCHANGED <<open, proposal, amends, base,
                           head, gate, prLock, scope, mergedBy, mergedHead,
                           stops, failure, rebuiltAfter>>
        )

RatifyOverMovedLock ==
    /\ UNCHANGED <<draftOrigin, githubClosed, retryIntent, rebuildReceipt>>
    /\ (
        \E a \in Directors :
            /\ state = "proposed"
            /\ base # amends
            /\ state' = "ratified"
            /\ ratified' = proposal
            /\ ratifiedBase' = base
            /\ directedBy' = a
            /\ UNCHANGED <<open, proposal, amends, base,
                           head, gate, prLock, scope, mergedBy, mergedHead,
                           stops, failure, rebuiltAfter>>
        )

MergeOnAnyPass ==
    /\ UNCHANGED <<draftOrigin, githubClosed, retryIntent, rebuildReceipt>>
    /\ (
        \E h \in Heads :
            /\ state = "pr_open"
            /\ h # head
            /\ gate[h] = "pass"
            /\ scope = "one"
            /\ prLock = ratified
            /\ state' = "merged"
            /\ mergedBy' = "factory"
            /\ mergedHead' = h
            /\ base' = prLock
            /\ UNCHANGED <<open, proposal, amends, ratified, ratifiedBase,
                           head, gate, prLock, scope, directedBy, stops, failure, rebuiltAfter>>
        )

MergeIgnoringLock ==
    /\ UNCHANGED <<draftOrigin, githubClosed, retryIntent, rebuildReceipt>>
    /\ (
        /\ state = "pr_open"
        /\ prLock # ratified
        /\ gate[head] = "pass"
        /\ scope = "one"
        /\ state' = "merged"
        /\ mergedBy' = "factory"
        /\ mergedHead' = head
        /\ base' = prLock
        /\ UNCHANGED <<open, proposal, amends, ratified, ratifiedBase,
                       head, gate, prLock, scope, directedBy, stops, failure, rebuiltAfter>>
        )

StartPastLimit ==
    /\ UNCHANGED <<draftOrigin, githubClosed, retryIntent, rebuildReceipt>>
    /\ (
        /\ state = "ratified"
        /\ stops = MaxStops
        /\ state' = "failed"
        /\ stops' = stops + 1
        /\ failure' = "stopped"
        /\ UNCHANGED <<open, proposal, amends, base, ratified, ratifiedBase,
                       head, gate, prLock, scope, mergedBy, mergedHead, directedBy, rebuiltAfter>>
        )

MergeFailedBuild ==
    /\ UNCHANGED <<draftOrigin, githubClosed, retryIntent, rebuildReceipt>>
    /\ (
        /\ state = "failed"
        /\ head # NoHead
        /\ gate[head] # "pass"
        /\ state' = "merged"
        /\ mergedBy' = "factory"
        /\ mergedHead' = head
        /\ base' = prLock
        /\ UNCHANGED <<open, proposal, amends, ratified, ratifiedBase,
                       head, gate, prLock, scope, directedBy, stops, failure, rebuiltAfter>>
        )

RebuildKeepsDraft ==
    /\ UNCHANGED <<draftOrigin, githubClosed, retryIntent, rebuildReceipt>>
    /\ (
        \E a \in Directors :
            /\ state = "failed"
            /\ failure = "gate"
            /\ head # NoHead
            /\ state' = "ratified"
            /\ directedBy' = a
            /\ failure' = "none"
            /\ stops' = 0
            /\ rebuiltAfter' = failure
            /\ UNCHANGED <<open, proposal, amends, base, ratified, ratifiedBase,
                           head, gate, prLock, scope, mergedBy, mergedHead>>
        )

RebuildAfterCI ==
    /\ ~githubClosed
    /\ UNCHANGED <<draftOrigin, githubClosed, retryIntent, rebuildReceipt>>
    /\ (
        \E a \in Directors :
            /\ state = "failed"
            /\ failure = "ci"
            /\ head # NoHead
            /\ state' = "ratified"
            /\ directedBy' = a
            /\ failure' = "none"
            /\ stops' = 0
            /\ rebuiltAfter' = failure
            /\ ResetPR
            /\ UNCHANGED <<open, proposal, amends, base, ratified, ratifiedBase>>
        )


\* These deliberately wrong transitions record the real before-state so the
\* ratified statements reject the missing guard, not a fabricated audit.
UnauthorizedModeledRetry(a) ==
    /\ a \in Actors \ Directors
    /\ draftOrigin # "none"
    /\ retryIntent = "none"
    /\ directedBy' = a
    /\ retryIntent' = IF githubClosed THEN "rebuild" ELSE "watch"
    /\ UNCHANGED <<state, open, proposal, amends, base, ratified, ratifiedBase,
                   head, gate, prLock, scope, mergedBy, mergedHead,
                   stops, failure, rebuiltAfter, draftOrigin, githubClosed,
                   rebuildReceipt>>

RetryWithoutWriteAccess == \E a \in Actors \ Directors : UnauthorizedModeledRetry(a)

\* Effect shared only by counterexamples, never by an authorized action.
BadClosedRebuildEffect ==
    /\ state' = "ratified"
    /\ failure' = "none"
    /\ stops' = 0
    /\ rebuiltAfter' = "closed-gate"
    /\ rebuildReceipt' = ClosedRebuildEvidence
    /\ draftOrigin' = "none"
    /\ githubClosed' = FALSE
    /\ retryIntent' = "none"
    /\ ResetPR
    /\ UNCHANGED <<open, proposal, amends, base, ratified, ratifiedBase, directedBy>>

RebuildWithoutEligibleClose ==
    /\ state \in {"pr_open", "failed", "closed"}
    /\ head # NoHead
    /\ ratified \in ModeledProposals
    /\ draftOrigin = "none" \/ ~githubClosed
    /\ BadClosedRebuildEffect

CloseAloneRebuilds ==
    /\ state = "closed"
    /\ draftOrigin # "none"
    /\ githubClosed
    /\ retryIntent = "none"
    /\ BadClosedRebuildEffect

PrecloseRetryRebuilds ==
    /\ draftOrigin # "none"
    /\ githubClosed
    /\ retryIntent \in {"watch", "again"}
    /\ BadClosedRebuildEffect

RebuildMergedWork ==
    /\ state = "merged"
    /\ ratified \in ModeledProposals
    /\ BadClosedRebuildEffect

ClosedRebuildKeepsEvidence ==
    /\ retryIntent = "rebuild"
    /\ draftOrigin # "none"
    /\ githubClosed
    /\ state' = "ratified"
    /\ failure' = "none"
    /\ stops' = 0
    /\ rebuiltAfter' = "closed-gate"
    /\ rebuildReceipt' = ClosedRebuildEvidence
    /\ draftOrigin' = "none"
    /\ githubClosed' = FALSE
    /\ retryIntent' = "none"
    /\ UNCHANGED <<open, proposal, amends, base, ratified, ratifiedBase,
                   head, gate, prLock, scope, mergedBy, mergedHead, directedBy>>

ClosedRebuildChangesProposal(p) ==
    /\ p \in Proposals \ {proposal}
    /\ retryIntent = "rebuild"
    /\ draftOrigin # "none"
    /\ githubClosed
    /\ state' = "ratified"
    /\ failure' = "none"
    /\ stops' = 0
    /\ rebuiltAfter' = "closed-gate"
    /\ rebuildReceipt' = ClosedRebuildEvidence
    /\ draftOrigin' = "none"
    /\ githubClosed' = FALSE
    /\ retryIntent' = "none"
    /\ proposal' = p
    /\ ratified' = p
    /\ ResetPR
    /\ UNCHANGED <<open, amends, base, ratifiedBase, directedBy>>

RebuildDifferentStatements == \E p \in Proposals : ClosedRebuildChangesProposal(p)

RetrySurvivesNewDraft ==
    /\ state = "closed"
    /\ retryIntent = "rebuild"
    /\ state' = "proposed"
    /\ ratified' = NoP
    /\ ratifiedBase' = NoP
    /\ failure' = "none"
    /\ rebuiltAfter' = "none"
    /\ draftOrigin' = "none"
    /\ githubClosed' = FALSE
    /\ rebuildReceipt' = NoRebuildReceipt
    /\ ResetPR
    /\ UNCHANGED <<open, proposal, amends, base, directedBy, stops, retryIntent>>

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

Spec == Init /\ [][Next]_vars

====
