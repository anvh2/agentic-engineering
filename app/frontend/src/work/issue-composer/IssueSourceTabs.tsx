import {Github,Plus} from "lucide-react";
export type IssueSource="Manual"|"Jira"|"GitHub";
export function JiraIcon({size=15}:{size?:number}){return <svg width={size} height={size} viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M11.53 2H2.5a4.5 4.5 0 0 0 4.5 4.5h1.66v1.6a4.5 4.5 0 0 0 4.5 4.5V3.63A1.63 1.63 0 0 0 11.53 2Z" transform="translate(8 0)"/><path d="M9.5 7.2H.5A4.5 4.5 0 0 0 5 11.7h1.65v1.6a4.5 4.5 0 0 0 4.5 4.5V8.83A1.63 1.63 0 0 0 9.5 7.2Z" transform="translate(5 0)"/><path d="M9.5 12.4H.5A4.5 4.5 0 0 0 5 16.9h1.65v1.6a4.5 4.5 0 0 0 4.5 4.5v-8.97A1.63 1.63 0 0 0 9.5 12.4Z"/></svg>}
export function IssueSourceTabs({tab,setTab}:{tab:IssueSource;setTab:(source:IssueSource)=>void}){
 return <nav className="wk-issue-sources" aria-label="Issue source">{(["Manual","Jira","GitHub"] as const).map(source=><button type="button" key={source} aria-pressed={tab===source} onClick={()=>setTab(source)}>{source==="Manual"?<Plus size={15}/>:source==="GitHub"?<Github size={15}/>:<JiraIcon size={15}/>} {source}{source!=="Manual"&&<small>Coming soon</small>}</button>)}</nav>;
}
