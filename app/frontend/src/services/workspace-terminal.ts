import {dbId} from "./views";

export interface TerminalTarget {project:string;repo:string;issue:string;attempt:number;path:string}
export interface TerminalOutput {data:string;truncated:boolean;ended:boolean;exit_code:number}
interface TerminalBridge {
 StartWorkspaceTerminal(project:number,repo:number,issue:number,attempt:number,cols:number,rows:number):Promise<string>;
 ReadWorkspaceTerminal(id:string):Promise<TerminalOutput>;
 WriteWorkspaceTerminal(id:string,input:string):Promise<void>;
 ResizeWorkspaceTerminal(id:string,cols:number,rows:number):Promise<void>;
 StopWorkspaceTerminal(id:string):Promise<void>;
}
const bridge=()=> (window as unknown as {go?:{cmd?:{IssueRuntime?:Partial<TerminalBridge>}}}).go?.cmd?.IssueRuntime;
export async function startWorkspaceTerminal(target:TerminalTarget,cols:number,rows:number){
 const b=bridge();
 if(!b?.StartWorkspaceTerminal||!b.ReadWorkspaceTerminal||!b.WriteWorkspaceTerminal||!b.ResizeWorkspaceTerminal||!b.StopWorkspaceTerminal)throw Error("Integrated terminal requires the updated desktop build.");
 const id=await b.StartWorkspaceTerminal(dbId(target.project),dbId(target.repo),dbId(target.issue),target.attempt,cols,rows);
 if(typeof id!=="string"||!id)throw Error("Terminal session unavailable.");
 return id;
}
export async function readWorkspaceTerminal(id:string):Promise<TerminalOutput>{
 const result=await bridge()?.ReadWorkspaceTerminal?.(id);
 if(!result||typeof result.data!=="string")throw Error("Terminal output unavailable.");
 return result;
}
export async function writeWorkspaceTerminal(id:string,input:string){await bridge()?.WriteWorkspaceTerminal?.(id,input)}
export async function resizeWorkspaceTerminal(id:string,cols:number,rows:number){await bridge()?.ResizeWorkspaceTerminal?.(id,cols,rows)}
export async function stopWorkspaceTerminal(id:string){await bridge()?.StopWorkspaceTerminal?.(id)}
