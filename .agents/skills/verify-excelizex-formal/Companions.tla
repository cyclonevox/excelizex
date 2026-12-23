--------------------------- MODULE Companions ---------------------------
EXTENDS Naturals
\* One Apply with the workbook lock held. No external edits or I/O failures.
Kinds == {"opts", "tree"}
Owners == {"absent", "ours", "untagged", "foreign", "wrongKind"}
Users == Owners \ {"absent", "ours"}

VARIABLES original, needed, live, phase, targetWritten
vars == <<original, needed, live, phase, targetWritten>>

Init ==
    /\ original \in [Kinds -> Owners]
    /\ needed \in SUBSET Kinds
    /\ live = original
    /\ phase = "planOpts"
    /\ targetWritten = FALSE

\* buildPlan calls planCompanion twice before ensureSheet or resetForApply.
Plan(k, stage, next) ==
    /\ phase = stage
    /\ phase' = IF k \in needed /\ live[k] \in Users THEN "reject" ELSE next
    /\ UNCHANGED <<original, needed, live, targetWritten>>

Reset ==
    /\ phase = "reset"
    /\ targetWritten' = TRUE
    /\ phase' = "writeOpts"
    /\ UNCHANGED <<original, needed, live>>

\* reconcileCompanion clears or creates a required sheet and retires unused ones.
Reconcile(k, stage, next) ==
    /\ phase = stage
    /\ live' = [live EXCEPT ![k] =
        IF k \in needed THEN "ours"
        ELSE IF live[k] = "ours" THEN "absent" ELSE live[k]]
    /\ phase' = next
    /\ UNCHANGED <<original, needed, targetWritten>>

PlanOpts == Plan("opts", "planOpts", "planTree")
PlanTree == Plan("tree", "planTree", "reset")
WriteOpts == Reconcile("opts", "writeOpts", "writeTree")
WriteTree == Reconcile("tree", "writeTree", "done")
Done == phase \in {"reject","done"} /\ UNCHANGED vars
Next == PlanOpts \/ PlanTree \/ Reset \/ WriteOpts \/ WriteTree \/ Done

Conflict == \E k \in needed : original[k] \in Users
UserSheetsIntact == \A k \in Kinds : original[k] \in Users => live[k] = original[k]
ConflictBeforeMutation == Conflict => (~targetWritten /\ live = original)
RightOutcome ==
    /\ (phase = "reject" => Conflict)
    /\ (phase = "done" =>
          /\ ~Conflict /\ targetWritten
          /\ \A k \in Kinds : (live[k] = "ours") = (k \in needed))
=========================================================================
