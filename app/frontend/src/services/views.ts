import type {collaboration,delivery,execution,models} from "../wailsjs/go/models";

export const viewId=(id:number|null|undefined):string=>id?String(id):"";
export const dbId=(id:string|null|undefined):number=>id&&/^\d+$/.test(id)?Number(id):0;

export interface UsageView {
 model:string;uncachedInput?:number;reasoning?:number;costKind:string;inputTokens?:number;cacheRead?:number;
 cacheWrite?:number;outputTokens?:number;costUsd?:number;peakContext?:number;partial?:boolean;contextWindow?:number;
}
export interface ContextView {
 roleBytes?:number;knowledgeBytes?:number;indexBytes?:number;availableDocuments?:number;injectedDocuments?:number;
}
export interface Run {
 turnId:string;attempt:number;current:boolean;context:ContextView;duty:string;agentId:string;agentName:string;harness:string;
 requestedModel?:string;requestedEffort?:string;nativeProfile?:string;
 purpose:string;state:string;startedAt:string;endedAt:string;error:string;finalText:string;toolFailures:number;
 usage:UsageView[];knowledgeVersion:string;evidencePath:string;evidenceSha256:string;nativeSessionId:string;
}
export interface AgentRef {id:string;name:string;username:string;role:string;harness:string;model:string;duty:string}
export interface Command {
 turnId:string;duty:string;agentName:string;command:string;exitCode?:number;failed:boolean;succeeded:boolean;
 background:boolean;test:boolean;output:string;at:string;source?:string;batchIndex?:number;batchSize?:number;
}
/** The runtime's own record of the checks; never a result that only an agent reported. */
export interface Verification {tests:string;checks:{command:string;result:string;stale:boolean;test:boolean;duty:string}[];unobserved:string[];incomplete:boolean}
export interface RepositoryView {
 id:string;name:string;path:string;baseCommit:string;assigneeDir:string;snapshotCommit:string;
 files:{path:string;status:string;added:number;deleted:number}[];
 patch:string;patchTruncated:boolean;patchSha256:string;patchPath:string;delivery:string;
}
export interface Review {turnId?:string;id:string;reviewer:string;verdict:string;summary:string;verification:string;createdAt:string}
export interface ConversationMessage {
 attempt:number;seq:number;from:string;to:string;body:string;at:string;requestId?:string;
 fromName?:string;fromHarness?:string;fromDuty?:string;deliveries?:{recipient:string;status:string;error?:string;forwarded_to?:string}[];
}
export interface ConversationAttempt {attempt:number;messages:number;lastSeq:number}
export interface Aggregate {
 turns:number;purposes:{purpose:string;turns:number}[];finished:number;reported:number;
 inputTokens:number;cacheRead:number;cacheWrite:number;outputTokens:number;
}
export interface Execution {
 issueId:string;issueKey:string;projectId:string;title:string;phase:string;active:boolean;detail:string;error:string;cause:string;
 attempt:number;settlementPending:boolean;firstAttempt:number;escalatedAttempts:number[];reviewRounds:number;maxReviewRounds:number;attemptsLeft:number;
 pendingComments:number;metrics:{current:Aggregate;historical:Aggregate};assignee:AgentRef;reviewer:AgentRef;
 repositories:RepositoryView[];runs:Run[];commands:Command[];verification?:Verification;messages:ConversationMessage[];reviews:Review[];
 submission:string;approvedReview:string;acceptedAt:string;acceptNote:string;updatedAt:string;
}

const optional=(n:number|null|undefined):number|undefined=>n??undefined;

export function toUsage(usage:models.Usage):UsageView{
 const uncached=usage.uncached_input,read=usage.cache_read,write=usage.cache_write;
 const input=uncached!=null&&read!=null&&(usage.harness==="CODEX"||write!=null)?uncached+read+(write??0):undefined;
 return {
  model:usage.model,costKind:usage.cost_kind,uncachedInput:optional(uncached),cacheRead:optional(read),cacheWrite:optional(write),
  outputTokens:optional(usage.output),reasoning:optional(usage.reasoning),peakContext:optional(usage.peak_context),
  inputTokens:input,costUsd:usage.cost_micro_usd==null?undefined:usage.cost_micro_usd/1e6,partial:usage.coverage!=="COMPLETE",
  contextWindow:optional(usage.metadata?.context_window),
 };
}

function purposeOf(turn:execution.Turn):string{
 if(turn.trigger==="HUMAN")return "respond to Director";
 if(turn.participant?.duty==="REVIEWER")return "review";
 return turn.trigger==="START"?"implement":"revise";
}

function toRun(turn:execution.Turn,attempt:number):Run{
 const participant=turn.participant,meta=(turn.metadata??{}) as {
  launch?:{model?:string;effort?:string;launch_profile?:string};tool_failures?:number;log_path?:string;log_checksum?:string;native_error?:string;
 };
 const context=participant?.metadata?.context;
 return {
  turnId:viewId(turn.id),attempt:turn.attempt_number,current:turn.attempt_number===attempt,duty:participant?.duty??"",
  agentId:viewId(participant?.agent_id),agentName:participant?.metadata?.agent_name??participant?.username??"",harness:participant?.harness??"",
  requestedModel:meta.launch?.model,requestedEffort:meta.launch?.effort,nativeProfile:meta.launch?.launch_profile,
  purpose:purposeOf(turn),state:turn.status,startedAt:turn.created_at??"",endedAt:turn.ended_at??"",
  error:meta.native_error??"",finalText:turn.final_text,toolFailures:meta.tool_failures??0,usage:(turn.usage??[]).map(toUsage),
  context:{
   roleBytes:context?.role_bytes,knowledgeBytes:context?.knowledge_bytes,
   indexBytes:context?.knowledge_index==null?undefined:new TextEncoder().encode(context.knowledge_index).length,
   availableDocuments:context?.available_documents?.length,injectedDocuments:context?.loaded_documents?.length,
  },
  knowledgeVersion:context?.knowledge_version??"",evidencePath:meta.log_path??"",
  evidenceSha256:meta.log_checksum??"",nativeSessionId:turn.native_session_id,
 };
}

const toRef=(ref:execution.AgentRef):AgentRef=>({
 id:viewId(ref?.id),name:ref?.name??"",username:ref?.username??"",role:ref?.role??"",harness:ref?.harness??"",model:ref?.model??"",duty:ref?.duty??"",
});

const toAggregate=(a:execution.Aggregate):Aggregate=>({
 turns:a?.turns??0,purposes:a?.purposes??[],finished:a?.finished??0,reported:a?.reported??0,
 inputTokens:a?.input??0,cacheRead:a?.cache_read??0,cacheWrite:a?.cache_write??0,outputTokens:a?.output??0,
});

export function toMessage(message:collaboration.Message):ConversationMessage{
 return {
  attempt:message.attempt_number,seq:message.id,from:message.sender,to:message.recipient??"",body:message.content,at:message.created_at??"",
  requestId:message.key,fromName:message.sender_name,fromHarness:message.sender_harness,fromDuty:message.sender_duty,
  deliveries:message.metadata?.deliveries,
 };
}

export const toReviews=(messages:collaboration.Message[]):Review[]=>messages.filter(m=>m.type==="REVIEW").map(m=>({
 id:viewId(m.id),turnId:m.turn_id==null?undefined:viewId(m.turn_id),reviewer:m.sender,verdict:m.verdict??"",summary:m.metadata?.review?.summary??"",
 verification:m.metadata?.review?.verification??"",createdAt:m.created_at??"",
}));

export function toExecution(source:execution.Execution,messages:collaboration.Message[]=[]):Execution{
 const meta=(source.metadata??{}) as {
  detail?:string;error?:string;cause?:string;settlement_pending?:boolean;first_attempt_number?:number;escalated_attempt_numbers?:number[];
  review_rounds?:number;submission?:string;approved_review?:string;accept_note?:string;
 };
 return {
  issueId:viewId(source.issue_id),issueKey:source.issue_key,projectId:viewId(source.project_id),title:source.title,phase:source.phase??"",
  active:source.active,detail:meta.detail??"",error:meta.error??"",cause:meta.cause??"",attempt:source.attempt,
  settlementPending:Boolean(meta.settlement_pending),firstAttempt:meta.first_attempt_number??0,
  escalatedAttempts:meta.escalated_attempt_numbers??[],reviewRounds:meta.review_rounds??0,maxReviewRounds:source.max_review_rounds,attemptsLeft:source.attempts_left,
  pendingComments:source.pending_comments,
  metrics:{current:toAggregate(source.metrics?.current),historical:toAggregate(source.metrics?.historical)},
  assignee:toRef(source.assignee),reviewer:toRef(source.reviewer),
  repositories:(source.repositories??[]).map(r=>({
   id:viewId(r.checkout?.repository_id),name:r.name,path:r.path,baseCommit:r.checkout?.base??"",assigneeDir:r.assignee_dir,
   snapshotCommit:r.checkout?.snapshot_commit??"",files:r.checkout?.files??[],patch:r.patch??"",
   patchTruncated:Boolean(r.checkout?.patch_truncated),patchSha256:r.checkout?.patch_checksum??"",
   patchPath:r.checkout?.patch_path??"",delivery:r.delivery??"",
  })),
  runs:(source.runs??[]).map(turn=>toRun(turn,source.attempt)),
  commands:(source.commands??[]).map(c=>({
   turnId:viewId(c.turn_id),duty:c.duty,agentName:c.agent_name,command:c.command,exitCode:c.exit_code,failed:c.failed,
   succeeded:c.succeeded,background:c.background,test:c.test,output:c.output,at:"",source:c.source,batchIndex:c.batch_index,batchSize:c.batch_size,
  })),
  verification:source.verification?{
   tests:source.verification.tests,unobserved:source.verification.unobserved??[],incomplete:Boolean(source.verification.incomplete),
   checks:(source.verification.checks??[]).map(c=>({command:c.command,result:c.result,stale:Boolean(c.stale),test:c.test,duty:c.duty})),
  }:undefined,
  messages:messages.map(toMessage),reviews:toReviews(messages),
  submission:meta.submission??"",approvedReview:meta.approved_review??"",acceptedAt:source.accepted_at??"",
  acceptNote:meta.accept_note??"",updatedAt:source.updated_at??"",
 };
}

export interface DeliveryRepositoryView {
 id:string;version:number;path:string;name:string;status:string;targetBranch:string;branch:string;commit?:string;patchPath?:string;
 prUrl?:string;prHead?:string;blocker?:string;recovery?:{reason:string;nextAction:string;retryAllowed:boolean;revision:string};
}
export interface DeliveryEventView {id:string;kind:string;actor:string;status?:string;text:string;repository?:string;at:string}
export interface DeliveryGroup {
 id:string;issueId:string;attempt:number;status:string;policy:string;acceptedAt:string;completedAt:string;remoteAuthorized:boolean;
 repositories:DeliveryRepositoryView[];events:DeliveryEventView[];
}
export interface DeliveryPlanPreview {
 revision:string;policy:string;repositories:{path:string;targetBranch:string;deliveryBranch:string}[];blockers:string[];
}

export function toDeliveryGroup(view:delivery.View):DeliveryGroup{
 return {
  id:viewId(view.id),issueId:viewId(view.issue_id),attempt:view.attempt_number,status:view.status,policy:view.policy,
  acceptedAt:view.created_at??"",completedAt:view.completed_at??"",remoteAuthorized:view.remote_authorized,
  repositories:(view.repositories??[]).map(r=>{
   const recovery=(r.metadata as {recovery?:{failure_reason?:string;next_action?:string}}|undefined)?.recovery;
   return {
    id:viewId(r.repository_id),version:r.version,path:r.path,name:r.name,status:r.status,targetBranch:r.target_branch,
    branch:r.delivery_branch,commit:r.commit,patchPath:r.patch_path,prUrl:r.pull_request_url,prHead:r.pull_request_head,
    blocker:r.status==="BLOCKED"?recovery?.failure_reason:undefined,
    recovery:recovery?{reason:recovery.failure_reason??"",nextAction:recovery.next_action??"",retryAllowed:r.retry_allowed,revision:String(r.version)}:undefined,
   };
  }),
  events:(view.events??[]).map(e=>({
   id:viewId(e.id),kind:e.kind,actor:e.actor,text:e.summary,repository:e.repository_path,at:e.created_at??"",
  })),
 };
}

export const toDeliveryPlan=(plan:delivery.PlanView):DeliveryPlanPreview=>({
 revision:plan.revision,policy:plan.policy,blockers:plan.blockers??[],
 repositories:(plan.repositories??[]).map(r=>({path:r.path,targetBranch:r.target_branch,deliveryBranch:r.delivery_branch})),
});
