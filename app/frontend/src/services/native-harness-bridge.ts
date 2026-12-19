import { NativeHarnessSettings, SaveClaudeIsolation, SaveLaunchPolicy } from "../wailsjs/go/cmd/IssueRuntime";
import { nativeRuntime } from "./issue-runtime";
import { draftFrom, leversFor, type HarnessView, type IsolationDraft } from "./native-harness";

// Settings page state: the views the backend resolved, the Owner's unsaved
// choice and the outcome of the last save.
export const nativeHarness:{
 views:{CLAUDE?:HarnessView;CODEX?:HarnessView}|null;
 draft:IsolationDraft;
 status:string;
 error:string;
 loading:boolean;
}={views:null,draft:{mode:"OPTIMIZED",levers:[]},status:"",error:"",loading:false};

/** Reads the effective launch of both harnesses from the backend. */
export async function loadNativeHarness(force=false):Promise<boolean>{
 if(!nativeRuntime()||nativeHarness.loading||(nativeHarness.views&&!force))return false;
 nativeHarness.loading=true;
 try{
  const [claude,codex]=await Promise.all([NativeHarnessSettings("CLAUDE"),NativeHarnessSettings("CODEX")]);
  nativeHarness.views={CLAUDE:claude as unknown as HarnessView,CODEX:codex as unknown as HarnessView};
  nativeHarness.draft=draftFrom(nativeHarness.views.CLAUDE);
  nativeHarness.error="";
 }catch(error){
  nativeHarness.error="Could not read the native harness settings. "+String(error);
 }finally{
  nativeHarness.loading=false;
 }
 return true;
}

export function chooseIsolationMode(mode:string):void{
 const view=nativeHarness.views?.CLAUDE;
 // Switching to Custom starts from what is applied now, so nothing is lost silently.
 const from=view?leversFor(nativeHarness.draft.mode,view.levers,nativeHarness.draft.levers):[];
 nativeHarness.draft={mode,levers:mode==="CUSTOM"?from:[]};
 nativeHarness.status="";
}

export function toggleIsolationLever(id:string,on:boolean):void{
 const rest=nativeHarness.draft.levers.filter(lever=>lever!==id);
 nativeHarness.draft={mode:"CUSTOM",levers:on?[...rest,id]:rest};
 nativeHarness.status="";
}

export function resetIsolationDraft():void{
 nativeHarness.draft=draftFrom(nativeHarness.views?.CLAUDE);
 nativeHarness.status="";
 nativeHarness.error="";
}

/** Saves the two launch policies, then reads the effective state again. */
export async function saveLaunchPolicy(change:{requireExclusions?:boolean;inlineChatKnowledge?:boolean}):Promise<void>{
 nativeHarness.error="";
 const current=nativeHarness.views?.CLAUDE;
 const next={requireExclusions:change.requireExclusions??current?.requireExclusions===true,inlineChatKnowledge:change.inlineChatKnowledge??current?.inlineChatKnowledge===true};
 try{
  await SaveLaunchPolicy(next.requireExclusions,next.inlineChatKnowledge);
  await loadNativeHarness(true);
  nativeHarness.status="Saved. Applies to turns and chat sessions started from now on.";
 }catch(error){
  nativeHarness.error="Not saved. "+String(error);
 }
}

/** Saves the choice, then reads the effective launch again from the backend. */
export async function saveIsolation():Promise<void>{
 nativeHarness.error="";
 try{
  await SaveClaudeIsolation(nativeHarness.draft.mode,nativeHarness.draft.mode==="CUSTOM"?nativeHarness.draft.levers:[]);
  await loadNativeHarness(true);
  nativeHarness.status="Saved. Applies to sessions started from now on.";
 }catch(error){
  nativeHarness.error="Not saved. "+String(error);
 }
}
