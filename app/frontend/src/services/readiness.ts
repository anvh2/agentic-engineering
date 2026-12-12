// First-run readiness from the status data the app already has: whether each
// harness is installed, signed in and ready to run, and what to do when it is not.
// Pure, so the Overview and its test share it. It never starts a harness.
import type { AgentStatus } from "./agent-connection";

export interface HarnessReadiness {
 name:string;
 ready:boolean;
 /** Short state shown beside the harness name. */
 headline:string;
 /** What to do next; empty when the harness is ready or still being checked. */
 guidance:string;
 /** The Terminal command that fixes it, when there is one. */
 command?:string;
 /** Whether checking again can change the answer. */
 canRecheck:boolean;
}

/** The native CLI's own commands (`claude auth --help`, `codex login --help`). */
const login:Record<string,{product:string;signIn:string;status:string}>={
 Claude:{product:"Claude Code",signIn:"claude auth login",status:"claude auth status"},
 Codex:{product:"Codex CLI",signIn:"codex login",status:"codex login status"},
};

export function harnessReadiness(status:Pick<AgentStatus,"name"|"state"|"authentication"|"diagnostic"|"runtime">):HarnessReadiness{
 const {name}=status;
 const native=login[name]??{product:name,signIn:"",status:""};
 const base={name,ready:false,canRecheck:true};
 switch(status.state){
  case "Checking":case "Not checked":
   return {...base,headline:"Checking…",guidance:"",canRecheck:false};
  case "Unavailable":
   return {...base,headline:"Not checked",guidance:"Open the desktop app to check "+native.product+".",canRecheck:false};
  case "Not installed":
   return {...base,headline:"Not found",guidance:native.product+" was not found. Install it, or set its path under Team, then check again."};
  case "Login required":
   return {...base,headline:"Sign-in needed",guidance:"Sign in with the "+native.product+" command in Terminal, then check again.",command:native.signIn};
  case "Detected":
   return {...base,headline:"Sign-in not verified",guidance:"Confirm you are signed in with this command in Terminal, then check again. Sign in with "+native.signIn+" if you are not.",command:native.status};
  case "Connected":break;
  default:
   return {...base,headline:status.state||"Not ready",guidance:status.diagnostic||"Check again."};
 }
 if(status.authentication!=="Authenticated")
  return {...base,headline:"Sign-in not verified",guidance:"Confirm you are signed in with this command in Terminal, then check again.",command:native.status};
 const runtime=status.runtime;
 if(runtime&&!runtime.ready)
  return {...base,headline:"Adapter not ready",guidance:"Install or repair the adapter under Team, then check again."};
 return {...base,ready:true,headline:"Ready",guidance:"",canRecheck:true};
}

/** Suggested per-issue budget for a first run; a recommendation only, never applied by itself. */
export const SUGGESTED_BUDGET_USD=10;

export interface BudgetGuidance {
 /** True when a budget is already set; nothing is suggested then. */
 configured:boolean;
 text:string;
}

export function budgetGuidance(budgetCents:number,enforcement:string):BudgetGuidance{
 if(budgetCents>0){
  const dollars=(budgetCents/100).toFixed(2);
  return {configured:true,text:"A budget of $"+dollars+" per issue is set ("+(enforcement==="HARD"?"stop before the next turn":"warn only")+")."};
 }
 return {configured:false,text:"No cost budget is set. A suggestion: $"+SUGGESTED_BUDGET_USD+" per issue with Stop before the next turn. "+
  "Stopping happens between turns; a turn that is already running is not interrupted. Nothing changes until you save it in Settings."};
}
