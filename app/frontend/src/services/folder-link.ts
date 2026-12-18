// Linking a folder to a project: what the scan found, the repository around a
// chosen subfolder, and Git initialization for a plain folder. Every step that
// writes to the Owner's disk (git init, the first commit) asks first.

export interface FirstCommit {root:string;files:number;excluded?:string[]}
export interface FolderScan {repositories:string[];enclosing:string;skipped:string[];truncated:boolean;uncommitted?:FirstCommit[]}
export interface FolderLinkDeps {
 scan(path:string):Promise<FolderScan>;
 confirm(message:string,label:string):Promise<boolean>;
 initialize(path:string):Promise<{root:string;files:number;excluded?:string[]}>;
 commit(root:string):Promise<string>;
}
export interface FolderLink {paths:string[];notes:string[];complete:boolean}

const listed=(paths:string[])=>paths.slice(0,3).join(", ")+(paths.length>3?` and ${paths.length-3} more`:"");

/** Finds the repositories a folder links, asking before anything is written. */
export async function folderRepositories(path:string,deps:FolderLinkDeps):Promise<FolderLink>{
 const scan=await deps.scan(path);
 const notes:string[]=[];
 const repositories=scan.repositories??[],skipped=scan.skipped??[];
 if(skipped.length)notes.push(`Skipped ${skipped.length} folder${skipped.length===1?"":"s"} that could not be read or ${skipped.length===1?"is not a usable repository":"are not usable repositories"}: ${listed(skipped)}.`);
 if(scan.truncated)notes.push("The folder is too large to scan completely, so the list may be incomplete. Link a smaller folder to find the rest.");
 if(repositories.length){
  // A repository with no commit yet, such as one whose first commit failed,
  // cannot start an issue: offer the first commit again.
  for(const pending of scan.uncommitted??[]){
   const commit=await deps.confirm(`${pending.root} has no commit yet, so agents cannot start an issue there. ${firstCommitQuestion(pending)}`,"Commit files");
   if(!commit){notes.push(`${pending.root} has no commit yet. Commit the files yourself before you start an issue there.`);continue}
   // A failed commit is that repository's problem: the others still link.
   try{await deps.commit(pending.root)}
   catch(error){notes.push(`The first commit of ${pending.root} failed: ${error instanceof Error?error.message:String(error)}`)}
  }
  return {paths:repositories,notes,complete:!scan.truncated};
 }
 if(scan.enclosing){
  const link=await deps.confirm(`${path} is inside the Git repository ${scan.enclosing}. Link that repository?`,"Link repository");
  return {paths:link?[scan.enclosing]:[],notes,complete:true};
 }
 if(scan.truncated)return {paths:[],notes,complete:false};
 const init=await deps.confirm(`${path} is not a Git repository. Initialize Git there so agents can work in isolated worktrees? Antra runs git init only: nothing is committed or pushed.`,"Initialize Git");
 if(!init){notes.push("No Git repositories found.");return {paths:[],notes,complete:true};}
 const created=await deps.initialize(path);
 const commit=await deps.confirm(firstCommitQuestion(created),"Commit files");
 if(commit)await deps.commit(created.root);
 else notes.push(`Git is initialized in ${created.root}, but it has no commit yet. Commit the files yourself before you start an issue there.`);
 return {paths:[created.root],notes,complete:true};
}

function firstCommitQuestion(pending:FirstCommit):string{
 const files=pending.files===1?"the 1 file":`the ${pending.files} files`;
 const excluded=pending.excluded??[];
 const folders=excluded.filter(name=>name.endsWith("/")),names=excluded.filter(name=>!name.endsWith("/"));
 const secrets=names.length?` Left out because ${names.length===1?"it looks":"they look"} like secrets (kept on disk, listed in .git/info/exclude): ${listed(names)}.`:"";
 const generated=folders.length?` Left out as dependency or build output (kept on disk, listed in .git/info/exclude): ${listed(folders)}.`:"";
 return `Record ${files} in ${pending.root} in a first commit? Git leaves out what .gitignore lists, so add a .gitignore first if this includes build output.${secrets}${generated} Agents start their worktrees from this commit. Nothing is pushed.`;
}

/** Repositories a rescan of a source folder no longer finds. */
export function vanished(before:string[],found:string[]):string[]{
 const now=new Set(found);
 return before.filter(path=>!now.has(path));
}
