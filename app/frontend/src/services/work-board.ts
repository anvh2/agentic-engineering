export const statuses=["BACKLOG","TODO","IN_PROGRESS","IN_REVIEW","DONE"] as const;
export const priorities=["URGENT","HIGH","MEDIUM","LOW","LOWEST","NO_PRIORITY"] as const;
export type Issue={id:string;issueKey?:string;priority?:typeof priorities[number];project:string;title:string;description:string;criteria:string;assignee:string;reviewer?:string;repository:string;createdAt?:string;comments?:{body:string;at:string}[];execPhase?:string;status:typeof statuses[number]};
export const enumLabel=(value:string)=>value.toLowerCase().split("_").map(w=>w.charAt(0).toUpperCase()+w.slice(1)).join(" ");
const normalizeEnum=(value:string)=>value.trim().toUpperCase().replace(/\s+/g,"_");
const key="ae-work-board-v1";
export function issues():Issue[]{try{const v=JSON.parse(localStorage.getItem(key)||"[]");return Array.isArray(v)?v.map(x=>({...x,status:normalizeEnum(x.status||"BACKLOG"),priority:normalizeEnum(x.priority||"NO_PRIORITY")})):[]}catch{return []}}
export function saveIssue(issue:Issue){const all=issues();const i=all.findIndex(x=>x.id===issue.id);if(i<0)all.push(issue);else all[i]=issue;localStorage.setItem(key,JSON.stringify(all))}

export function projectPrefix(project:string,name:string){const normalized=name.toLowerCase().replace(/[^a-z0-9]/g,"");const defaults=normalized.startsWith("agenticengineering")?"AEP":normalized==="nexoraos"?"NXR":normalized==="cloudfarm"?"CF":name.split(/[^a-zA-Z0-9]+/).filter(Boolean).map(w=>w[0]).join("").toUpperCase().slice(0,6)||"PRJ";return localStorage.getItem("ae-issue-prefix:"+project)||defaults}
export function setProjectPrefix(project:string,prefix:string){const value=prefix.trim().toUpperCase();if(!/^[A-Z][A-Z0-9]{1,7}$/.test(value))throw new Error("Use 2–8 letters or digits, starting with a letter.");localStorage.setItem("ae-issue-prefix:"+project,value)}
export function nextIssueKey(project:string,name:string){const prefix=projectPrefix(project,name),counter="ae-issue-sequence:"+prefix;const max=issues().reduce((n,x)=>{const m=x.issueKey?.match(/^([A-Z0-9]+)-(\d+)$/);return m&&m[1]===prefix?Math.max(n,Number(m[2])):n},0);const next=Math.max(max,Number(localStorage.getItem(counter))||0)+1;localStorage.setItem(counter,String(next));return prefix+"-"+String(next).padStart(2,"0")}
export function migrateIssueKeys(project:string,name:string){for(const issue of issues().filter(x=>x.project===project&&!x.issueKey)){saveIssue({...issue,issueKey:nextIssueKey(project,name)})}}
