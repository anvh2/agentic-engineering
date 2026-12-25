import {useSyncExternalStore} from "react";
import {issuePlan,issuePlansVersion,subscribeIssuePlans} from "../services/issue-plans";
import {navigateDocuments} from "../pages/documents";

// The plan an issue was created from: a quiet key on a board card, a link
// with the approved revision in Issue Details. Both open the plan.
export function PlanReference({project,issueID,detail=false}:{project:string;issueID:string;detail?:boolean}){
 useSyncExternalStore(subscribeIssuePlans,issuePlansVersion);
 const plan=issuePlan(project,issueID);
 if(!plan)return null;
 const open=(event:React.MouseEvent)=>{event.stopPropagation();navigateDocuments({kind:"documents",project:String(plan.project_id),id:plan.document_id,revision:detail?plan.revision:0});};
 const label=plan.key+" · r"+plan.revision;
 const title=plan.title+" · created from approved revision "+plan.revision+(plan.approved_revision>plan.revision?" (revision "+plan.approved_revision+" is approved now)":"");
 if(detail)return <div className="wk-property"><span>Plan</span><button type="button" className="wk-plan-link" title={title} onClick={open} data-issue-plan={plan.key}>{label}</button></div>;
 return <span role="link" tabIndex={0} className="wk-card-plan" title={title} onClick={open} onKeyDown={event=>{if(event.key==="Enter")open(event as unknown as React.MouseEvent)}}>{plan.key}</span>;
}
