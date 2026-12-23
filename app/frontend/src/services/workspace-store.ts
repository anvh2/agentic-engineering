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
 side:SideView;details:boolean;
 leftWidth:number;rightWidth:number;terminalHeight:number;
 wordWrap:boolean;diffInline:boolean;
}

export const ui:WorkspaceUI={project:"",repo:"",checkout:"",side:"Files",details:false,leftWidth:260,rightWidth:280,terminalHeight:240,wordWrap:false,diffInline:false};
const checkouts=new Map<string,CheckoutState>();
let version=0;
const listeners=new Set<()=>void>();

export function checkoutState(key:string):CheckoutState{
 let state=checkouts.get(key);
 if(!state){
  state={tabs:[],active:"",views:new Map(),expanded:new Set([""]),listings:new Map(),listingErrors:new Map(),focused:"",gitError:"",gitLoading:false};
  checkouts.set(key,state);
 }
 return state;
}
/** Call after mutating ui or a CheckoutState. */
export function changed(){version++;listeners.forEach(listener=>listener());}
export function subscribeWorkspace(listener:()=>void){listeners.add(listener);return()=>{listeners.delete(listener)}}
export function useWorkspaceStore(){return useSyncExternalStore(subscribeWorkspace,()=>version);}

export function openTab(state:CheckoutState,tab:EditorTab){
 const id=tabId(tab);
 const existing=state.tabs.findIndex(t=>tabId(t)===id);
 if(existing<0){
  const at=state.tabs.findIndex(t=>tabId(t)===state.active);
  state.tabs.splice(at<0?state.tabs.length:at+1,0,tab);
 }else state.tabs[existing]=tab;
 state.active=id;
 changed();
}
export function closeTab(state:CheckoutState,id:string){
 const index=state.tabs.findIndex(t=>tabId(t)===id);
 if(index<0)return;
 state.tabs.splice(index,1);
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
 Object.assign(ui,{project:"",repo:"",checkout:"",side:"Files",details:false,wordWrap:false,diffInline:false});
 changed();
}
