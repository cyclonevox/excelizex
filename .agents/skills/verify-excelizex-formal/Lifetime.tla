----------------------------- MODULE Lifetime -----------------------------
EXTENDS FiniteSets, Naturals
\* The two calls to Close share the very same workbook as all four users.
Closers == {"close1","close2"}
Calls == {"getRowsLocked","Save","Apply","WriteErrors"} \cup Closers
VARIABLES pc, owner, closed, nilHandle
vars == <<pc, owner, closed, nilHandle>>

Init ==
    /\ pc = [i \in Calls |-> "ready"]
    /\ owner = "none"
    /\ closed = FALSE
    /\ nilHandle = FALSE

Acquire(i) ==
    /\ pc[i] = "ready" /\ owner = "none"
    /\ owner' = i
    /\ pc' = [pc EXCEPT ![i] = "check"]
    /\ UNCHANGED <<closed, nilHandle>>

\* Checking wb.f and using the underlying handle are separate steps.
Guard(i) ==
    /\ pc[i] = "check"
    /\ pc' = [pc EXCEPT ![i] = IF nilHandle THEN "return" ELSE "using"]
    /\ UNCHANGED <<owner, closed, nilHandle>>

UseFile(i) ==
    /\ pc[i] = "using" /\ i \notin Closers
    /\ pc' = [pc EXCEPT ![i] = "return"]
    /\ UNCHANGED <<owner, closed, nilHandle>>

CloseFile(i) ==
    /\ pc[i] = "using" /\ i \in Closers
    /\ closed' = TRUE
    /\ pc' = [pc EXCEPT ![i] = "clear"]
    /\ UNCHANGED <<owner, nilHandle>>

ClearHandle(i) ==
    /\ pc[i] = "clear"
    /\ nilHandle' = TRUE
    /\ pc' = [pc EXCEPT ![i] = "return"]
    /\ UNCHANGED <<owner, closed>>

Release(i) ==
    /\ pc[i] = "return"
    /\ owner' = "none"
    /\ pc' = [pc EXCEPT ![i] = "done"]
    /\ UNCHANGED <<closed, nilHandle>>

Done == (\A i \in Calls : pc[i] = "done") /\ UNCHANGED vars
Next ==
    \/ \E i \in Calls : Acquire(i)
    \/ \E i \in Calls : Guard(i)
    \/ \E i \in Calls : UseFile(i)
    \/ \E i \in Closers : CloseFile(i)
    \/ \E i \in Closers : ClearHandle(i)
    \/ \E i \in Calls : Release(i)
    \/ Done

Inside == {i \in Calls : pc[i] \notin {"ready","done"}}
Exclusive == Cardinality(Inside) <= 1 /\ (\A i \in Inside : owner = i)
NoUseAfterClose == closed => (\A i \in Calls : pc[i] # "using")
HandleState == (owner = "none" => nilHandle = closed)
AllClosed == (\A i \in Calls : pc[i] = "done") => (closed /\ nilHandle)
===========================================================================
