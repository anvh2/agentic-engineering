// The repository the Owner last inspected in Workspace, shared with the
// global status bar. Only values the backend reported are kept: a branch is
// shown only after Git status was actually read for this checkout.
export interface WorkspaceContext {
 project:string;
 repo:string;
 repoName:string;
 path:string;
 /** Empty for the repository root; otherwise the agent checkout label. */
 checkout:string;
 branch:string;
 detached:boolean;
 head:string;
 changes:number;
 inspectedAt:string;
 error:string;
}

let current:WorkspaceContext|null=null;
const listeners=new Set<()=>void>();

export const workspaceContext=()=>current;
export function setWorkspaceContext(next:WorkspaceContext|null){
 if(JSON.stringify(next)===JSON.stringify(current))return;
 current=next;
 listeners.forEach(listener=>listener());
}
export function subscribeWorkspaceContext(listener:()=>void){listeners.add(listener);return()=>{listeners.delete(listener)}}
