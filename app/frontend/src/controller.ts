import {workspaceUI} from "./services/workspace-store";
import { budgetCentsFrom, syncDesktopSettings } from "./services/desktop-settings";
import { persistKnowledgeSource } from "./services/knowledge-source";
import { reviewerIsAssignee } from "./services/review-independence";
import { deleteGlobalDocument, syncGlobalKnowledge } from "./services/global-knowledge";
import { syncRoles, roleReadOnly, roleNamed } from "./services/roles";
import { detectProjectTools, scanProjectFolder, initializeRepository, commitInitialFiles } from "./services/harness-console";
import { folderRepositories, vanished } from "./services/folder-link";
import { scopeIds } from "./services/issue-scope";
import { setMachineTools, setProjectSaveError } from "./pages/projects";
import { loadChatUsage } from "./services/chat-usage";
import { toggleKnowledgeGroup, invalidateExecutionContextPreview, refreshExecutionContextPreview, syncModelFields, missingModelHarnesses } from "./pages/team";
import {profiles,conversation,thread,loadThreadList,agentChatDrafts,agentDraftKey,loadThreads,selectConversation,newConversation,renameThread,archiveThread,restoreThread,deleteThread,ensureConversation,sendAgentChat,stopAgentChat,dismissSide,liveIdOf} from "./services/agent-chat";
import {BrowserOpenURL} from "./wailsjs/runtime/runtime";
import {inspectIssueCommand} from "./services/issue-commands";
import {ensureIssueConversation,retryIssueConversation,loadEarlierMessages} from "./services/issue-conversation";
import {execution,initIssueRuntime,moveIssue,reopenIssue,commentIssue,reloadBoard,startIssue} from "./services/issue-runtime";
import {updateChatStream,expandedCommandOutputs} from "./components/chat-view";
import {resizeChatPrompt} from "./components/chat-composer";
import { saveIssue,statuses,priorities,issues,projectPrefix,setProjectPrefix } from "./services/work-board";
import { consoles, runPrompt, stopPrompt, openTerminal, currentRepository, browseRepository, subscribeChat, loadChatCap, runningLive, liveState, loadConsole, respondPermission, respondDecision, editDecisionField } from "./services/harness-console";
import { installAdapter, scanAgent, scanAgents } from "./services/agent-connection";
import { loadNativeHarness, chooseIsolationMode, toggleIsolationLever, resetIsolationDraft, saveIsolation, saveLaunchPolicy } from "./services/native-harness-bridge";
import { adapterConsentModal } from "./components/dialog";
import type { Agent, DeliveryPolicyValue } from "./types";
import {issueChatDrafts,issueChatSending,issueChatRequests,issueMentionQuery,issueSlashQuery,renderIssueMentions, issueCommandResults, renderDirectCommands, renderSessionMonitor } from "./pages/chat";
import type { ViewContext } from "./view-context";
import { syncWorkingProjects } from "./services/working-projects";
import { loadTeam, saveTeam, setAgentActive, deleteAgent, inactiveAgents, loadAgentActivity } from "./services/team-registry";
import { loadModels, forgetModels, effortError } from "./services/agent-models";
import { renderLayout, syncOwnerAttention } from "./components/layout";
import { syncStatusBar } from "./components/status-bar";
import { subscribe as subscribeExecutions } from "./services/issue-runtime";
import { subscribeWorkspaceContext } from "./services/workspace-context";
import { syncKnowledge,listKnowledgeRefs,importKnowledgeJSON,readKnowledgeEntry,knowledgeApplicable } from "./services/knowledge-source";
import { agentKey, consoleKey, saveRepository, saveSelectedProject } from "./services/chat-history";
import { decisionAnswerable } from "./services/chat-decision";
import { workspace, resetWorkspace, openDocument, closeDocument, markdown, filterRows, draftKey } from "./pages/knowledge-workspace";
import { confirmAction, notify } from "./services/dialogs";
import { addAttachments, removeAttachment } from "./services/chat-attachments";
import { askFields } from "./services/ask-fields";
import {installQuickActions,openQuickActions} from "./daily/quick-actions";
import {productivityPages,type ProductivityTarget} from "./daily/navigation";
import {followDistance,installChatActions,syncJumpToLatest} from "./components/chat-actions";
import {documentsView,installDocumentActions,installPlanCardActions,newDocument,reloadDocuments,showDocument,type DocumentsTarget} from "./pages/documents";
import {subscribeDocuments,watchDocuments} from "./services/documents";
import {reloadObjectives,setIssueObjective,subscribeObjectives,watchObjectives} from "./services/objectives";
import {installObjectiveActions,type SendToLead} from "./components/objective-actions";
import {installObjectivePage,objectivesView,showObjective} from "./pages/objectives";
import {installFollowUps,subscribeFollowUps} from "./services/follow-ups";
export function mountController(root: HTMLElement, ctx: ViewContext) {
  const {state,nav,getProject}=ctx;
  let {page,projectFilter,detail,tab,modal,roleSelected}=nav;
  // The view Working was left in, so the sidebar returns to it.
  let workingTab="";
  const showsObjectives=()=>page==="Working"&&tab==="Objectives"&&!detail&&!modal;
  let savedProject=projectFilter;
  const keepSelection=()=>{if(projectFilter===savedProject)return;savedProject=projectFilter;void saveSelectedProject(projectFilter).catch(error=>console.error("Save selected project",error));};
  const loadHistory=()=>{
    if(page!=="Chat")return;
    // The single Archived list holds every agent's archived conversations.
    for(const agent of profiles(state))if(!detail.startsWith("agent:")||agent.id!==detail.slice(6))void loadThreadList(agent.id,projectFilter,()=>{if(page==="Chat"&&!modal)render()});
    if(detail.startsWith("agent:"))void loadThreads(detail.slice(6),projectFilter,()=>{if(page==="Chat"&&!modal)render()});
    else if(detail.startsWith("issue:")){
      const id=detail.slice(6),issue=issues().find(i=>i.id===id);
      if(issue&&execution(id))ensureIssueConversation(issue.project,id,tab===""||tab==="all"?0:Number(tab),()=>{if(page==="Chat"&&!modal)render()});
    }
    else if(!detail.startsWith("issue:"))void loadConsole(detail==="CLAUDE"?"CLAUDE":"CODEX",()=>{if(page==="Chat"&&!modal)render()});
  };
  let shownConversation="";
  const render=()=>{
    const sameProfile=page==="Team"&&nav.page===page&&nav.detail===detail&&nav.projectFilter===projectFilter&&!!root.querySelector(".team-split");
    const selectors=["main",".page-content",".team-view",".team-profile",".team-properties"];
    const positions=sameProfile?selectors.map(selector=>{const el=root.querySelector<HTMLElement>(selector);return {selector,top:el?.scrollTop??0,left:el?.scrollLeft??0};}):[];
    const shown=page==="Chat"&&detail.startsWith("agent:")?thread(detail.slice(6),projectFilter).selected:"";
    const sameChat=page==="Chat"&&nav.page===page&&nav.detail===detail&&nav.projectFilter===projectFilter&&nav.tab===tab&&shown===shownConversation;
    shownConversation=shown;
    const sameIssueChat=sameChat&&detail.startsWith("issue:");
    const oldTranscript=sameChat?root.querySelector<HTMLElement>(".chat-transcript"):null;
    const scroll=oldTranscript?.scrollTop??0;
    const follow=!oldTranscript||oldTranscript.scrollHeight-scroll-oldTranscript.clientHeight<followDistance;
    const oldPrompt=sameChat?root.querySelector<HTMLTextAreaElement>("#issue-chat-prompt,#agent-chat-prompt"):null;
    const selection=oldPrompt&&document.activeElement===oldPrompt?[oldPrompt.selectionStart,oldPrompt.selectionEnd]:null;
    const openPanels=sameIssueChat?Array.from(root.querySelectorAll<HTMLDetailsElement>(".chat-bottom details")).map(p=>p.open):[];
    // A document or an objective that renders again because something changed
    // stays where the Owner is reading.
    const reader=root.querySelector<HTMLElement>(".docs-main-scroll[data-shown]"),reading=reader&&{page:nav.page,shown:reader.dataset.shown,top:reader.scrollTop,list:root.querySelector(".docs-nav-list")?.scrollTop??0};
    if(page==="Working")workingTab=tab;
    Object.assign(nav,{page,projectFilter,detail,tab,modal,roleSelected});
    renderLayout(root,ctx);
    root.querySelectorAll<HTMLTextAreaElement>(".chat-input-row textarea").forEach(resizeChatPrompt);
    for(const position of positions){const el=root.querySelector<HTMLElement>(position.selector);if(el){el.scrollTop=position.top;el.scrollLeft=position.left;}}
    const shownReader=root.querySelector<HTMLElement>(".docs-main-scroll[data-shown]");
    if(reading&&shownReader){
      if(shownReader.dataset.shown===reading.shown)shownReader.scrollTop=reading.top;
      const list=root.querySelector<HTMLElement>(".docs-nav-list");
      if(list&&reading.page===page)list.scrollTop=reading.list;
    }
    if(page==="Chat"){
      const transcript=root.querySelector<HTMLElement>(".chat-transcript");
      if(transcript){transcript.scrollTop=follow?transcript.scrollHeight:scroll;syncJumpToLatest(transcript);}
    }
    if(page==="Chat"&&detail.startsWith("agent:")&&selection){
      const prompt=root.querySelector<HTMLTextAreaElement>("#agent-chat-prompt");
      if(prompt&&!prompt.disabled){prompt.focus({preventScroll:true});prompt.setSelectionRange(selection[0],selection[1]);}
    }
    if(page==="Chat"&&detail.startsWith("issue:")){
      root.querySelectorAll<HTMLDetailsElement>(".chat-bottom details").forEach((p,i)=>{if(openPanels[i]!==undefined)p.open=openPanels[i];});
      const prompt=root.querySelector<HTMLTextAreaElement>("#issue-chat-prompt");
      if(prompt&&selection){prompt.focus({preventScroll:true});prompt.setSelectionRange(selection[0],selection[1]);const options=root.querySelector("#issue-mention-options");if(options)options.innerHTML=renderIssueMentions(detail.slice(6),prompt.value,prompt.selectionStart);}
    }
    keepSelection();loadHistory();loadVisibleModels();loadVisibleActivity();loadVisibleHarness();
  };
  const loadVisibleHarness=()=>{
    if(page!=="Settings")return;
    void loadNativeHarness().then(loaded=>{if(loaded&&page==="Settings")render();});
  };
  const loadVisibleActivity=()=>{
    if(page!=="Team"||tab||detail)return;
    void loadAgentActivity().then(changed=>{if(changed&&page==="Team"&&!tab&&!detail&&!modal)render();});
  };
  const loadVisibleModels=()=>{
    if(page!=="Team")return;
    for(const harness of missingModelHarnesses(root))void loadModels(harness).then(()=>{if(page==="Team")syncModelFields(root,false)});
  };
  window.addEventListener("ae:open-trace",event=>{
    const selected=(event as CustomEvent<{issueId:string;attempt:number}>).detail;
    if(!selected?.issueId)return;
    page="Execution Tracer";detail=selected.issueId;tab=String(selected.attempt);render();
  });
  const keepRepository=(key:Parameters<typeof saveRepository>[0],directory:string)=>void saveRepository(key,directory).catch(error=>notify("Could not save the repository choice. "+String(error)));
  // Live status never re-renders the page the Owner is working in.
  const syncStatus=()=>syncStatusBar(root,ctx);
  subscribeExecutions(syncStatus);
  subscribeWorkspaceContext(syncStatus);
  void loadChatCap();
  subscribeChat((live,name)=>{syncStatus();window.dispatchEvent(new Event("ae:daily-chat"));if(page!=="Chat")syncOwnerAttention(root);const output=liveState(live);if(page==="Chat"&&output)updateChatStream(root,live,output.output,output.activity,output.blocks,name);if(page==="Chat"&&detail.startsWith("agent:")&&conversation(detail.slice(6),projectFilter).active&&liveIdOf(detail.slice(6),projectFilter,thread(detail.slice(6),projectFilter).selected)===live){const panel=root.querySelector<HTMLDetailsElement>("#agent-session-monitor");if(panel){const template=document.createElement("template");template.innerHTML=renderSessionMonitor({...ctx,nav:{...ctx.nav,detail,projectFilter}});const next=template.content.firstElementChild as HTMLDetailsElement|null;if(next){next.open=panel.open;panel.replaceWith(next);}}}});
  window.addEventListener("ae:context-preview-updated",()=>{if(page==="Team"&&detail)render();});
  const persistProjects=async(rejected?:(reason:string)=>void)=>{
    try{
      const assigned=await syncWorkingProjects(state,{save:true});
      projectFilter=assigned[projectFilter]??projectFilter;
      if(page==="Projects")detail=assigned[detail]??detail;
      invalidateExecutionContextPreview();return true;
    }
    catch(error){
      if(rejected)rejected(String(error).replace(/^Error:\s*/,""));
      else notify("Could not save project settings. "+String(error));
      try{await syncWorkingProjects(state,{})}catch(refreshError){console.error("Reload projects",refreshError)}
      render();return false;
    }
  };
  const persistTeam=async(ids?:string[])=>{
    try{
      const assigned=await saveTeam(state,ids);
      if(Object.entries(assigned).some(([from,to])=>from!==to))await loadTeam(state);
      invalidateExecutionContextPreview();
      return assigned;
    }catch(error){
      notify("Could not save Team configuration. "+String(error));
      try{await loadTeam(state)}catch(refreshError){console.error("Reload Team registry",refreshError)}
      render();
      return false;
    }
  };
  const startAdapterInstall=(name:Agent,consent:boolean)=>{
    const refresh=()=>{if(page==="Team"&&!modal)render();};
    void installAdapter(name,consent,refresh).then(refresh);
    refresh();
  };
  // Today is part of Overview, and Objectives is a view of Working.
  const openPage=(name:string,view="")=>{
    page=name==="Today"?"Overview":name==="Objectives"?"Working":name;
    detail=page==="Chat"&&profiles(state).length?"agent:"+profiles(state)[0].id:"";
    tab=name==="Objectives"?"Objectives":view;
    if(page==="Usage & Cost")void loadChatUsage().then(()=>{if(page==="Usage & Cost"&&!modal)render()});
  };
  installQuickActions(ctx,root);
  window.addEventListener("ae:productivity-navigate",event=>{
    const target=(event as CustomEvent<ProductivityTarget>).detail;
    if(!target||modal)return;
    switch(target.kind){
      case "page":
        if(!productivityPages.includes(target.page))return;
        openPage(target.page);
        break;
      case "issue":case "issue-chat":case "trace":{
        const issue=issues().find(i=>i.id===target.id&&i.project===target.project);
        if(!issue||!getProject(issue.project)||((target.kind==="trace"||target.kind==="issue-chat")&&!execution(issue.id)))return;
        // An issue opened from a view of Working returns to that view.
        tab=target.kind!=="issue"?"":page==="Working"?tab:issue.status==="BACKLOG"?"Backlog":"";
        projectFilter=issue.project;page=target.kind==="issue"?"Working":target.kind==="trace"?"Execution Tracer":"Chat";
        detail=target.kind==="issue-chat"?"issue:"+issue.id:issue.id;break;
      }
      case "objective":
        if(!getProject(target.project))return;
        projectFilter=target.project;page="Working";tab="Objectives";detail="";showObjective(Number(target.id));break;
      case "project":
        if(!getProject(target.id))return;
        projectFilter=target.id;page="Projects";detail=target.id;tab=["General","Profile","Repositories"].includes(target.tab||"")?target.tab!:"General";break;
      case "agent":
        if(!profiles(state).some(a=>a.id===target.id))return;
        page="Chat";detail="agent:"+target.id;tab="";break;
      case "new-issue":
        if(!getProject(target.project)||!["TODO","BACKLOG"].includes(target.status))return;
        projectFilter=target.project;page="Working";detail="new-issue:"+target.status+(target.objective?":"+target.objective:"");tab=target.objective?"Objectives":target.status==="BACKLOG"?"Backlog":"";
        if(target.objective)showObjective(Number(target.objective));
        break;
      default:return;
    }
    render();
  });
  const value=(id: string)=>document.querySelector<HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement>("#"+id)?.value?.trim()||"";
  installChatActions(root);
  // Objectives and their documents: the two pages and the cards in Chat. An
  // approval asks the Lead, in the objective's primary conversation, to go on;
  // nothing else sends a message on the Owner's behalf.
  const chatUpdate=(agent:string)=>()=>{if(page==="Workspace")window.dispatchEvent(new Event("ae:daily-chat"));if(page==="Chat"&&detail==="agent:"+agent&&!modal)render()};
  installDocumentActions(root,ctx,()=>{if(page==="Documents"&&!modal)render()});
  const cardsUpdate=()=>{
    if(page==="Workspace")window.dispatchEvent(new Event("ae:daily-chat"));
    if(modal)return;
    if(page==="Chat"&&detail.startsWith("agent:"))render();
  };
  // What the Owner is typing on the page is not taken away by a change.
  const typing=()=>(document.activeElement instanceof HTMLTextAreaElement||document.activeElement instanceof HTMLInputElement)&&root.contains(document.activeElement);
  const sendToLead:SendToLead=(agent,project,conversation,text)=>void sendAgentChat(state,agent,text,chatUpdate(agent),project,undefined,undefined,conversation);
  installPlanCardActions(root,cardsUpdate);
  installObjectiveActions(root,sendToLead);
  installObjectivePage(root,ctx,()=>{if(showsObjectives())render()},sendToLead);
  watchDocuments();watchObjectives(()=>void reloadBoard());
  const objectivesUpdate=()=>{
    cardsUpdate();
    if(!modal&&!typing()&&(showsObjectives()&&objectivesView.mode==="view"||page==="Documents"))render();
  };
  subscribeObjectives(objectivesUpdate);
  // Lead follow-ups (ADR-024): a due follow-up is a Lead turn in the
  // objective's primary conversation; the Owner's screen is never moved to it.
  installFollowUps(state,{update:chatUpdate});
  subscribeFollowUps(objectivesUpdate);
  subscribeDocuments(change=>{
    // The list and the open document are marked stale on every change, also
    // while another page is shown, so the next visit never shows an old list.
    if(change!=="cards")reloadDocuments();
    if(modal)return;
    if(page==="Chat"&&detail.startsWith("agent:")&&change==="cards")render();
    else if(page==="Documents"&&documentsView.mode==="view"&&change!=="cards")render();
  });
  window.addEventListener("ae:documents-navigate",event=>{
    const target=(event as CustomEvent<DocumentsTarget>).detail;
    if(!target||modal)return;
    if(target.kind==="documents"){
      if(getProject(target.project))projectFilter=target.project;
      page="Documents";tab="";detail="";
      showDocument(target);render();return;
    }
    if(target.kind==="new-document"){
      if(!getProject(target.project))return;
      projectFilter=target.project;page="Documents";tab="";detail="";
      newDocument(target.objective,target.type);render();return;
    }
    if(!profiles(state).some(a=>a.id===target.agent))return;
    // A conversation outside every project is listed under "all".
    if(getProject(target.project))projectFilter=target.project;
    else if(!target.project||target.project==="0")projectFilter="all";
    page="Chat";detail="agent:"+target.agent;tab="";render();
    const project=projectFilter,update=chatUpdate(target.agent);
    void loadThreadList(target.agent,project,update).then(()=>{
      if(page!=="Chat"||detail!=="agent:"+target.agent||projectFilter!==project)return;
      selectConversation(target.agent,project,target.conversation,update);
      // Sent by id: a conversation that cannot be opened takes no message.
      if(target.send)void sendAgentChat(state,target.agent,target.send,update,project,undefined,undefined,target.conversation);
    });
  });
  root.addEventListener("click",async (event)=>{
    if (!(event.target instanceof Element)) return;
    if(toggleKnowledgeGroup(event.target,ctx))return;
    const link=event.target.closest<HTMLAnchorElement>("a[data-external-link]");
    if(link){event.preventDefault();if(/^https?:\/\//.test(link.href))BrowserOpenURL(link.href);return;}
    const el=event.target.closest<HTMLElement>("button,[data-project]");
    if(!el)return;
    const data=el.dataset, project=getProject(detail);
    if("quickActions" in data){openQuickActions(ctx,root);return;}
    if(el.closest("#daily-root")&&!data.dailyIssue&&!data.dailyChat&&!data.page)return;
    if(data.copySessionId!==undefined){
      try{await navigator.clipboard.writeText(data.copySessionId);el.title="Copied";el.setAttribute("aria-label","Session ID copied");}
      catch{el.title="Copy failed — select the session ID from its tooltip";el.setAttribute("aria-label","Copy failed");}
      return;
    }
    if(data.refreshContextPreview){refreshExecutionContextPreview(data.refreshContextPreview,projectFilter==="all"?"":projectFilter);return;}
    if(project&&("projectTagAdd" in data||data.projectTagRemove!==undefined)){
      const group=el.closest<HTMLElement>("[data-project-tags]");const input=group?.querySelector<HTMLInputElement>('input[type="hidden"]');if(!group||!input)return;
      let values=input.value.split(",").map(v=>v.trim()).filter(Boolean);
      if(data.projectTagRemove!==undefined){values=values.filter(v=>v!==data.projectTagRemove);el.remove();}
      else{const entry=group.querySelector<HTMLInputElement>("[data-project-tag-entry]");if(!entry)return;const next=entry.value.trim().toLowerCase().replace(/\s+/g,"-");if(!/^[a-z0-9][a-z0-9.+#_-]*$/.test(next)){entry.setCustomValidity("Use a technology tag without spaces or commas.");entry.reportValidity();return;}entry.setCustomValidity("");if(values.some(v=>v.toLowerCase()===next)){entry.value="";return;}entry.value="";values.push(next);const chip=document.createElement("button");chip.type="button";chip.dataset.projectTagRemove=next;chip.textContent=next.toUpperCase()+" ×";group.insertBefore(chip,entry);}
      input.value=values.join(", ");return;
    }
    if(page==="Projects"&&"back" in data){detail="";tab="";render();return;}
    if(data.viewTrace){page="Execution Tracer";detail=data.viewTrace;tab="";render();return;}
    // Overview shortcuts use existing screens and conversation lifecycle; none start inference.
    if(page==="Overview"&&(data.overviewNewChat||data.overviewConversation)){
      const id=data.overviewNewChat||data.overviewAgent||"",target=projectFilter;
      if(!profiles(state).some(a=>a.id===id))return;
      page="Chat";tab="";detail="agent:"+id;
      const update=()=>{if(page==="Chat"&&detail==="agent:"+id&&projectFilter===target&&!modal)render()};
      if(data.overviewConversation){await loadThreadList(id,target,()=>{});if(page==="Chat"&&detail==="agent:"+id&&projectFilter===target)selectConversation(id,target,data.overviewConversation,update);}
      else {render();await loadThreadList(id,target,()=>{});if(page==="Chat"&&detail==="agent:"+id&&projectFilter===target)await newConversation(id,target,update);}
      return;
    }
    if(page==="Overview"&&data.overviewWorkspace){
      const target=getProject(data.overviewProject||"");
      if(!target||!target.repos.includes(data.overviewWorkspace)||!state.repos.some(r=>r.id===data.overviewWorkspace))return;
      projectFilter=target.id;Object.assign(workspaceUI(target.id),{repo:data.overviewWorkspace,checkout:data.overviewCheckout||"",side:"Files"});page="Workspace";tab="";detail="";render();return;
    }
    if(page==="Overview"&&data.overviewNewIssue&&getProject(data.overviewNewIssue)){
      projectFilter=data.overviewNewIssue;page="Working";tab="";detail="new-issue:TODO";render();return;
    }
    if(data.dailyIssue){const issue=issues().find(i=>i.id===data.dailyIssue&&i.project===data.dailyProject);if(!issue)return;projectFilter=issue.project;page="Working";tab=issue.status==="BACKLOG"?"Backlog":"";detail=issue.id;render();return;}
    if(data.dailyChat){
      const harness=data.dailyChat;if(harness!=="CLAUDE"&&harness!=="CODEX")return;
      const target=data.dailyProject||"all";if(target!=="all"&&!getProject(target))return;
      const agent=data.dailyAgent||"", conversationId=data.dailyConversation||"";
      const live=runningLive().find(l=>l.harness===harness&&(!agent||(String(l.state.chatKey?.agent_id)===agent&&String(l.state.chatKey?.conversation_id||"")===conversationId)));
      if(agent&&!live)return;
      if(agent&&!profiles(state).some(a=>a.id===agent))return;
      projectFilter=target;page="Chat";tab="";detail=agent?"agent:"+agent:harness;
      if(agent&&conversationId)selectConversation(agent,target,conversationId,render);else render();
      return;
    }
    if(data.homeIssue){if(data.homeIssue!=="new"){const issue=issues().find(i=>i.id===data.homeIssue);if(!issue)return;projectFilter=issue.project;}page="Working";tab="";detail=data.homeIssue==="new"?"new-issue:TODO":data.homeIssue;render();return;}
    if(data.homeTeam){page="Team";tab="";detail=data.homeTeam==="new"?"new-agent":data.homeTeam;render();return;}
    if("homeRepositories" in data){page="Projects";detail=projectFilter;tab="Repositories";render();return;}
    if(data.projectSettings){page="Projects";detail=data.projectSettings;tab="General";render();return;}
    if(data.projectSettingTab&&project){tab=data.projectSettingTab;render();if(tab==="Tools"){try{setMachineTools(await detectProjectTools());if(page==="Projects"&&tab==="Tools")render();}catch(e){notify(String(e));}}return;}
    if(project&&("projectAddFolder" in data||data.projectRescan)){try{const path=data.projectRescan||await browseRepository();if(!path)return;const link=await folderRepositories(path,{scan:scanProjectFolder,confirm:confirmAction,initialize:initializeRepository,commit:commitInitialFiles});const notes=[...link.notes];if(data.projectRescan&&link.complete){const before=(project.sources?.[path]??[]).map(id=>state.repos.find(r=>r.id===id)?.path).filter((p):p is string=>!!p);const gone=vanished(before,link.paths);if(gone.length)notes.push(`${gone.length} linked repositor${gone.length===1?"y was":"ies were"} not found in this folder again: ${gone.join(", ")}. ${gone.length===1?"It stays":"They stay"} linked; unlink ${gone.length===1?"it":"them"} if ${gone.length===1?"it was":"they were"} removed.`);}if(!link.paths.length){if(notes.length)notify(notes.join("\n\n"));return;}const ids=link.paths.map(path=>{let repo=state.repos.find(r=>r.path===path);if(!repo){repo={id:crypto.randomUUID(),name:path.split("/").pop()||path,path};state.repos.push(repo);}return repo.id;});project.sources??={};project.sources[path]=link.complete?ids:[...new Set([...(project.sources[path]??[]),...ids])];project.repos=[...new Set([...project.repos,...ids])];if(await persistProjects())render();if(notes.length)notify(notes.join("\n\n"));}catch(e){notify(String(e));}return;}
    if(project&&"projectDetect" in data){try{setMachineTools(await detectProjectTools());render();}catch(e){notify(String(e));}return;}
    if(project&&data.projectToolConfig){const name=data.projectToolConfig;const answer=await askFields("Tool usage instructions",[{label:"Instructions (no secrets)",value:project.tools?.[name]?.notes||""}]);const notes=answer?.[0]??null;if(notes!==null){project.tools??={};project.tools[name]={enabled:project.tools[name]?.enabled||false,notes};if(await persistProjects())render();}return;}
    if(project&&("projectEnvAdd" in data||data.projectEnv!==undefined)){const index=data.projectEnv===undefined?-1:Number(data.projectEnv);const old=project.environments?.[index];const answer=await askFields(old?"Edit environment":"Add environment",[{label:"Name",value:old?.name||""},{label:"Access",value:old?.access||"Disabled",options:["Disabled","Read-only","Read / Write"]},{label:"Target references (no credentials)",value:old?.target||""},{label:"Tool names, comma separated",value:old?.tools||""}]);if(!answer)return;const [name,access,target,tools]=answer;if(!name.trim()){notify("Name the environment to save it.");return;}project.environments??=[];const env={name:name.trim(),access,target,tools};if(index<0)project.environments.push(env);else project.environments[index]=env;if(await persistProjects())render();return;}
    if("projectDiscard" in data&&project){render();return;}
    if("projectSave" in data&&project){if(tab==="Profile"){project.profile={application:value("project-application"),architecture:value("project-architecture"),languages:value("project-languages"),frameworks:value("project-frameworks"),storage:value("project-storage"),capabilities:value("project-capabilities"),exclude:value("project-exclude"),instructions:value("project-instructions")};}else{const name=value("project-name");if(!name)return;project.name=name;project.description=value("project-description");project.deliveryPolicy=value("project-delivery-policy") as DeliveryPolicyValue;setProjectSaveError(null);if(!await persistProjects(reason=>setProjectSaveError({project:project.id,text:reason})))return;render();return;}if(await persistProjects())render();return;}
    if("projectBrowseRepo" in data){const dir=await browseRepository();const input=root.querySelector<HTMLInputElement>("#new-name");if(dir&&input)input.value=dir;return;}
    if("agentNew" in data){detail="new-agent";render();return;}
    if(data.modelRefresh==="CLAUDE"||data.modelRefresh==="CODEX"){forgetModels(data.modelRefresh);syncModelFields(root,false);loadVisibleModels();return;}
    if(data.agentDeactivate||data.agentActivate||data.agentDelete){
      const id=(data.agentDeactivate||data.agentActivate||data.agentDelete)!;
      const agent=profiles(state).find(a=>a.id===id)??inactiveAgents().find(a=>a.id===id);
      const label=agent?agent.name+" (@"+agent.username+")":"this agent";
      if(data.agentDelete&&!await confirmAction("Delete "+label+"? This cannot be undone. An agent with issues, runs or chats on record cannot be deleted; deactivate it instead.","Delete"))return;
      try{
        if(data.agentDelete)await deleteAgent(id);else await setAgentActive(id,data.agentActivate!==undefined);
        await loadTeam(state);invalidateExecutionContextPreview();
        if(detail===id)detail="";
      }catch(error){notify("Could not update "+label+". "+String(error));}
      render();return;
    }
    if("agentCreate" in data){
      const name=value("new-agent-name"),username=value("new-agent-username").replace(/^@/,"").toLowerCase(),role=value("new-agent-role"),harness=value("new-agent-harness");
      const status=root.querySelector<HTMLElement>("[data-profile-status]");
      if(!name||name.length>80||!role||!/^[a-z][a-z0-9_-]{0,39}$/.test(username)||profiles(state).some(a=>a.username===username)||inactiveAgents().some(a=>a.username===username)|| (harness!=="CLAUDE"&&harness!=="CODEX")){if(status)status.textContent="Enter a name, unique valid username, role and harness.";return;}
      const effort=value("new-agent-effort");const effortProblem=effortError(harness,effort);if(effortProblem){if(status)status.textContent=effortProblem;return;}
      const id=crypto.randomUUID();state.agentProfiles??={};state.agentProfiles[id]={name,username,role,harness,model:value("new-agent-model")||"Default",effort};
      const assigned=await persistTeam([id]);if(!assigned)return;
      detail=assigned[id]??id;tab="Knowledge Graph";render();return;
    }
    if(page==="Team"&&"teamResourceBack" in data){detail="";render();return;}
    if(page==="Team"&&tab==="Roles"&&data.teamRole&&Object.hasOwn(state.roles,data.teamRole)){roleSelected=data.teamRole;detail="role-detail";render();return;}
    if(data.profileSave){
      const id=data.profileSave,name=value("profile-name").trim(),username=value("profile-username").trim().replace(/^@/,"").toLowerCase();
      const status=root.querySelector<HTMLElement>("[data-profile-status]");
      if(!name||new TextEncoder().encode(name).length>80){if(status)status.textContent="Name is required and must be at most 80 bytes";return;}
      const duplicate=profiles(state).some(other=>other.id!==id&&other.username===username);
      if(!/^[a-z][a-z0-9_-]{0,39}$/.test(username)||duplicate){if(status)status.textContent="Invalid or duplicate username";return;}
      const harness=value("profile-harness");if(harness!=="CLAUDE"&&harness!=="CODEX")return;
      const effort=value("profile-effort");const effortProblem=effortError(harness,effort);if(effortProblem){if(status)status.textContent=effortProblem;return;}
      state.agentProfiles??={};
      const selectedRole=value("profile-role");
      state.agentProfiles[id]={...state.agentProfiles[id],name,username,role:selectedRole,harness,model:value("profile-model").trim()||"Default",effort};
      const pack=state.knowledgePack;
      if(pack){
        state.agentKnowledge??={};
        state.agentKnowledge[id]=(state.agentKnowledge[id]??[]).filter(docID=>{
          const entry=pack.entries.find(e=>e.id===docID);
          return entry?.load==="on-demand"&&knowledgeApplicable(entry,selectedRole,state.agentLanguages?.[id]??[]);
        });
      }
      if(await persistTeam([id]))render();
      return;
    }
    if(data.profileChat){
      const id=data.profileChat;
      const profile=profiles(state).find(a=>a.id===id);if(!profile)return;
      page="Chat";detail="agent:"+id;tab="";render();return;
    }
    if(data.knowledgeImportMode){
      const mode=data.knowledgeImportMode;
      root.querySelectorAll<HTMLElement>("[data-knowledge-pane]").forEach(p=>{p.hidden=p.dataset.knowledgePane!==mode});
      root.querySelectorAll<HTMLButtonElement>("[data-knowledge-import-mode]").forEach(btn=>btn.setAttribute("aria-pressed",String(btn.dataset.knowledgeImportMode===mode)));
      return;
    }
    if("knowledgeRefs" in data){
      const status=root.querySelector<HTMLElement>("[data-knowledge-source-status]");
      const repository=value("knowledge-github-url");
      if(status)status.textContent="Discovering GitHub branches and tags...";
      try{
        const refs=await listKnowledgeRefs(repository);
        const choice=root.querySelector<HTMLSelectElement>("#knowledge-discovered-ref");
        if(choice){
          choice.replaceChildren();
          const original=document.createElement("option");original.value="";original.textContent="Use ref from URL (default main)";choice.add(original);
          for(const ref of refs){const opt=document.createElement("option");opt.value=ref.name;opt.textContent=ref.kind+" · "+ref.name;choice.add(opt);}
          choice.dataset.forUrl=repository;
          choice.hidden=false;
        }
        if(status)status.textContent=refs.length+" branches/tags found. Choose a ref or use the ref from the URL.";
      }catch(e){if(status)status.textContent=String(e instanceof Error?e.message:e);}
      return;
    }
    if("knowledgeSync" in data || "knowledgeJson" in data){
      const status=root.querySelector<HTMLElement>("[data-knowledge-source-status]");
      const isJSON="knowledgeJson" in data;
      const url=value("knowledge-github-url");
      const selected=root.querySelector<HTMLSelectElement>("#knowledge-discovered-ref");
      const selectedRef=selected?.dataset.forUrl===url?selected.value:"";
      const json=value("knowledge-json-input");
      if(status)status.textContent=isJSON?"Validating JSON knowledge pack...":"Syncing GitHub knowledge pack...";
      try{
        const pack=isJSON?await importKnowledgeJSON(json):await syncKnowledge(url,selectedRef);
        await persistKnowledgeSource(pack);
        await syncRoles(state,{});
        state.knowledgePack=pack;
        resetWorkspace();
        const valid=new Set(pack.entries.map(e=>e.id));
        state.agentKnowledge=Object.fromEntries(Object.entries(state.agentKnowledge??{}).map(([agent,ids])=>[agent,ids.filter(id=>valid.has(id))]));
        if(!await persistTeam())return;
        render();
        const output=root.querySelector<HTMLElement>("[data-knowledge-source-status]");
        if(output)output.textContent=pack.entries.length+" documents imported from "+pack.id+" v"+pack.version;
      }catch(e){if(status)status.textContent=String(e instanceof Error?e.message:e);}
      return;
    }

    if(data.knowledgeRead){
      const pack=state.knowledgePack;
      if(!pack||!pack.entries.some(e=>e.id===data.knowledgeRead))return;
      openDocument(data.knowledgeRead);render();
      try{
        const body=await readKnowledgeEntry(pack,data.knowledgeRead);
        if(state.knowledgePack===pack)workspace.sources.set(data.knowledgeRead,body);
      }catch(e){
        if(state.knowledgePack===pack)workspace.errors.set(data.knowledgeRead,String(e instanceof Error?e.message:e));
      }
      if(page==="Engineering DNA"&&state.knowledgePack===pack)render();
      return;
    }
    if(data.knowledgeSelect){openDocument(data.knowledgeSelect);render();return;}
    if(data.knowledgeClose){closeDocument(data.knowledgeClose);render();return;}
    if("knowledgeBack" in data){workspace.active="";render();return;}
    if(data.knowledgeMode){
      if(!["Preview","Edit","Split"].includes(data.knowledgeMode))return;
      workspace.mode=data.knowledgeMode;render();return;
    }
    if("knowledgeProperties" in data){workspace.properties=!workspace.properties;render();return;}
    if("knowledgeDiscard" in data){workspace.edits.delete(workspace.active);render();return;}
    if(data.globalSave){
      const name=data.globalSave,content=el.closest("[data-global-document]")?.querySelector("textarea")?.value;
      if(content===undefined)return;
      try { await syncGlobalKnowledge(state,"DOCUMENT",{[name]:content}); }
      catch(error) { notify(String(error)); return; }
      workspace.globalEdits.delete(name);invalidateExecutionContextPreview();render();return;
    }
    if(data.globalRemove){workspace.removing=data.globalRemove;render();return;}
    if("globalKeep" in data){workspace.removing="";render();return;}
    if(data.globalDelete){
      try { await deleteGlobalDocument(state,data.globalDelete); }
      catch(error) { notify(String(error)); return; }
      workspace.globalEdits.delete(data.globalDelete);workspace.removing="";invalidateExecutionContextPreview();render();return;
    }
    if("knowledgeSave" in data){
      const pack=state.knowledgePack,id=workspace.active,content=workspace.edits.get(id);
      if(!pack||!pack.entries.some(e=>e.id===id)||content===undefined)return;
      const key=draftKey(pack,id);
      try { await syncGlobalKnowledge(state,"DRAFT",{[key]:content}); }
      catch(error) { notify(String(error)); return; }
      state.knowledgeDrafts??={};
      state.knowledgeDrafts[key]=content;
      workspace.edits.delete(id);
      render();return;
    }
    if("boardPrefix" in data){const p=getProject(page==="Projects"?detail:projectFilter);if(p){const answer=await askFields("Issue prefix",[{label:"Prefix (new issues only)",value:projectPrefix(p.id,p.name,p.issuePrefix)}]);const v=answer?.[0]??null;if(v!==null){try{p.issuePrefix=setProjectPrefix(v);if(await persistProjects())render()}catch(e){notify(String(e))}}}return;}
    if(data.boardView){page="Working";tab=data.boardView;detail="";render();return;}
    if("boardNew" in data){detail="new-issue:"+(statuses.find(s=>s===data.boardNew)||"TODO")+(data.boardObjective?":"+data.boardObjective:"");render();return;}
    if(data.boardId){detail=data.boardId;render();return;}
    if("boardClose" in data){detail="";render();return;}
    if("boardSave" in data){const title=value("issue-title"),status=statuses.find(s=>s===value("issue-status"));if(!title||!status||!getProject(projectFilter))return;const existing=issues().find(x=>x.id===detail&&x.project===projectFilter);const id=existing?.id||crypto.randomUUID();
      const idle=status==="IN_PROGRESS"||status==="IN_REVIEW"||status==="DONE"?"TODO":status;
      const selectedProject=getProject(projectFilter)!;
      if(reviewerIsAssignee(value("issue-assignee"),value("issue-reviewer"))){notify("Choose a reviewer other than the assignee: review must be independent.");return;}
      try{const saved=await saveIssue({id,revision:existing?.revision??0,issueKey:existing?.issueKey||projectPrefix(projectFilter,selectedProject.name,selectedProject.issuePrefix),project:projectFilter,createdAt:existing?.createdAt||new Date().toISOString(),comments:existing?.comments||[],title,description:value("issue-description"),status:idle,assignee:value("issue-assignee"),reviewer:value("issue-reviewer"),repository:existing?.repository||"",objective:value("issue-objective"),priority:priorities.find(p=>p===value("issue-priority"))||"NO_PRIORITY",workspacePolicy:value("issue-workspace-policy")==="CURRENT"?"CURRENT":"ISOLATED",commitPolicy:"NO_COMMITS",repositories:scopeIds(value("issue-repositories")),baseBranch:value("issue-base-branch")});detail="";reloadObjectives();render();if(idle!==status)moveIssue(saved.id,status,state);}catch(e){notify(String(e))}return;}
    if(data.switchProject){projectFilter=data.switchProject;detail="";if(page!=="Working")tab="";render();return;}
    if("clearRepo" in data){const name=detail==="CLAUDE"?"CLAUDE":"CODEX";consoles[name].dir="";keepRepository(consoleKey(name),"");render();return;}
    if("browseRepo" in data){const name=detail==="CLAUDE"?"CLAUDE":"CODEX";void browseRepository().then(dir=>{if(dir){consoles[name].dir=dir;keepRepository(consoleKey(name),dir);if(page==="Chat")render();}}).catch(e=>{consoles[name].error=String(e);render()});return;}
    if("currentRepo" in data){const name=detail==="CLAUDE"?"CLAUDE":"CODEX";void currentRepository().then(dir=>{if(!dir){notify("No Git repository found in the app working directory. Enter the local path.");return;}consoles[name].dir=dir;keepRepository(consoleKey(name),dir);if(page==="Chat")render();}).catch(e=>notify(String(e)));return;}
    if("reviewPrompt" in data){const c=consoles[detail==="CLAUDE"?"CLAUDE":"CODEX"];if(!c.dir.trim()){notify("Select a real repository directory before reviewing code.");return;}c.prompt="Review this repository without modifying files. Inspect the current branch, architecture, correctness, security, maintainability and tests. Report prioritized findings with file references and distinguish verified evidence from assumptions.";render();return;}
    if(data.reopenIssue){const issue=issues().find(i=>i.id===data.reopenIssue&&i.project===projectFilter);if(!issue)return;if(!await reopenIssue(issue.id))notify("Unable to reopen issue. Refresh and try again.");render();return;}
    if(data.issueCommand&&page==="Chat"&&detail.startsWith("issue:")){
      const field=root.querySelector<HTMLTextAreaElement>("#issue-chat-prompt");
      if(field){const query=issueSlashQuery(field.value,field.selectionStart);if(!query)return;const replacement=query[1]?"@"+query[1]+" /"+data.issueCommand+" ":"/"+data.issueCommand+" @";field.setRangeText(replacement,0,field.selectionEnd,"end");field.focus();field.dispatchEvent(new Event("input",{bubbles:true}));}return;
    }
    if(data.issueMention&&page==="Chat"&&detail.startsWith("issue:")){
      const field=root.querySelector<HTMLTextAreaElement>("#issue-chat-prompt");if(!field)return;
      const run=execution(detail.slice(6));if(![run?.assignee,run?.reviewer].some(p=>p?.username===data.issueMention))return;
      const query=issueMentionQuery(field.value,field.selectionStart);
      field.setRangeText("@"+data.issueMention+" ",query?field.selectionStart-query[1].length-1:field.selectionStart,field.selectionEnd,"end");issueChatDrafts.set(detail.slice(6),field.value);field.dispatchEvent(new Event("input",{bubbles:true}));field.focus();return;
    }
    if("issueSend" in data&&page==="Chat"&&detail.startsWith("issue:")){
      const id=detail.slice(6),issue=issues().find(i=>i.id===id&&(projectFilter==="all"||i.project===projectFilter)),run=execution(id),body=value("issue-chat-prompt").trim();
      if(!issue||issue.status==="DONE"||!run||run.phase==="ACCEPTED"||run.phase==="ACCEPTING"||!body||issueChatSending.has(id))return;
      if(tab&&tab!=="all"&&tab!==String(run.attempt)){notify("Select the current attempt before sending.");return;}
      const addressedCommand=/^@([a-z][a-z0-9_-]*)\s+(\/.*)$/i.exec(body);
      if(body.startsWith("/")||addressedCommand){
        issueCommandResults.set(id,inspectIssueCommand(run,addressedCommand?addressedCommand[2]+" @"+addressedCommand[1]:body));issueChatDrafts.delete(id);render();return;
      }
      issueCommandResults.delete(id);
      const handles=new Set(Array.from(body.toLowerCase().matchAll(/(?:^|[^\w@])@([a-z][a-z0-9_-]*)/g),m=>m[1]));
      const agentIds=[...new Set([run.assignee,run.reviewer].filter(p=>p?.id&&handles.has(p.username.toLowerCase())).map(p=>p.id))];
      issueChatDrafts.set(id,body);issueChatSending.add(id);render();
      const prior=issueChatRequests.get(id),request=prior?.body===body?prior:{body,id:crypto.randomUUID()};
      issueChatRequests.set(id,request);
      try{if(await commentIssue(id,body,request.id,{attempt:run.attempt,agentIds})){issueChatRequests.delete(id);if(issueChatDrafts.get(id)===body)issueChatDrafts.delete(id);}}finally{issueChatSending.delete(id);render();}return;
    }
    if(data.issueCommandDismiss!==undefined&&page==="Chat"&&detail.startsWith("issue:")){issueCommandResults.delete(detail.slice(6));render();return;}
    if(data.issueDeliveryRetry!==undefined&&page==="Chat"&&detail.startsWith("issue:")){
      const id=detail.slice(6),run=execution(id);
      if(run&&!run.active)await startIssue(id,state);
      render();return;
    }
    if((data.issueLoadEarlier!==undefined||data.issueConversationRetry!==undefined)&&page==="Chat"&&detail.startsWith("issue:")){
      const id=detail.slice(6),attempt=tab===""||tab==="all"?0:Number(tab),changed=()=>{if(page==="Chat"&&!modal)render()};
      if(data.issueConversationRetry!==undefined){retryIssueConversation(id,attempt,changed);return;}
      const transcript=root.querySelector<HTMLElement>(".chat-transcript"),height=transcript?.scrollHeight??0,top=transcript?.scrollTop??0;
      await loadEarlierMessages(id,attempt,changed);
      const after=root.querySelector<HTMLElement>(".chat-transcript");
      if(after&&transcript)after.scrollTop=top+(after.scrollHeight-height);
      return;
    }
    if(data.issueChat){const issue=issues().find(i=>i.id===data.issueChat&&(projectFilter==="all"||i.project===projectFilter));if(!issue||!execution(issue.id))return;page="Chat";detail="issue:"+issue.id;tab="";render();return;}
    if(data.agentChat){if(!profiles(state).some(a=>a.id===data.agentChat))return;page="Chat";detail="agent:"+data.agentChat;tab="";render();return;}
    if("agentBrowseRepo" in data){const id=detail.slice(6),project=projectFilter;if(conversation(id,project).running)return;void browseRepository().then(async dir=>{if(!dir)return;const conversationId=await ensureConversation(id,project),c=conversation(id,project);c.repositoryDir=dir;keepRepository(agentKey(id,project,conversationId),dir);render()}).catch(e=>{conversation(id,project).error=String(e);render()});return;}
    if("agentClearRepo" in data){const id=detail.slice(6),project=projectFilter,c=conversation(id,project);if(!c.running){c.repositoryDir=undefined;void ensureConversation(id,project).then(conversationId=>{keepRepository(agentKey(id,project,conversationId),"");render()}).catch(e=>{c.error=String(e);render()})}return;}
    if(data.conversationSelect&&page==="Chat"){
      const agent=data.conversationAgent||(detail.startsWith("agent:")?detail.slice(6):"");
      if(!agent||!profiles(state).some(a=>a.id===agent))return;
      if(detail!=="agent:"+agent){detail="agent:"+agent;tab="";}
      selectConversation(agent,projectFilter,data.conversationSelect,()=>{if(page==="Chat"&&!modal)render()});return;
    }
    if("newConversation" in data&&page==="Chat"&&detail.startsWith("agent:")){const id=detail.slice(6);void newConversation(id,projectFilter,()=>{if(page==="Chat"&&detail==="agent:"+id&&!modal)render()});return;}
    if(data.conversationAction&&data.conversationId&&page==="Chat"){
      const id=data.conversationAgent||(detail.startsWith("agent:")?detail.slice(6):""),project=projectFilter,again=()=>{if(page==="Chat"&&!modal)render()};
      if(!id)return;
      if(data.conversationAction==="rename"){thread(id,project).renaming=data.conversationId;render();root.querySelector<HTMLInputElement>("[data-conversation-rename]")?.focus();return;}
      if(data.conversationAction==="archive"){void archiveThread(id,project,data.conversationId,again);return;}
      if(data.conversationAction==="restore"){void restoreThread(id,project,data.conversationId,again);return;}
      if(data.conversationAction==="delete"){
        const selected=thread(id,project).list.find(c=>c.id===data.conversationId);
        if(!selected)return;
        if(await confirmAction('Permanently delete "'+selected.title+'"? Local chat messages and their recorded usage will be removed. This cannot be undone. Issue history and native provider logs are not deleted.',"Delete")){
          try{await deleteThread(id,project,selected.id,again)}catch(error){notify(String(error))}
          el.closest("details")?.removeAttribute("open");
        }
        return;
      }
      return;
    }
    if(data.sideDismiss&&page==="Chat"&&detail.startsWith("agent:")){dismissSide(detail.slice(6),projectFilter,data.sideDismiss);render();return;}
    if("chatAttach" in data&&page==="Chat"&&detail.startsWith("agent:")){root.querySelector<HTMLInputElement>("input[data-chat-file]")?.click();return;}
    if(data.attachmentRemove&&page==="Chat"&&detail.startsWith("agent:")){removeAttachment(agentDraftKey(detail.slice(6),projectFilter),data.attachmentRemove);render();root.querySelector<HTMLTextAreaElement>("#agent-chat-prompt")?.focus();return;}
    if(data.directCommand&&page==="Chat"&&detail.startsWith("agent:")){
      const field=root.querySelector<HTMLTextAreaElement>("#agent-chat-prompt");
      if(field){field.value="/"+data.directCommand+" ";field.focus();field.dispatchEvent(new Event("input",{bubbles:true}));}return;
    }
    if(data.decisionSubmit||data.decisionSkip){
      const name=el.closest<HTMLElement>("[data-chat-live]")?.dataset.chatLive;
      if(name)void respondDecision(name,(data.decisionSubmit||data.decisionSkip)!,data.decisionSubmit?"accept":"decline",()=>{const s=liveState(name);if(page==="Chat"&&s)updateChatStream(root,name,s.output,s.activity,s.blocks,s.harness)});
      return;
    }
    if(data.permissionRequest&&data.permissionOption){
      const name=el.closest<HTMLElement>("[data-chat-live]")?.dataset.chatLive;
      if(name)void respondPermission(name,data.permissionRequest,data.permissionOption,()=>{const s=liveState(name);if(page==="Chat"&&s)updateChatStream(root,name,s.output,s.activity,s.blocks,s.harness)});
      return;
    }
    if("agentSend" in data){const id=detail.slice(6);void sendAgentChat(state,id,value("agent-chat-prompt"),()=>{window.dispatchEvent(new Event("ae:daily-chat"));if(page==="Chat"&&detail==="agent:"+id)render()},projectFilter);return;}
    if("agentStop" in data){void stopAgentChat(detail.slice(6),projectFilter);return;}
    if(data.harness){detail=detail===data.harness?"":data.harness;if(page==="Team"&&profiles(state).some(a=>a.id===data.harness)){tab="Knowledge Graph";}render();return;}
    if(data.runPrompt||data.stopPrompt||data.terminal){
      const name=(data.runPrompt||data.stopPrompt||data.terminal) as Agent;
      const c=consoles[name];c.dir=value("console-dir");if(!c.running)c.prompt=value("console-prompt");
      if(data.terminal&&!c.dir){notify("Choose a working directory first.");return;}
      const pending=data.runPrompt?runPrompt(name):data.stopPrompt?stopPrompt(name):openTerminal(name);
      render();void pending.catch(e=>{c.error=String(e)}).finally(()=>{window.dispatchEvent(new Event("ae:daily-chat"));if(page==="Chat"&&(detail||"CODEX")===name&&!modal)render()});return;
    }
    if(data.installAdapter){
      const name=data.installAdapter as Agent;
      if(data.consent){modal=adapterConsentModal+name;render();return;}
      startAdapterInstall(name,false);return;
    }
    if(data.adapterConfirm){
      const name=data.adapterConfirm as Agent;
      modal="";startAdapterInstall(name,true);return;
    }
    if("rescan" in data || data.checkAgent){
      const pending=data.checkAgent ? scanAgent(data.checkAgent as Agent,value("agent-path-"+data.checkAgent)) : scanAgents();
      render(); void pending.then(()=>{syncStatus();if(page==="Team" && tab!=="Roles" && !modal)render();else if(page==="Overview"&&!modal)render();});return;
    }
    if(data.page)openPage(data.page,data.pageTab||(data.page==="Working"&&el.closest(".app-rail")?workingTab:""));
    else if(data.project){page="Projects";projectFilter=data.project;detail=data.project;tab="General";}
    else if("back" in data){detail="";tab="";}
    else if(data.tab){if(page==="Engineering DNA"){workspace.active="";workspace.query="";workspace.kind="All";workspace.load="All";}if(/^Knowledge (Graph|Timeline|Documents|Context)$/.test(data.tab))tab=data.tab;else{tab=data.tab;detail="";}}
    else if(data.open)modal=data.open;
    else if("cancel" in data)modal="";
    else if("create" in data){
      const name=value("new-name"),id=crypto.randomUUID?.() || `${Date.now()}-${Math.random().toString(36).slice(2)}`;
      if(modal!=="repo"&&!name){notify("Name is required.");return;}
      if(modal==="repo"&&!value("new-repo")&&!name){notify("Select a repository or enter a path.");return;}
      if(modal==="project"){state.projects.push({id,name,description:value("new-description"),repos:[],knowledge:{}});page="Projects";projectFilter=id;detail=id;}
      else if(modal==="repo"&&project){let repoID=value("new-repo");if(!repoID&&name){let repo=state.repos.find((r)=>r.path===name);if(!repo){repo={id,name:name.split("/").filter(Boolean).pop()||name,path:name};state.repos.push(repo)}repoID=repo.id;}if(repoID&&!project.repos.includes(repoID))project.repos.push(repoID);}
      else if(modal==="role"){const taken=roleNamed(state.roles,name);if(taken){notify(taken===name?"Role already exists.":"Role already exists as "+taken+".");return;}
      if(["__proto__","constructor","prototype"].includes(name)){notify("Invalid role name.");return;}try { const instructions=value("new-description"); await syncRoles(state,{[name]:instructions}); state.roles[name]=instructions; roleSelected=name; detail="role-detail"; } catch(error) { notify(String(error)); return; }}
      if((modal==="project"||modal==="repo")&&!await persistProjects()){
        if(modal==="project") state.projects = state.projects.filter(project => project.id !== id);
        return;
      }
      modal="";
    }
    else if(data.projectUnlinkFolder&&project){
      const folder=data.projectUnlinkFolder;
      const keep=new Set(Object.entries(project.sources??{}).filter(([path])=>path!==folder).flatMap(([,list])=>list));
      const drop=(project.sources?.[folder]??[]).filter(id=>!keep.has(id));
      const noun=drop.length===1?"repository":"repositories";
      if(!await confirmAction(`Unlink ${drop.length} ${noun} found in ${folder} from this project? Nothing is deleted from disk.`,"Unlink"))return;
      project.repos=project.repos.filter(id=>!drop.includes(id));
      delete project.sources?.[folder];
      if(!await persistProjects())return;
    }
    else if(data.unlink&&project){project.repos=project.repos.filter((id)=>id!==data.unlink);for(const path of Object.keys(project.sources??{})){project.sources![path]=project.sources![path].filter(id=>id!==data.unlink);}if(!await persistProjects())return;}
    else if("saveRole" in data){if(roleReadOnly(state,roleSelected))return;try{const instructions=value("role-knowledge");await syncRoles(state,{[roleSelected]:instructions});state.roles[roleSelected]=instructions;}catch(error){notify(String(error));return;}}
    else if("saveBudget" in data){try{await syncDesktopSettings(state,{budgetCents:budgetCentsFrom(value("budget")),budgetEnforcement:value("budget-enforcement")==="HARD"?"HARD":"WARN",nativeProfile:state.settings.nativeProfile??"NATIVE",knowledgeLoading:state.settings.knowledgeLoading??"MANIFEST_FIRST"},true);}catch(error){const field=document.getElementById("budget"),note=document.getElementById("budget-error");if(!field||!note){notify(String(error));return;}field.setAttribute("aria-invalid","true");note.textContent="Not saved. "+String(error).replace(/^Error:\s*/,"");note.hidden=false;field.focus();return;}}
    else if("saveRuntime" in data){try{await syncDesktopSettings(state,{...state.settings,knowledgeLoading:value("knowledge-loading")==="FULL_BOOTSTRAP"?"FULL_BOOTSTRAP":"MANIFEST_FIRST"},true);}catch(error){notify(String(error));return;}}
    else if("saveIsolation" in data){await saveIsolation();}
    else if("resetIsolation" in data){resetIsolationDraft();}
    else if("saveProfile" in data){try{await syncDesktopSettings(state,{...state.settings,nativeProfile:value("native-profile")==="LEAN"?"LEAN":"NATIVE"},true);}catch(error){notify(String(error));return;}}
    else return;
    render();
  });
  document.addEventListener("pointerdown",event=>{const menu=root.querySelector<HTMLDetailsElement>(".project-switcher[open]");if(menu&&event.target instanceof Node&&!menu.contains(event.target))menu.open=false;});
  root.addEventListener("keydown",event=>{if((event.key==="Enter"||event.key===" ")&&event.target instanceof Element&&toggleKnowledgeGroup(event.target,ctx)){event.preventDefault();return;}if(event.key==="Escape"&&!event.defaultPrevented){const dialogClose=root.querySelector<HTMLElement>('[role="dialog"][aria-modal="true"] [data-board-close]');if(dialogClose){event.preventDefault();dialogClose.click();return;}const menu=root.querySelector<HTMLDetailsElement>(".project-switcher[open]");if(menu){menu.open=false;menu.querySelector("summary")?.focus();}}});
  root.addEventListener("input",event=>{
    const field=event.target;
    if(!(field instanceof HTMLInputElement)||!field.dataset.decisionField)return;
    const card=field.closest<HTMLElement>("[data-decision-id]"),name=field.closest<HTMLElement>("[data-chat-live]")?.dataset.chatLive;
    if(!card||!name)return;
    const block=editDecisionField(name,card.dataset.decisionId!,field.dataset.decisionField,field.dataset.decisionValue??field.value,field.checked||(field.type!=="checkbox"&&field.type!=="radio"));
    const submit=card.querySelector<HTMLButtonElement>("[data-decision-submit]");
    if(block&&submit)submit.disabled=!decisionAnswerable(block);
  });
  root.addEventListener("input",event=>{if(event.target instanceof HTMLTextAreaElement&&event.target.closest(".chat-input-row"))resizeChatPrompt(event.target);});
  // Files reach a direct conversation's composer by the attach button, a
  // paste or a drop; they wait there until the message is sent.
  const attachToChat=(files:File[])=>{
    if(page!=="Chat"||!detail.startsWith("agent:")||!files.length)return;
    const id=detail.slice(6),project=projectFilter;
    void addAttachments(agentDraftKey(id,project),files).then(problem=>{
      if(problem)notify(problem);
      if(page==="Chat"&&detail==="agent:"+id){render();root.querySelector<HTMLTextAreaElement>("#agent-chat-prompt")?.focus();}
    });
  };
  // toggle does not bubble: listen in the capture phase.
  root.addEventListener("toggle",event=>{const d=event.target;if(d instanceof HTMLDetailsElement&&d.dataset.commandKey){if(d.open)expandedCommandOutputs.add(d.dataset.commandKey);else expandedCommandOutputs.delete(d.dataset.commandKey);}},true);
  root.addEventListener("change",event=>{const field=event.target;if(field instanceof HTMLInputElement&&field.hasAttribute("data-chat-file")){attachToChat(Array.from(field.files??[]));field.value="";}});
  root.addEventListener("paste",event=>{
    if(!(event.target instanceof HTMLTextAreaElement)||event.target.id!=="agent-chat-prompt")return;
    const files=Array.from(event.clipboardData?.files??[]);
    if(!files.length)return;
    if(!event.clipboardData?.getData("text/plain"))event.preventDefault();
    attachToChat(files);
  });
  root.addEventListener("dragover",event=>{if(page==="Chat"&&detail.startsWith("agent:")&&event.dataTransfer?.types.includes("Files")&&event.target instanceof Element&&event.target.closest(".direct-chat")){event.preventDefault();event.target.closest(".direct-chat")?.classList.add("chat-dropping");}});
  root.addEventListener("dragleave",event=>{if(event.target instanceof Element&&event.target.classList.contains("direct-chat"))event.target.classList.remove("chat-dropping");});
  root.addEventListener("drop",event=>{
    if(!(event.target instanceof Element))return;
    const chat=event.target.closest(".direct-chat");
    if(!chat||page!=="Chat"||!detail.startsWith("agent:")||!event.dataTransfer?.files.length)return;
    event.preventDefault();chat.classList.remove("chat-dropping");
    attachToChat(Array.from(event.dataTransfer.files));
  });
  root.addEventListener("input",event=>{if(page==="Chat"&&detail.startsWith("agent:")&&event.target instanceof HTMLTextAreaElement&&event.target.id==="agent-chat-prompt"){agentChatDrafts.set(agentDraftKey(detail.slice(6),projectFilter),event.target.value);const options=root.querySelector("#direct-command-options");if(options)options.innerHTML=renderDirectCommands(detail.slice(6),projectFilter,event.target.value);}});
  root.addEventListener("input",event=>{if(page==="Chat"&&detail.startsWith("issue:")&&event.target instanceof HTMLTextAreaElement&&event.target.id==="issue-chat-prompt"){const field=event.target;issueChatDrafts.set(detail.slice(6),field.value);const options=root.querySelector("#issue-mention-options");if(options)options.innerHTML=renderIssueMentions(detail.slice(6),field.value,field.selectionStart);}});
  root.addEventListener("keydown",event=>{
    const field=event.target;
    if(!(field instanceof HTMLInputElement)||!field.hasAttribute("data-conversation-rename")||event.isComposing||page!=="Chat"||!detail.startsWith("agent:"))return;
    const id=detail.slice(6),project=projectFilter,again=()=>{if(page==="Chat"&&detail==="agent:"+id&&!modal)render()};
    if(event.key==="Escape"){event.preventDefault();thread(id,project).renaming=undefined;render();return;}
    if(event.key==="Enter"){event.preventDefault();void renameThread(id,project,field.dataset.conversationRename!,field.value,again);}
  });
  root.addEventListener("keydown",event=>{
    if(event.isComposing||event.shiftKey||!(event.target instanceof HTMLTextAreaElement))return;
    const field=event.target;
    if(field.id==="issue-chat-prompt"||field.id==="agent-chat-prompt"){
      const options=root.querySelector<HTMLElement>(field.id==="issue-chat-prompt"?"#issue-mention-options":"#direct-command-options");
      const buttons=Array.from(options?.querySelectorAll<HTMLButtonElement>("button")??[]);
      if(buttons.length){
        const selected=Math.max(0,buttons.findIndex(b=>b.getAttribute("aria-selected")==="true"));
        if(event.key==="ArrowDown"||event.key==="ArrowUp"){event.preventDefault();const next=(selected+(event.key==="ArrowDown"?1:-1)+buttons.length)%buttons.length;buttons.forEach((b,i)=>b.setAttribute("aria-selected",String(i===next)));buttons[next].scrollIntoView({block:"nearest"});return;}
        if(event.key==="Escape"){event.preventDefault();if(options)options.innerHTML="";return;}
        // A command typed in full is sent by Enter; otherwise Enter or Tab completes it.
        const exact=field.id==="agent-chat-prompt"&&field.value.trim()==="/"+(buttons[selected].dataset.directCommand??"");
        if((event.key==="Enter"&&!exact)||(event.key==="Tab"&&field.id==="agent-chat-prompt")){event.preventDefault();buttons[selected].click();return;}
      }
    }
    if(event.key==="Enter"&&["console-prompt","agent-chat-prompt","issue-chat-prompt"].includes(field.id)){event.preventDefault();root.querySelector<HTMLButtonElement>(field.id==="issue-chat-prompt"?"[data-issue-send]":field.id==="agent-chat-prompt"?"[data-agent-send]":"[data-run-prompt]")?.click();}
  });

  root.addEventListener("keydown",(event)=>{if(event.key==="Enter"&&event.target instanceof HTMLInputElement&&event.target.hasAttribute("data-project-tag-entry")){event.preventDefault();event.target.closest("[data-project-tags]")?.querySelector<HTMLButtonElement>("[data-project-tag-add]")?.click();}});
  root.addEventListener("input",(event)=>{
    if(event.target instanceof HTMLInputElement&&event.target.hasAttribute("data-project-tag-entry"))event.target.setCustomValidity("");
    if(page==="Projects"&&event.target instanceof HTMLInputElement&&event.target.id==="project-search"){const query=event.target.value.toLowerCase();root.querySelectorAll<HTMLElement>("[data-project-row]").forEach(row=>{row.hidden=!(row.textContent||"").toLowerCase().includes(query);});return;}
    if(page==="Engineering DNA"&&event.target instanceof HTMLTextAreaElement&&event.target.dataset.globalEdit){
      workspace.globalEdits.set(event.target.dataset.globalEdit,event.target.value);return;
    }
    if(page==="Engineering DNA"&&event.target instanceof HTMLTextAreaElement&&event.target.id==="knowledge-markdown"){
      if(!workspace.active)return;
      workspace.edits.set(workspace.active,event.target.value);
      const preview=root.querySelector<HTMLElement>("#knowledge-preview");
      if(preview)preview.innerHTML=markdown(event.target.value);
      const status=root.querySelector<HTMLElement>("[data-knowledge-editor-status]");
      if(status)status.textContent="Unsaved changes";
      root.querySelector<HTMLButtonElement>("[data-knowledge-save]")?.removeAttribute("disabled");
      root.querySelector<HTMLButtonElement>("[data-knowledge-discard]")?.removeAttribute("disabled");
      return;
    }
    if(page==="Engineering DNA"&&event.target instanceof HTMLInputElement&&event.target.id==="knowledge-search"){
      workspace.query=event.target.value.toLowerCase();filterRows(root);return;
    }
    if(page!=="Chat"||!(event.target instanceof HTMLInputElement||event.target instanceof HTMLTextAreaElement))return;const c=consoles[detail==="CLAUDE"?"CLAUDE":"CODEX"];if(c.running)return;if(event.target.id==="console-dir")c.dir=event.target.value;if(event.target.id==="console-prompt")c.prompt=event.target.value;});
  root.addEventListener("change",event=>{
    const field=event.target;
    if(page!=="Settings"||!(field instanceof HTMLInputElement))return;
    if(field.hasAttribute("data-isolation-mode")){chooseIsolationMode(field.value);render();}
    else if(field.hasAttribute("data-isolation-lever")){toggleIsolationLever(field.value,field.checked);render();}
    else if(field.hasAttribute("data-exclusion-policy")){void saveLaunchPolicy({requireExclusions:field.checked}).then(render);}
    else if(field.hasAttribute("data-inline-knowledge")){void saveLaunchPolicy({inlineChatKnowledge:field.checked}).then(render);}
  });
  root.addEventListener("change",async (event)=>{const field=event.target;if(page==="Chat"&&detail.startsWith("issue:")&&field instanceof HTMLSelectElement&&field.id==="issue-chat-attempt"){tab=field.value;render();return;}if(page==="Team"&&field instanceof HTMLSelectElement&&(field.id==="new-agent-harness"||field.id==="profile-harness")){syncModelFields(root,true);loadVisibleModels();return;}if(page==="Chat"&&field instanceof HTMLInputElement&&field.id==="console-dir"){keepRepository(consoleKey(detail==="CLAUDE"?"CLAUDE":"CODEX"),field.value.trim());return;}if(page==="Projects"&&field instanceof HTMLInputElement&&field.dataset.projectTool){const p=getProject(detail);if(p){p.tools??={};const name=field.dataset.projectTool;p.tools[name]={enabled:field.checked,notes:p.tools[name]?.notes||""};await persistProjects();}return;}if(page==="Working"&&field instanceof HTMLInputElement&&field.id==="issue-objective"){
      if(!detail||detail.startsWith("new-issue:"))return;
      try{await setIssueObjective(Number(detail),Number(field.value));}catch(e){notify("Could not change the objective. "+String(e));}
      await reloadBoard();return;
    }if(page==="Working"&&(field instanceof HTMLInputElement||field instanceof HTMLTextAreaElement||field instanceof HTMLSelectElement)){const issue=issues().find(x=>x.id===detail&&x.project===projectFilter);const keys={"issue-title":"title","issue-description":"description","issue-status":"status","issue-assignee":"assignee","issue-reviewer":"reviewer","issue-repo":"repository","issue-priority":"priority","issue-workspace-policy":"workspacePolicy","issue-base-branch":"baseBranch","issue-repositories":"repositories"} as const;const key=keys[field.id as keyof typeof keys];if(issue&&key){const status=root.querySelector<HTMLElement>(".mc-save-status");try{if(key==="title"&&!field.value.trim())throw new Error("Title is required");
      if(key==="status"){const next=statuses.find(s=>s===field.value);if(!next)throw new Error("Invalid status");queueMicrotask(()=>moveIssue(issue.id,next,state));if(status)status.textContent="";return;}
      if((key==="assignee"||key==="reviewer")&&execution(issue.id)?.active)throw new Error("Stop the execution before changing agents.");
      if(field.value&&((key==="assignee"&&field.value===issue.reviewer)||(key==="reviewer"&&field.value===issue.assignee)))throw new Error("Choose a reviewer other than the assignee: review must be independent.");
      await saveIssue({...issue,...(key==="repositories"?{repositories:scopeIds(field.value)}:{[key]:field.value}),...(key==="workspacePolicy"?{commitPolicy:"NO_COMMITS"}:{})});if(status)status.textContent="";if(key==="title"){const heading=root.querySelector(".mc-detail-toolbar strong");if(heading)heading.textContent=field.value}}catch(e){if(status)status.textContent=String(e);field.value=key==="repositories"?(issue.repositories??[]).join(","):issue[key]||""}return;}}


    if(page==="Engineering DNA"&&event.target instanceof HTMLSelectElement){
      if(event.target.id==="knowledge-kind-filter"){workspace.kind=event.target.value;filterRows(root);return;}
      if(event.target.id==="knowledge-load-filter"){workspace.load=event.target.value;filterRows(root);return;}
    }
    if(page==="Team"&&event.target instanceof HTMLInputElement&&event.target.dataset.agentKnowledgeGroup!==undefined){
      const agent=profiles(state).find(a=>a.id===detail),pack=state.knowledgePack,groupID=event.target.dataset.agentKnowledgeGroup;
      if(!agent||!pack||!pack.groups?.some(g=>g.id===groupID))return;
      state.agentKnowledgeGroups??={};
      const selected=new Set(state.agentKnowledgeGroups[detail]??[]);
      if(event.target.checked)selected.add(groupID);else selected.delete(groupID);
      state.agentKnowledgeGroups[detail]=[...selected];
      if(!await persistTeam([detail]))return;
      render();
      return;
    }
    const el=event.target as HTMLInputElement;
    if(el instanceof HTMLInputElement&&el.dataset.agentLanguage!==undefined&&page==="Team"){
      const agent=profiles(state).find(a=>a.id===detail);
      const pack=state.knowledgePack;
      if(!agent||!pack)return;
      const lang=el.dataset.agentLanguage.toLowerCase();
      state.agentLanguages??={};
      const next=new Set(state.agentLanguages[detail]??[]);
      if(el.checked)next.add(lang);else next.delete(lang);
      state.agentLanguages[detail]=[...next];
      state.agentKnowledge??={};
      state.agentKnowledge[detail]=(state.agentKnowledge[detail]??[]).filter(id=>{
        const entry=pack.entries.find(e=>e.id===id);
        return entry&&knowledgeApplicable(entry,agent.role,state.agentLanguages![detail]);
      });
      if(!await persistTeam([detail]))return;
      render();
      return;
    }
    if(el.id!=="role-select")return;
    roleSelected=el.value;
    render();
  });

  render();
  initIssueRuntime(()=>{if(page==="Overview"&&root.querySelector(".overview-command")){syncStatus();syncOwnerAttention(root);return;}if((page==="Usage & Cost"||page==="Overview"||(page==="Chat"&&detail.startsWith("issue:")))&&!modal)render();});
  void scanAgents().then(()=>{syncStatus();if((page==="Overview"||page==="Chat"||page==="Team"&&tab!=="Roles")&&!modal)render();});
  void loadChatUsage().then(syncStatus);
}

