import {dbId} from "./views";

export interface WorkspaceEntry {name:string;path:string;directory:boolean;size:number}
export interface WorkspaceDirectory {path:string;entries:WorkspaceEntry[];truncated:boolean}
export interface WorkspaceFile {path:string;content:string;size:number;image_mime?:string;image_base64?:string}
export function imagePreviewURL(file?:WorkspaceFile):string|undefined{
 if(!file?.image_base64||!file.image_mime||!["image/png","image/jpeg","image/gif","image/webp","image/bmp","image/x-icon","image/svg+xml"].includes(file.image_mime)||!/^[A-Za-z0-9+/]+={0,2}$/.test(file.image_base64))return;
 return "data:"+file.image_mime+";base64,"+file.image_base64;
}
export interface WorkspaceFileIndex {paths:string[];truncated:boolean}
export interface WorkspaceHeadFile {path:string;content:string;size:number;exists:boolean}
export interface ChangedFile {path:string;original:string;status:string;staged:boolean;unstaged:boolean}
export interface WorkspaceGitStatus {
 branch:string;detached:boolean;head:string;upstream:string;ahead:number;behind:number;
 files:ChangedFile[];hidden:number;truncated:boolean;inspected_at:string;
}
/**
 * A checkout addressed by IDs only. issue and attempt are empty/0 for the
 * linked repository root; otherwise the backend resolves the checkout that
 * attempt recorded. The frontend never sends a filesystem path.
 */
export interface WorkspaceTarget {project:string;repo:string;issue:string;attempt:number}
interface NativeTarget {project_id:number;repository_id:number;issue_id:number;attempt:number}
interface WorkspaceBridge {
 IndexWorkspaceFiles(project:number,repository:number):Promise<WorkspaceFileIndex>;
 ListWorkspaceFiles(project:number,repository:number,path:string):Promise<WorkspaceDirectory>;
 ReadWorkspaceFile(project:number,repository:number,path:string):Promise<WorkspaceFile>;
 ListCheckoutFiles(target:NativeTarget,path:string):Promise<WorkspaceDirectory>;
 ReadCheckoutFile(target:NativeTarget,path:string):Promise<WorkspaceFile>;
 IndexCheckoutFiles(target:NativeTarget):Promise<WorkspaceFileIndex>;
 CheckoutGitStatus(target:NativeTarget):Promise<WorkspaceGitStatus>;
 ReadCheckoutFileAtHead(target:NativeTarget,path:string):Promise<WorkspaceHeadFile>;
}
// Backend methods are exported by the desktop IssueRuntime binding. Older
// native builds intentionally have no filesystem fallback.
const bridge=()=> (window as unknown as {go?:{cmd?:{IssueRuntime?:Partial<WorkspaceBridge>}}}).go?.cmd?.IssueRuntime;
const native=(t:WorkspaceTarget):NativeTarget=>({project_id:dbId(t.project),repository_id:dbId(t.repo),issue_id:dbId(t.issue),attempt:t.attempt});
const isRoot=(t:WorkspaceTarget)=>!t.issue&&!t.attempt;
const needsUpdate="File browsing requires the updated desktop build.";

export const workspaceBrowserAvailable=()=>typeof bridge()?.ListWorkspaceFiles==="function"&&typeof bridge()?.ReadWorkspaceFile==="function";
/** Agent worktrees and Git status need the checkout-aware methods. */
export const checkoutBrowserAvailable=()=>typeof bridge()?.ListCheckoutFiles==="function"&&typeof bridge()?.ReadCheckoutFile==="function";
export const gitStatusAvailable=()=>typeof bridge()?.CheckoutGitStatus==="function";
export const headFileAvailable=()=>typeof bridge()?.ReadCheckoutFileAtHead==="function";
export const rootTarget=(project:string,repo:string):WorkspaceTarget=>({project,repo,issue:"",attempt:0});
export const targetKey=(t:WorkspaceTarget)=>[t.project,t.repo,t.issue,t.attempt].join(":");

function checkDirectory(result:WorkspaceDirectory|null|undefined,path:string):WorkspaceDirectory{
 if(!result||result.path!==path||!Array.isArray(result.entries))throw Error("Directory response unavailable.");
 return result;
}
function checkFile(result:WorkspaceFile|null|undefined,path:string):WorkspaceFile{
 if(!result||result.path!==path||typeof result.content!=="string")throw Error("File preview unavailable.");
 return result;
}

export async function listCheckoutFiles(target:WorkspaceTarget,path:string):Promise<WorkspaceDirectory>{
 const b=bridge();
 if(b?.ListCheckoutFiles)return checkDirectory(await b.ListCheckoutFiles(native(target),path),path);
 if(!isRoot(target)||!b?.ListWorkspaceFiles)throw Error(needsUpdate);
 return checkDirectory(await b.ListWorkspaceFiles(dbId(target.project),dbId(target.repo),path),path);
}
export async function readCheckoutFile(target:WorkspaceTarget,path:string):Promise<WorkspaceFile>{
 const b=bridge();
 if(b?.ReadCheckoutFile)return checkFile(await b.ReadCheckoutFile(native(target),path),path);
 if(!isRoot(target)||!b?.ReadWorkspaceFile)throw Error(needsUpdate);
 return checkFile(await b.ReadWorkspaceFile(dbId(target.project),dbId(target.repo),path),path);
}
export async function indexCheckoutFiles(target:WorkspaceTarget):Promise<WorkspaceFileIndex>{
 const b=bridge();
 const result=b?.IndexCheckoutFiles?await b.IndexCheckoutFiles(native(target)):isRoot(target)&&b?.IndexWorkspaceFiles?await b.IndexWorkspaceFiles(dbId(target.project),dbId(target.repo)):undefined;
 if(result===undefined)throw Error("File search requires the updated desktop build.");
 if(!result||!Array.isArray(result.paths))throw Error("File index unavailable.");
 return result;
}
export async function checkoutGitStatus(target:WorkspaceTarget):Promise<WorkspaceGitStatus>{
 const b=bridge();
 if(!b?.CheckoutGitStatus)throw Error("Git status requires the updated desktop build.");
 const result=await b.CheckoutGitStatus(native(target));
 if(!result||!Array.isArray(result.files))throw Error("Git status unavailable.");
 return result;
}
export async function readCheckoutFileAtHead(target:WorkspaceTarget,path:string):Promise<WorkspaceHeadFile>{
 const b=bridge();
 if(!b?.ReadCheckoutFileAtHead)throw Error("Comparing with HEAD requires the updated desktop build.");
 const result=await b.ReadCheckoutFileAtHead(native(target),path);
 if(!result||result.path!==path||typeof result.content!=="string")throw Error("HEAD version unavailable.");
 return result;
}

// Root-only helpers kept for callers that predate checkout targets.
export const listWorkspaceFiles=(project:string,repo:string,path:string)=>listCheckoutFiles(rootTarget(project,repo),path);
export const readWorkspaceFile=(project:string,repo:string,path:string)=>readCheckoutFile(rootTarget(project,repo),path);
export const indexWorkspaceFiles=(project:string,repo:string)=>indexCheckoutFiles(rootTarget(project,repo));
