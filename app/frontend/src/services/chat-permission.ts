import type {ChatBlock,PermissionBlock} from "./chat-conversation";

/** Applies a native "permission" or "permission-resolved" event to a live
 * turn. A request is added once; a resolution only updates a known request. */
export function permissionEvent(c:{blocks:ChatBlock[];activity:string},kind:string,body:string){
 try{
  const value=JSON.parse(body) as {id?:string;tool_call_id?:string;title?:string;tool_kind?:string;input?:string;options?:{id:string;name:string;kind:string}[];expires_at?:string;outcome?:string;option_id?:string;option_kind?:string};
  if(!value?.id)return;
  if(kind==="permission"){
   if(c.blocks.some(b=>b.kind==="permission"&&b.id===value.id))return;
   c.blocks.push({kind:"permission",id:value.id,toolCallId:value.tool_call_id||undefined,title:value.title||"Use a tool",toolKind:value.tool_kind,input:value.input,options:value.options??[],expiresAt:value.expires_at,status:"pending"});
   c.activity="Waiting for your approval";
   return;
  }
  const block=c.blocks.find((b):b is PermissionBlock=>b.kind==="permission"&&b.id===value.id);
  if(!block)return;
  block.status=value.outcome||"stopped";block.optionId=value.option_id;block.optionKind=value.option_kind;block.error="";
  if(/waiting for your approval/i.test(c.activity))c.activity="Continuing…";
 }catch{return}
}
