export interface ExecutionRef {phase:string;attempt:number;active:boolean}
export interface TurnRef {state:string;attempt:number}

const capital=(text:string)=>text.charAt(0).toUpperCase()+text.slice(1);
const outcomes:Record<string,string>={
 ACCEPTED:"accepted",IN_REVIEW:"ready for review",FAILED:"failed",STOPPED:"stopped",INTERRUPTED:"interrupted by restart",QUARANTINED:"set aside: record unreadable",
};

export function turnLabel(execution:ExecutionRef,turn:TurnRef):string{
 const state=String(turn.state||"").toUpperCase();
 if(state==="INTERRUPTED"&&turn.attempt===execution.attempt&&String(execution.phase).toUpperCase()==="STOPPED")return "Stopped";
 return capital(state.toLowerCase().replace(/_/g," "));
}

export function activityStatus(execution:ExecutionRef,turn:TurnRef):string{
 const label=turnLabel(execution,turn);
 if(turn.attempt>0&&turn.attempt<execution.attempt)return `${label} · earlier attempt ${turn.attempt}`;
 const outcome=outcomes[String(execution.phase).toUpperCase()];
 if(execution.active||!outcome||turn.attempt!==execution.attempt)return label;
 return `${label} · attempt ${turn.attempt} ${outcome}`;
}
