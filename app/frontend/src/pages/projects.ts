import type { ViewContext } from "../view-context";
import { escapeHTML as e, action } from "../components/primitives";
const field=(label:string,id:string,value:string,multi=false)=>'<label style="display:grid;grid-template-columns:130px minmax(0,1fr);gap:16px;align-items:start;margin:16px 0"><span>'+label+'</span>'+(multi?'<textarea id="'+id+'">'+e(value)+'</textarea>':'<input id="'+id+'" value="'+e(value)+'">')+'</label>';
const section=(title:string,body:string)=>'<section style="padding:18px 0;border-bottom:1px solid var(--edge)"><h3>'+title+'</h3>'+body+'</section>';
const actions=()=>'<div class="right" style="margin-top:24px">'+action("Discard","data-project-discard")+' '+action("Save changes","data-project-save",true)+'</div>';
export function renderProjects(ctx:ViewContext):string {
 const {state,nav,getProject,repos}=ctx;
 const p=getProject(nav.detail);
 if(!p)return '<div class="between" style="margin-bottom:12px"><input id="project-search" placeholder="Search projects..." style="max-width:260px"><small>'+state.projects.length+' projects</small></div>'+state.projects.map(p=>'<button class="line between" style="width:100%;text-align:left;background:transparent;border-radius:0;padding:16px 0" data-project="'+e(p.id)+'" data-project-row><span style="display:flex;align-items:center;gap:12px"><span class="project-initial" style="width:38px;height:38px">'+e(p.name.trim().split(/\s+/).map(w=>w[0]).join("").slice(0,2).toUpperCase())+'</span><span><strong>'+e(p.name)+'</strong><small>'+e([p.profile?.application,p.profile?.architecture,p.repos.length+" repositories"].filter(Boolean).join(" · "))+'</small></span></span><span>›</span></button>').join("");
 const profile=p.profile;
 switch(nav.tab||"General"){
 case "General":return section("Project details",field("Name","project-name",p.name)+field("Description","project-description",p.description,true))+actions();
 case "Profile":return section("Architecture",field("Application","project-application",profile?.application||"")+field("Architecture","project-architecture",profile?.architecture||""))+section("Technology stack",field("Languages","project-languages",profile?.languages||"")+field("Frameworks","project-frameworks",profile?.frameworks||"")+field("Storage","project-storage",profile?.storage||""))+section("Knowledge scope",field("Capabilities","project-capabilities",profile?.capabilities||"")+field("Exclude","project-exclude",profile?.exclude||"")+field("Instructions","project-instructions",profile?.instructions||"",true))+actions();
 case "Repositories":return '<div class="between"><h3>Repository sources</h3>'+action("+ Add repository",'data-open="repo"')+'</div>'+repos(p.repos,true)+'<label>Default working repository</label><select id="project-default-repo"><option value="">Select repository</option>'+state.repos.filter(r=>p.repos.includes(r.id)).map(r=>'<option value="'+e(r.id)+'" '+(r.id===p.defaultRepo?'selected':'')+'>'+e(r.name)+'</option>').join("")+'</select><p class="muted">Linked repositories are independent execution targets. Recursive workspace discovery is not available yet.</p>';
 case "Tools":return section("Machine tools",'<p class="muted">Machine detection and tool configuration are not connected yet.</p>');
 case "Environments":return section("Execution environments",'<p class="muted">Environment configuration is not connected yet.</p>');
 default:return section("Resolved project context",'<p class="muted">Preview only — not injected into the harness.</p><pre style="white-space:pre-wrap">'+e(JSON.stringify({name:p.name,profile:p.profile,repositories:state.repos.filter(r=>p.repos.includes(r.id)).map(r=>r.path)},null,2))+'</pre>');
 }
}
