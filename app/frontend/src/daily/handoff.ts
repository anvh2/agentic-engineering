import type {Project,Repository} from "../types";
import type {Issue} from "../services/work-board";
import type {Execution} from "../services/views";
import {enumLabel} from "../services/work-board";

export interface HandoffNotes {outcome:string;blockers:string;next:string}
export function buildHandoff(project:Project,repos:Repository[],issue:Issue|undefined,run:Execution|undefined,notes:HandoffNotes,includeProfile:boolean):string {
 // Exclude local absolute paths, chat transcripts, raw tool output, provider
 // credentials, and instructions. The user previews the result before copying.
 const heading=["# Engineering context handoff","Project: "+project.name];
 if(issue)heading.push("Issue: "+issue.issueKey+" · "+issue.title,"Status: "+enumLabel(issue.status));
 if(includeProfile){
  const p=project.profile;
  for(const [label,value] of [["Application",p?.application],["Architecture",p?.architecture],["Languages",p?.languages],["Frameworks",p?.frameworks]])if(value)heading.push(label+": "+value);
 }
 heading.push("Repositories: "+(repos.map(r=>r.name).join(", ")||"None linked"));
 if(issue&&run&&run.issueId===issue.id&&run.projectId===project.id){
  heading.push("","## Observed execution","Attempt: "+run.attempt,"Phase: "+enumLabel(run.phase),"Updated: "+(run.updatedAt||"Unavailable"));
  const snapshots=run.repositories.map(r=>"- "+r.name+" — base "+(r.baseCommit||"Unavailable")+", snapshot "+(r.snapshotCommit||"Unavailable")+", "+r.files.length+" captured changed files"+(r.patchTruncated?" (patch preview truncated)":""));
  if(snapshots.length)heading.push(...snapshots);
  const currentTurns=new Set(run.runs.filter(r=>r.current).map(r=>r.turnId));
  const tests=run.commands.filter(c=>currentTurns.has(c.turnId)&&c.test);
  heading.push("Observed test commands in current attempt: "+tests.length+" (not a review verdict)");
  heading.push("Review: "+(run.phase==="ACCEPTED"?"Director accepted this attempt":run.approvedReview?"Approval recorded; inspect evidence":"No current approval shown"));
 }else if(issue)heading.push("","Execution snapshot: Unavailable");
 heading.push("","## Progress / decisions",notes.outcome.trim()||"Not provided","","## Blockers / risks",notes.blockers.trim()||"Not provided","","## Next steps",notes.next.trim()||"Not provided","","Verify current repository HEAD and open changes before continuing. Preserve approvals, sandbox, budget and repository instructions. This is a handoff, not an execution or acceptance authorization.");
 return heading.join("\n");
}
