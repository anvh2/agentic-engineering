import {useSyncExternalStore} from "react";
import type {WorkspaceDirectory,WorkspaceGitStatus} from "./workspace-browser";

// Workspace UI state that must outlive one mount. The shell re-renders pages
// with innerHTML, which unmounts the Workspace React tree; open tabs,
// expanded folders, cursor positions and panel sizes are kept here so the
// Owner returns to the same place. Nothing is persisted to browser storage.

export type EditorTab =
 | {kind:"file";path:string}
 | {kind:"diff";path:string;original:string;status:string}
 | {kind:"capture";issue:string;attempt:number;title:string};
export const tabId=(tab:EditorTab)=>tab.kind==="capture"?"capture:"+tab.issue+":"+tab.attempt:tab.kind+":"+tab.path;

/** State of one checkout (repository root or agent worktree). */
export interface CheckoutState {
 tabs:EditorTab[];
 active:string;
 /** One replaceable, unpinned file per checkout. */
 preview:string;
 /** Editor view state (cursor, selection, scroll, folding) per tab id. */
 views:Map<string,unknown>;
 expanded:Set<string>;
 listings:Map<string,WorkspaceDirectory>;
 listingErrors:Map<string,string>;
 focused:string;
 git?:WorkspaceGitStatus;
 gitError:string;
 gitLoading:boolean;
}

export type SideView="Files"|"Changes"|"Activity";
export interface WorkspaceUI {
 project:string;repo:string;
 /** "" for the repository root, else "issue:attempt" of an agent checkout. */
 checkout:string;
 side:SideView;chatOpen:boolean;
 collapsedRoots:Set<string>;expandedRoots:Set<string>;
 leftWidth:number;rightWidth:number;terminalHeight:number;
 wordWrap:boolean;diffInline:boolean;worktreesExpanded:boolean;
}

const projectUI=new Map<string,WorkspaceUI>();
export function workspaceUI(project:string):WorkspaceUI{
 let state=projectUI.get(project);
 if(!state){state={project,repo:"",checkout:"",side:"Files",chatOpen:false,collapsedRoots:new Set(),expandedRoots:new Set(),leftWidth:260,rightWidth:320,terminalHeight:240,wordWrap:false,diffInline:false,worktreesExpanded:true};projectUI.set(project,state)}
 return state;
}
const checkouts=new Map<string,CheckoutState>();
let version=0;
const listeners=new Set<()=>void>();

export function checkoutState(key:string):CheckoutState{
 let state=checkouts.get(key);
 if(!state){
  state={tabs:[],active:"",preview:"",views:new Map(),expanded:new Set([""]),listings:new Map(),listingErrors:new Map(),focused:"",gitError:"",gitLoading:false};
  checkouts.set(key,state);
 }
 return state;
}
/** Call after mutating ui or a CheckoutState. */
export function changed(){version++;listeners.forEach(listener=>listener());}
export function subscribeWorkspace(listener:()=>void){listeners.add(listener);return()=>{listeners.delete(listener)}}
export function useWorkspaceStore(){return useSyncExternalStore(subscribeWorkspace,()=>version);}

export function openTab(state:CheckoutState,tab:EditorTab,preview=false):EditorTab|undefined{
 const id=tabId(tab);
 const existing=state.tabs.findIndex(t=>tabId(t)===id);
 let replaced:EditorTab|undefined;
 if(existing>=0){
  state.tabs[existing]=tab;
  if(!preview&&state.preview===id)state.preview="";
 }else if(preview&&tab.kind==="file"){
  const at=state.tabs.findIndex(t=>tabId(t)===state.preview);
  if(at>=0){replaced=state.tabs[at];state.views.delete(tabId(replaced));state.tabs[at]=tab;}
  else state.tabs.push(tab);
  state.preview=id;
 }else{
  const at=state.tabs.findIndex(t=>tabId(t)===state.active);
  state.tabs.splice(at<0?state.tabs.length:at+1,0,tab);
 }
 state.active=id;
 changed();
 return replaced;
}
export function pinTab(state:CheckoutState,id:string){
 if(state.preview===id){state.preview="";changed();}
}
export function closeTab(state:CheckoutState,id:string){
 const index=state.tabs.findIndex(t=>tabId(t)===id);
 if(index<0)return;
 state.tabs.splice(index,1);
 if(state.preview===id)state.preview="";
 state.views.delete(id);
 if(state.active===id)state.active=state.tabs.length?tabId(state.tabs[Math.min(index,state.tabs.length-1)]):"";
 changed();
}
/** Expands every ancestor folder of path so the explorer shows it. */
export function reveal(state:CheckoutState,path:string){
 const parts=path.split("/");
 for(let i=1;i<parts.length;i++)state.expanded.add(parts.slice(0,i).join("/"));
 state.focused=path;
 changed();
}
/** Test hook: forget all Workspace state. */
export function resetWorkspaceStore(){
 checkouts.clear();
 projectUI.clear();
 changed();
}
