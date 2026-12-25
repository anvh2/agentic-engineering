import { emptyState, action as emptyAction } from "../components/primitives";
import { escapeHTML as esc } from "../components/primitives";
import type { ViewContext } from "../view-context";
import { knowledgeDisplayName, type KnowledgeEntry, type KnowledgePack } from "../services/knowledge-source";
import { renderDocuments } from "./documents";

export const workspace={
 active:"",removing:"",globalEdits:new Map<string,string>(),tabs:[] as string[],mode:"Preview",properties:false,query:"",kind:"All",load:"All",
 sources:new Map<string,string>(),edits:new Map<string,string>(),errors:new Map<string,string>()
};
export function resetWorkspace(){workspace.active="";workspace.tabs=[];workspace.sources.clear();workspace.edits.clear();workspace.errors.clear();}
export function openDocument(id:string){workspace.active=id;if(!workspace.tabs.includes(id))workspace.tabs.push(id);workspace.mode="Preview";}
export function closeDocument(id:string){workspace.tabs=workspace.tabs.filter(x=>x!==id);if(workspace.active===id)workspace.active=workspace.tabs[workspace.tabs.length-1]||"";}
export const draftKey=(pack:KnowledgePack,id:string)=>[pack.id,pack.ref,pack.version,id].join(":");
export const groupLabel=(pack:KnowledgePack,id:string)=>pack.groups?.find(g=>g.id===id)?.title||id||"Ungrouped";
export const typeLabel=(kind:string)=>({engineering:"Engineering",roles:"Role",standards:"Standard",skills:"Skill",guides:"Guide",references:"Reference",profiles:"Profile",lesson:"Lesson"} as Record<string,string>)[kind]||kind;
const policy=(v?:string)=>v==="bootstrap"?"Bootstrap":v==="on-demand"?"On-demand":"Unspecified";
const button=(title:string,attr:string)=>'<button type="button" '+attr+'>'+esc(title)+'</button>';
const value=(ctx:ViewContext,pack:KnowledgePack,id:string)=>workspace.edits.get(id)??ctx.state.knowledgeDrafts?.[draftKey(pack,id)]??workspace.sources.get(id)??"";
function inline(value:string){return esc(value).replace(/\*\*([^*]+)\*\*/g,"<strong>$1</strong>").replace(/\*([^*]+)\*/g,"<em>$1</em>");}
export function markdown(raw:string):string {
 const fence=String.fromCharCode(96).repeat(3);
 const lines=raw.replace(/^---\r?\n[\s\S]*?\r?\n---(?:\r?\n|$)/,"").split(/\r?\n/);
 let result="",block:string[]|null=null,inList=false;
 const close=()=>{if(inList){result+="</ul>";inList=false;}};
 for(let i=0;i<lines.length;i++){
  const line=lines[i];
  if(line.startsWith(fence)){if(block){result+="<pre><code>"+esc(block.join("\n"))+"</code></pre>";block=null;}else{close();block=[];}continue;}
  if(block){block.push(line);continue;}
  if(!line.trim()){close();continue;}
  const match=/^(#{1,6})\s+(.+)$/.exec(line);
  if(match){close();const n=match[1].length;result+="<h"+n+">"+inline(match[2])+"</h"+n+">";continue;}
  if(line.startsWith("|")&&i+1<lines.length&&/^\|?\s*:?-{2,}/.test(lines[i+1])){
   close();
   const cells=(s:string,t:string)=>"<tr>"+s.replace(/^\||\|$/g,"").split("|").map(c=>"<"+t+">"+inline(c.trim())+"</"+t+">").join("")+"</tr>";
   result+='<div class="kn-table-scroll"><table><thead>'+cells(line,"th")+'</thead><tbody>';i+=2;
   while(i<lines.length&&lines[i].startsWith("|")){result+=cells(lines[i],"td");i++;}
   i--;result+="</tbody></table></div>";continue;
  }
  if(/^\s*[-*]\s+/.test(line)){
   if(!inList){result+="<ul>";inList=true;}
   const text=line.replace(/^\s*[-*]\s+/,"");
   result+="<li>"+(/^\[[ xX]\]/.test(text)?(text[1].toLowerCase()==="x"?"☑ ":"☐ ")+inline(text.slice(3)):inline(text))+"</li>";continue;
  }
  close();
  if(line.startsWith("> ")){result+="<blockquote>"+inline(line.slice(2))+"</blockquote>";continue;}
  if(/^([-*_]\s*){3,}$/.test(line)){result+="<hr>";continue;}
  result+="<p>"+inline(line)+"</p>";
 }
 close();if(block)result+="<pre><code>"+esc(block.join("\n"))+"</code></pre>";
 return result||"<p>Empty document</p>";
}
function row(entry:KnowledgeEntry,pack:KnowledgePack):string {
 const index=[entry.id,entry.title,entry.description,entry.path,entry.status,groupLabel(pack,entry.group||"")].join(" ").toLowerCase();
 return `<tr data-knowledge-filter="${esc(index)}" data-knowledge-kind="${esc(typeLabel(entry.kind))}" data-knowledge-load="${esc(policy(entry.load))}"><td><button class="desk-link" data-knowledge-read="${esc(entry.id)}"><strong>${esc(knowledgeDisplayName(entry))}</strong></button><small class="desk-key">${esc(entry.id)}</small><small>${esc(entry.description||entry.path)}</small></td><td>${esc(typeLabel(entry.kind))}</td><td><span class="desk-status" data-status="${esc((entry.status||"UNSPECIFIED").toUpperCase())}">${esc(entry.status||"Unspecified")}</span></td><td>${esc(policy(entry.load))}</td><td>${esc(groupLabel(pack,entry.group||""))}</td><td>${button("View",'data-knowledge-read="'+esc(entry.id)+'"')}</td></tr>`;
}
function library(pack:KnowledgePack,tab:string):string {
 const selectedGroup=tab.startsWith("Group:")?tab.slice(6):"";
 const entries=pack.entries.filter(e=>!selectedGroup||e.group===selectedGroup);
 const kinds=["All",...new Set(pack.entries.map(e=>typeLabel(e.kind)))];
 const options=(values:string[],current:string)=>values.map(x=>'<option'+(x===current?" selected":"")+'>'+esc(x)+'</option>').join("");
 return '<div class="kn-filters"><input id="knowledge-search" placeholder="Search documents…" aria-label="Search documents" value="'+esc(workspace.query)+'"><select id="knowledge-kind-filter" aria-label="Document type">'+options(kinds,workspace.kind)+'</select><select id="knowledge-load-filter" aria-label="Load policy">'+options(["All","Bootstrap","On-demand"],workspace.load)+'</select></div><section class="desk-card"><header class="desk-card-header"><h2>Knowledge records</h2><small id="knowledge-count">'+entries.length+' documents</small></header><div class="desk-table-scroll"><table class="desk-data-table"><thead><tr><th>Title</th><th>Type</th><th>Approval</th><th>Load</th><th>Group</th><th></th></tr></thead><tbody id="knowledge-list">'+entries.map(e=>row(e,pack)).join("")+'</tbody></table></div></section>';
}
export function filterRows(root:HTMLElement):void {
 let count=0;
 root.querySelectorAll<HTMLElement>("[data-knowledge-filter]").forEach(el=>{
  const show=(!workspace.query||el.dataset.knowledgeFilter?.includes(workspace.query))&&(workspace.kind==="All"||el.dataset.knowledgeKind===workspace.kind)&&(workspace.load==="All"||el.dataset.knowledgeLoad===workspace.load);
  el.hidden=!show;if(show)count++;
 });
 const label=root.querySelector<HTMLElement>("#knowledge-count");if(label)label.textContent=count+" documents";
}
function editor(ctx:ViewContext,pack:KnowledgePack,entry:KnowledgeEntry):string {
 const id=entry.id,source=workspace.sources.has(id),error=workspace.errors.get(id);
 const body=value(ctx,pack,id),dirty=workspace.edits.has(id),saved=ctx.state.knowledgeDrafts?.[draftKey(pack,id)]!==undefined;
 const nav='<div class="kn-editor-tabs">'+button("‹ Library","data-knowledge-back")+workspace.tabs.map(key=>{
  const e=pack.entries.find(x=>x.id===key);if(!e)return "";
  return '<div class="kn-editor-tab'+(id===key?" active":"")+'">'+button(knowledgeDisplayName(e)+(workspace.edits.has(key)?" •":""),'data-knowledge-select="'+esc(key)+'"')+button("×",'data-knowledge-close="'+esc(key)+'" aria-label="Close"')+'</div>';
 }).join("")+'</div>';
 const modes='<div class="kn-modes">'+["Preview","Edit","Split"].map(m=>button(m,'data-knowledge-mode="'+m+'" aria-pressed="'+(workspace.mode===m)+'"')).join("")+'</div>';
 const toolbar='<div class="kn-toolbar">'+modes+'<span class="kn-grow"></span>'+button("Properties","data-knowledge-properties")+button("Discard","data-knowledge-discard"+(dirty?"":" disabled"))+button("Save draft","data-knowledge-save"+(dirty?"":" disabled"))+'</div>';
 const text=source||saved?markdown(body):error?'<p class="kn-error">'+esc(error)+'</p>':'<p>Reading source document…</p>';
 const edit=workspace.mode==="Preview"?"":'<textarea id="knowledge-markdown" class="kn-raw" aria-label="Markdown source" spellcheck="false">'+esc(body)+'</textarea>';
 const preview=workspace.mode==="Edit"?"":'<article class="kn-preview" id="knowledge-preview">'+text+'</article>';
 const property=workspace.properties?'<aside class="kn-props"><strong>Properties</strong><dl><dt>Title</dt><dd>'+esc(knowledgeDisplayName(entry))+'</dd><dt>Description</dt><dd>'+esc(entry.description||"—")+'</dd><dt>Group</dt><dd>'+esc(groupLabel(pack,entry.group||""))+'</dd><dt>Kind</dt><dd>'+esc(typeLabel(entry.kind))+'</dd><dt>Load</dt><dd>'+esc(policy(entry.load))+'</dd><dt>Path</dt><dd>'+esc(entry.path)+'</dd></dl></aside>':"";
 const foot='<div class="kn-status"><span data-knowledge-editor-status>'+(dirty?"Unsaved changes":saved?"Local draft · original unchanged":"Read-only source · edits saved as local drafts")+'</span><span>Markdown · '+esc(policy(entry.load))+'</span></div>';
 return '<div class="kn-editor">'+nav+toolbar+'<div class="kn-editor-body'+(workspace.mode==="Split"?" split":"")+'">'+edit+preview+property+'</div>'+foot+'</div>';
}
function importPage(pack?:KnowledgePack):string {
 return '<div class="kn-import">'+(pack?'<div class="kn-row"><div><strong>'+esc(pack.id)+'</strong><small>v'+esc(pack.version)+' · '+pack.entries.length+' documents</small></div></div>':"")+
 '<div class="kn-modes"><button data-knowledge-import-mode="github" aria-pressed="true">GitHub URL</button><button data-knowledge-import-mode="json" aria-pressed="false">Paste JSON</button></div>'+
 '<div data-knowledge-pane="github"><label for="knowledge-github-url">Repository URL</label><input id="knowledge-github-url" value="'+esc(pack?.repository||"https://github.com/anvh2/engineering-knowledge")+'"><div class="kn-import-buttons">'+button("Browse branches & tags","data-knowledge-refs")+button("Sync repository","data-knowledge-sync")+'</div><select id="knowledge-discovered-ref" hidden aria-label="Git ref"><option value="">Use ref from URL</option></select></div>'+
 '<div data-knowledge-pane="json" hidden><label for="knowledge-json-input">Self-contained JSON pack</label><textarea id="knowledge-json-input" rows="10" spellcheck="false"></textarea><div class="kn-import-buttons">'+button("Import JSON","data-knowledge-json")+'</div></div>'+
 '<p data-knowledge-source-status role="status" aria-live="polite"></p><small>GitHub sources are read-only. Changes are saved only as local drafts.</small></div>';
}
function globalDocuments(ctx:ViewContext):string {
 const names=Object.keys(ctx.state.knowledge).sort();
 if(!names.length)return emptyState("No global documents","Documents saved in this application and given to every agent appear here.","","book");
 const intro='<div class="kn-between"><strong>Global documents</strong><small>'+names.length+' documents</small></div><p class="kn-muted">Every agent receives these in its instructions, in addition to the knowledge source.</p>';
 const items=names.map(name=>{
  const remove=workspace.removing===name?button("Confirm delete",'data-global-delete="'+esc(name)+'"')+button("Keep",'data-global-keep'):button("Delete…",'data-global-remove="'+esc(name)+'"');
  return '<section class="kn-section" data-global-document><strong>'+esc(name)+'</strong><textarea class="kn-raw" rows="8" spellcheck="false" aria-label="'+esc(name)+'" data-global-edit="'+esc(name)+'">'+esc(workspace.globalEdits.get(name)??ctx.state.knowledge[name])+'</textarea><div class="kn-import-buttons">'+button("Save",'data-global-save="'+esc(name)+'"')+remove+'</div></section>';
 }).join("");
 return '<div class="kn-workspace"><div class="kn-library">'+intro+items+'</div></div>';
}
export function renderKnowledge(ctx:ViewContext):string {
 const pack=ctx.state.knowledgePack,tab=ctx.nav.tab||"Overview";
 if(tab==="Documents")return renderDocuments(ctx);
 if(tab==="Global documents")return globalDocuments(ctx);
 const entry=pack?.entries.find(e=>e.id===workspace.active);
 if(pack&&entry)return '<div class="kn-workspace">'+editor(ctx,pack,entry)+'</div>';
 if(!pack&&tab!=="Import / Export")return emptyState(tab==="Sources"?"No knowledge sources":tab==="All documents"?"No documents yet":"No knowledge connected", "Connect a knowledge pack to make engineering standards and skills available to your agents.", emptyAction("Connect source", 'data-tab="Import / Export"', true), "book");
 if(tab==="Import / Export")return '<div class="kn-workspace"><div class="kn-library">'+importPage(pack)+'</div></div>';
 if(!pack)return "";
 if(tab==="Overview"){
  const stats=[["Documents",pack.entries.length],["Approved",pack.entries.filter(e=>e.status?.toLowerCase()==="approved").length],["Drafts",pack.entries.filter(e=>e.status?.toLowerCase()==="draft").length],["Groups",pack.groups?.length??0]];
  return `<div class="kn-workspace"><div class="kn-library desk-page"><header class="desk-page-head"><div><h1>Engineering knowledge</h1><small>Search reusable standards, roles, skills and guidance</small></div>${button("Connect source",'data-tab="Import / Export"')}</header><div class="desk-metrics">${stats.map(([label,value])=>`<div class="desk-metric"><small>${label}</small><strong>${value}</strong></div>`).join("")}</div>${library(pack,"All documents")}<section class="desk-card"><header class="desk-card-header"><h2>Knowledge groups</h2><small>${pack.groups?.length||0} groups</small></header><div class="kn-grid">${(pack.groups||[]).map(g=>'<button class="kn-group" data-tab="Group:'+esc(g.id)+'"><strong>'+esc(g.title)+'</strong><small>'+pack.entries.filter(e=>e.group===g.id).length+' documents</small></button>').join("")}</div></section></div></div>`;
 }
 if(tab==="Sources")return '<div class="kn-workspace"><div class="kn-library"><div class="kn-row"><div><strong>'+esc(pack.id)+'</strong><small>'+esc(pack.repository||pack.root||"Local import")+'</small><small>v'+esc(pack.version)+' · '+esc(pack.ref)+'</small></div>'+button("Browse",'data-tab="All documents"')+'</div><p class="kn-muted">Sources are read-only. Local drafts do not modify GitHub or the original checkout.</p></div></div>';
 return '<div class="kn-workspace"><div class="kn-library desk-page"><header class="desk-page-head"><div><h1>'+esc(tab.startsWith("Group:")?groupLabel(pack,tab.slice(6)):tab)+'</h1><small>Browse the connected knowledge pack</small></div></header>'+library(pack,tab)+'</div></div>';
}

