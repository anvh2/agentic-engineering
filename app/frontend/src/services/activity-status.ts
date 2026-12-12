// One vocabulary for a turn and the attempt it belongs to (D-08, D-13).
// A turn's own state says how that native turn ended; the attempt's outcome
// says what came of the work. Both are shown, so a succeeded turn of a failed
// attempt never reads as success.
export interface ExecutionRef {phase:string;attempt:number;active:boolean}
export interface TurnRef {state:string;attempt:number}

const capital=(text:string)=>text.charAt(0).toUpperCase()+text.slice(1);
const outcomes:Record<string,string>={
 ACCEPTED:"accepted",IN_REVIEW:"ready for review",FAILED:"failed",STOPPED:"stopped",INTERRUPTED:"interrupted by restart",QUARANTINED:"set aside: record unreadable",
};

/** How one turn ended, in the execution's words: a turn cut short by Stop reads "Stopped". */
export function turnLabel(execution:ExecutionRef,turn:TurnRef):string{
 const state=String(turn.state||"").toUpperCase();
 if(state==="INTERRUPTED"&&turn.attempt===execution.attempt&&String(execution.phase).toUpperCase()==="STOPPED")return "Stopped";
 return capital(state.toLowerCase().replace(/_/g," "));
}

/** A turn's state with the outcome of its attempt, for activity lists. */
export function activityStatus(execution:ExecutionRef,turn:TurnRef):string{
 const label=turnLabel(execution,turn);
 if(turn.attempt>0&&turn.attempt<execution.attempt)return `${label} · earlier attempt ${turn.attempt}`;
 const outcome=outcomes[String(execution.phase).toUpperCase()];
 if(execution.active||!outcome||turn.attempt!==execution.attempt)return label;
 return `${label} · attempt ${turn.attempt} ${outcome}`;
}
