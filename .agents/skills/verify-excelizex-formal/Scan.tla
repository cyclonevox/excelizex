------------------------------- MODULE Scan -------------------------------
EXTENDS Naturals, FiniteSets
CONSTANT MaxRows
\* Non-empty jobs after the header check. Limit 0 selects Collect.
VARIABLES job, limit, fast, cancelled, phase, complete
vars == <<job, limit, fast, cancelled, phase, complete>>
Rows == DOMAIN job
HasErrors == \E i \in Rows : job[i] \in {"recorded","bad"}
Aborted == fast /\ (\E i \in Rows : job[i] = "bad")
Active == {i \in Rows : job[i] \in {"queued","running","recorded"}}
NextRow(i) == job[i] = "todo" /\ (\A j \in 1..(i-1) : job[j] # "todo")

Init ==
    /\ job \in UNION {[1..n -> {"todo"}] : n \in 0..MaxRows}
    /\ limit \in 0..2
    /\ fast \in BOOLEAN
    /\ cancelled = FALSE
    /\ phase = "scan"
    /\ complete = FALSE

\* Cancel is observed up to the final parent ctx.Err() sample. Later cancellation
\* cannot affect the returned result. Already running jobs can still finish.
Cancel ==
    /\ phase \in {"scan","check"} /\ ~cancelled
    /\ cancelled' = TRUE
    /\ UNCHANGED <<job, limit, fast, phase, complete>>

Dispatch(i) ==
    /\ phase = "scan" /\ limit > 0 /\ NextRow(i)
    /\ Cardinality(Active) < limit
    /\ job' = [job EXCEPT ![i] = "queued"]
    /\ UNCHANGED <<limit, fast, cancelled, phase, complete>>

Start(i) ==
    /\ phase = "scan" /\ job[i] = "queued"
    /\ job' = [job EXCEPT ![i] = IF cancelled \/ Aborted THEN "skip" ELSE "running"]
    /\ UNCHANGED <<limit, fast, cancelled, phase, complete>>

CollectNext(i) ==
    /\ phase = "scan" /\ limit = 0 /\ NextRow(i) /\ Active = {}
    /\ phase' = IF cancelled THEN "result" ELSE "scan"
    /\ job' = IF cancelled THEN job ELSE [job EXCEPT ![i] = "running"]
    /\ UNCHANGED <<limit, fast, cancelled, complete>>

Finish(i, outcome) ==
    /\ phase = "scan" /\ job[i] = "running"
    /\ job' = [job EXCEPT ![i] = outcome]
    /\ UNCHANGED <<limit, fast, cancelled, phase, complete>>

\* addError happens before the worker returns an error to errgroup.
ReturnError(i) ==
    /\ phase = "scan" /\ job[i] = "recorded"
    /\ job' = [job EXCEPT ![i] = "bad"]
    /\ phase' = IF limit = 0 /\ fast THEN "result" ELSE "scan"
    /\ UNCHANGED <<limit, fast, cancelled, complete>>

Wait ==
    /\ phase = "scan" /\ (\A i \in Rows : job[i] \in {"ok","bad","skip"})
    /\ phase' = IF Aborted \/ (\E i \in Rows : job[i] = "skip") THEN "result" ELSE "check"
    /\ UNCHANGED <<job, limit, fast, cancelled, complete>>

CheckParent ==
    /\ phase = "check"
    /\ complete' = ~cancelled
    /\ phase' = "result"
    /\ UNCHANGED <<job, limit, fast, cancelled>>

WriteErrors ==
    /\ phase = "result"
    /\ phase' = IF ~HasErrors THEN "noop" ELSE IF complete THEN "written" ELSE "refused"
    /\ UNCHANGED <<job, limit, fast, cancelled, complete>>

Done == phase \in {"noop","refused","written"} /\ UNCHANGED vars
Next ==
    \/ Cancel
    \/ \E i \in Rows : Dispatch(i)
    \/ \E i \in Rows : Start(i)
    \/ \E i \in Rows : CollectNext(i)
    \/ \E i \in Rows : Finish(i, "ok")
    \/ \E i \in Rows : Finish(i, "recorded")
    \/ \E i \in Rows : ReturnError(i)
    \/ Wait \/ CheckParent \/ WriteErrors \/ Done

Normal == ~cancelled /\ (~fast \/ ~HasErrors) /\ (\A i \in Rows : job[i] \in {"ok","bad"})
Completion == complete = (Normal /\ phase \notin {"scan","check"})
NoPartialRewrite == phase = "written" => (Normal /\ complete /\ HasErrors)
RightDecision ==
    /\ (phase = "noop" => ~HasErrors)
    /\ (phase = "refused" => HasErrors /\ ~Normal)
===========================================================================
