import {dbId} from "./views";

export interface WorkspaceEntry {name:string;path:string;directory:boolean;size:number}
export interface WorkspaceDirectory {path:string;entries:WorkspaceEntry[];truncated:boolean}
export interface WorkspaceFile {path:string;content:string;size:number}
interface WorkspaceBridge {
 IndexWorkspaceFiles(project:number,repository:number):Promise<WorkspaceFileIndex>;
 ListWorkspaceFiles(project:number,repository:number,path:string):Promise<WorkspaceDirectory>;
 ReadWorkspaceFile(project:number,repository:number,path:string):Promise<WorkspaceFile>;
}
// Backend methods are exported by the desktop IssueRuntime binding. Older
// native builds intentionally have no filesystem fallback.
const bridge=()=> (window as unknown as {go?:{cmd?:{IssueRuntime?:Partial<WorkspaceBridge>}}}).go?.cmd?.IssueRuntime;
export const workspaceBrowserAvailable=()=>typeof bridge()?.ListWorkspaceFiles==="function"&&typeof bridge()?.ReadWorkspaceFile==="function";
export async function listWorkspaceFiles(project:string,repo:string,path:string):Promise<WorkspaceDirectory>{
 const b=bridge();
 if(!b?.ListWorkspaceFiles)throw Error("File browsing requires the updated desktop build.");
 const result=await b.ListWorkspaceFiles(dbId(project),dbId(repo),path);
 if(!result||result.path!==path||!Array.isArray(result.entries))throw Error("Directory response unavailable.");
 return result;
}
export async function readWorkspaceFile(project:string,repo:string,path:string):Promise<WorkspaceFile>{
 const b=bridge();
 if(!b?.ReadWorkspaceFile)throw Error("File browsing requires the updated desktop build.");
 const result=await b.ReadWorkspaceFile(dbId(project),dbId(repo),path);
 if(!result||result.path!==path||typeof result.content!=="string")throw Error("File preview unavailable.");
 return result;
}

export interface WorkspaceFileIndex {paths:string[];truncated:boolean}
export async function indexWorkspaceFiles(project:string,repo:string):Promise<WorkspaceFileIndex>{
 const b=bridge();
 if(!b?.IndexWorkspaceFiles)throw Error("File search requires the updated desktop build.");
 const result=await b.IndexWorkspaceFiles(dbId(project),dbId(repo));
 if(!result||!Array.isArray(result.paths))throw Error("File index unavailable.");
 return result;
}
