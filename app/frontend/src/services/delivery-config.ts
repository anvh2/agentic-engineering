// Text form of a project's delivery configuration. One dependency per line:
//   upstream -> downstream
//   upstream -> downstream | PACKAGE_PUBLISHED,VERSION_AVAILABLE | example.com/lib@v1.2.3
// Repositories are named as the Director sees them; the stored form uses their
// keys. The backend validates the plan again (cycles, unknown repositories).
import type {DeliveryDependency,DeliveryPolicyValue,Repository} from "../types";

export const deliveryPolicies:{value:DeliveryPolicyValue;label:string}[]=[
 {value:"KEEP_ISOLATED",label:"Keep isolated"},
 {value:"EXPORT_PATCHES",label:"Export patches"},
 {value:"LOCAL_COMMITS",label:"Local commits"},
 {value:"PULL_REQUESTS",label:"Pull requests"},
];

const kinds=["UPSTREAM_MERGE","PACKAGE_PUBLISHED","VERSION_AVAILABLE"];

export function formatDependencies(dependencies:DeliveryDependency[]|undefined,repos:Repository[]):string{
 const name=(id:string)=>repos.find(r=>r.id===id)?.name??id;
 return (dependencies??[]).map(d=>{
  const extra=d.kinds.filter(k=>k!=="UPSTREAM_MERGE");
  const head=name(d.upstream)+" -> "+name(d.downstream);
  return extra.length?head+" | "+extra.join(",")+" | "+d.module+"@"+d.version:head;
 }).join("\n");
}

/** Parses the text form. The error names the line; nothing is guessed. */
export function parseDependencies(text:string,linked:Repository[]):{dependencies:DeliveryDependency[];error:string}{
 const dependencies:DeliveryDependency[]=[];
 const find=(label:string,line:number)=>{
  const matches=linked.filter(r=>r.name===label.trim());
  if(matches.length!==1)throw new Error("Line "+line+": "+(matches.length?"several repositories are named ":"no linked repository is named ")+JSON.stringify(label.trim())+".");
  return matches[0].id;
 };
 try{
  text.split("\n").forEach((raw,index)=>{
   const line=raw.trim();
   if(!line)return;
   const [edge,kindText,release]=line.split("|").map(part=>part.trim());
   const sides=edge.split("->");
   if(sides.length!==2)throw new Error("Line "+(index+1)+": write upstream -> downstream.");
   const upstream=find(sides[0],index+1),downstream=find(sides[1],index+1);
   if(upstream===downstream)throw new Error("Line "+(index+1)+": a repository cannot depend on itself.");
   if(dependencies.some(d=>d.upstream===upstream&&d.downstream===downstream))throw new Error("Line "+(index+1)+": "+sides[0].trim()+" -> "+sides[1].trim()+" is declared twice.");
   const chosen=(kindText?kindText.split(",").map(k=>k.trim().toUpperCase()).filter(Boolean):[]);
   for(const kind of chosen)if(!kinds.includes(kind))throw new Error("Line "+(index+1)+": unknown gate "+kind+".");
   let module="",version="";
   if(chosen.some(k=>k!=="UPSTREAM_MERGE")){
    const at=(release??"").lastIndexOf("@");
    if(at<1||at===(release??"").length-1)throw new Error("Line "+(index+1)+": package gates need module@version.");
    module=release.slice(0,at);version=release.slice(at+1);
   }
   dependencies.push({upstream,downstream,kinds:["UPSTREAM_MERGE",...chosen.filter(k=>k!=="UPSTREAM_MERGE")],module,version});
  });
  const cycle=cycleOf(dependencies);
  if(cycle.length)throw new Error("These dependencies form a cycle through "+cycle.map(id=>linked.find(r=>r.id===id)?.name??id).join(", ")+"; delivery could never start. Remove one of them.");
 }catch(e){return {dependencies:[],error:e instanceof Error?e.message:String(e)};}
 return {dependencies,error:""};
}

/** The repositories that can never be ordered, sorted; empty when there is no
 * cycle. The same layered order the delivery plan uses. */
function cycleOf(dependencies:DeliveryDependency[]):string[]{
 let remaining=[...new Set(dependencies.flatMap(d=>[d.upstream,d.downstream]))];
 const done=new Set<string>();
 for(;;){
  const ready=remaining.filter(id=>dependencies.every(d=>d.downstream!==id||done.has(d.upstream)));
  if(!ready.length)return remaining.sort();
  ready.forEach(id=>done.add(id));
  remaining=remaining.filter(id=>!done.has(id));
 }
}
