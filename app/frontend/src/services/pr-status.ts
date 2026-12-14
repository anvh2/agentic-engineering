// A pull request's state as GitHub reported it when the Director asked.
// Reading it changes nothing in Antra or on GitHub.
export interface PullRequestStatusView {
 number:number;url:string;state:string;draft:boolean;headMoved:boolean;
 ci:string;approvals:string;protection:string;detail:string;checkedAt:string;
}

export type StatusTone="success"|"danger"|"warning"|"neutral";
export interface StatusLine {label:string;value:string;tone:StatusTone}

type Raw={number?:number;url?:string;state?:string;draft?:boolean;head_moved?:boolean;ci?:string;approvals?:string;protection?:string;detail?:string;checked_at?:unknown};

export function toPullRequestStatus(raw:Raw):PullRequestStatusView{
 return {
  number:raw.number??0,url:raw.url??"",state:raw.state??"",draft:Boolean(raw.draft),headMoved:Boolean(raw.head_moved),
  ci:raw.ci??"",approvals:raw.approvals??"",protection:raw.protection??"",detail:raw.detail??"",
  checkedAt:typeof raw.checked_at==="string"?raw.checked_at:"",
 };
}

export function pullRequestLines(s:PullRequestStatusView):StatusLine[]{
 const state:StatusLine=s.state==="MERGED"?{label:"State",value:"Merged",tone:"success"}
  :s.state==="CLOSED"?{label:"State",value:"Closed without merging",tone:"danger"}
  :{label:"State",value:s.draft?"Open, draft":"Open",tone:"neutral"};
 const ci:StatusLine=s.ci==="PASSED"?{label:"Checks",value:"Passed",tone:"success"}
  :s.ci==="FAILED"?{label:"Checks",value:"Failed",tone:"danger"}
  :s.ci==="PENDING"?{label:"Checks",value:"Running",tone:"warning"}
  :{label:"Checks",value:"No checks reported",tone:"neutral"};
 const review:StatusLine=s.approvals==="CHANGES_REQUESTED"?{label:"Review",value:"Changes requested",tone:"danger"}
  :s.approvals==="PENDING"?{label:"Review",value:"Waiting for review",tone:"warning"}
  :s.approvals==="SATISFIED"?{label:"Review",value:"Approved or not required",tone:"success"}
  :{label:"Review",value:"Unknown",tone:"neutral"};
 const merge:StatusLine=s.protection==="SATISFIED"?{label:"Merge",value:s.draft?"Mergeable once marked ready":"Mergeable",tone:"success"}
  :s.protection==="BLOCKED"?{label:"Merge",value:s.detail||"Blocked",tone:"warning"}
  :{label:"Merge",value:"Unknown",tone:"neutral"};
 const lines=[state,ci,review];
 if(s.state!=="MERGED"&&s.state!=="CLOSED")lines.push(merge);
 if(s.headMoved)lines.push({label:"Head",value:"Changed after delivery: GitHub shows commits that Antra did not review",tone:"warning"});
 return lines;
}
