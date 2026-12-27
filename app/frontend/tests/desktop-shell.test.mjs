import assert from "node:assert/strict";
import {boot,cleanup,defaultBackend,settle} from "./harness/app-harness.mjs";

const backend=defaultBackend();
try {
 const app=await boot(backend);
 const nav=()=>app.doc.querySelector(".app-rail");
 const selected=()=>nav().querySelector('[aria-current="page"]');
 const page=async(name)=>app.click('.app-rail [data-page="'+name+'"]');

 assert.equal(nav().querySelectorAll(".rail-item").length,13,"only visible primary destinations share one navigation");
 assert.equal(nav().querySelectorAll('[aria-current="page"]').length,1);
 assert.equal(selected().dataset.page,"Overview");
 assert.equal(app.doc.querySelector(".section-sidebar"),null,"simple pages do not allocate a context sidebar");
 const primaryToggle=app.doc.querySelector(".app-rail .primary-nav-toggle");
 assert.ok(primaryToggle);
 assert.equal(app.doc.querySelector(".antra-titlebar .shell-brand"),null);
 assert.equal(app.doc.querySelector(".antra-titlebar .primary-nav-toggle"),null);
 primaryToggle.click();
 assert.equal(primaryToggle.getAttribute("aria-expanded"),"false");
 assert.ok(app.doc.querySelector(".desktop-shell.primary-nav-collapsed"));
 // Collapsed navigation is icon-only; every item names itself in a tooltip.
 const railItems=[...nav().querySelectorAll(".rail-item")];
 assert.ok(railItems.every(el=>el.dataset.tooltip||el.getAttribute("aria-label")),"collapsed items keep an accessible name");
 railItems[1].dispatchEvent(new app.w.MouseEvent("pointerover",{bubbles:true}));
 const tip=app.doc.querySelector(".shell-tooltip");
 assert.ok(tip&&!tip.hidden,"collapsed navigation shows a tooltip");
 assert.equal(tip.textContent,railItems[1].dataset.tooltip);
 primaryToggle.click();
 assert.equal(primaryToggle.getAttribute("aria-expanded"),"true");
 const resize=app.doc.querySelector(".primary-resize-handle");
 assert.ok(resize,"primary navigation is resizable");
 assert.equal(resize.getAttribute("role"),"separator");

 // No harness indicators in the navigation; status lives in the status bar.
 assert.equal(app.doc.querySelector(".primary-nav-foot"),null);
 assert.equal(app.doc.querySelector(".app-rail .harness-indicator"),null);
 const bar=app.doc.querySelector("footer.app-statusbar");
 assert.ok(bar,"global status bar is present");
 assert.equal(bar.closest(".desktop-shell"),null,"the status bar sits below the shell, not over content");
 const runtime=bar.querySelector("[data-status-runtime]");
 assert.ok(runtime);assert.match(runtime.textContent,/2\/2 harnesses ready/,"scanned harness state, not an assumed one");
 assert.match(runtime.getAttribute("title"),/Claude Code.*Codex|Codex.*Claude Code/s);
 assert.equal(runtime.dataset.pageTab,"Harnesses");
 assert.match(bar.querySelector("[data-status-executions]").textContent,/0 active executions/);
 assert.equal(bar.querySelector("[data-status-waiting]"),null,"nothing is waiting, so nothing is shown");
 assert.equal(bar.querySelector("[data-status-branch]"),null,"no branch is shown before a checkout is read");
 assert.match(bar.querySelector("[data-status-usage]").textContent,/No issue usage recorded/);
 await app.click("footer.app-statusbar [data-status-runtime]");
 assert.equal(selected().dataset.page,"Team");
 assert.equal(app.doc.querySelector('.desk-team-tabs [data-tab="Harnesses"]').getAttribute("aria-pressed"),"true","status bar opens Agents → Harnesses");
 await page("Overview");

 await app.click('[data-switch-project="1"]');
 await page("Overview");
 assert.equal(selected().dataset.page,"Overview");
 for(const hidden of ["Today","Context Handoff","Playbooks","Runtime Control","Backlog","Objectives"]) assert.equal(app.doc.querySelector('.app-rail [data-page="'+hidden+'"]'),null);
 assert.equal(app.doc.querySelector(".section-sidebar"),null);
 assert.equal(app.doc.querySelector(".antra-titlebar [data-home-issue]"),null,"titlebar has no issue action");
 assert.equal(app.doc.querySelectorAll(".antra-titlebar button").length,1,"only search remains in titlebar");
 await page("Working");
 await app.click(".desk-work-head [data-board-new]");
 assert.ok(app.doc.querySelector(".wk-issue-composer"),"Working action mounts the real, existing New Issue composer");
 assert.equal(backend.calls["IssueRuntime.SaveWorkingIssue"]??0,0,"opening the composer does not create an issue");
 assert.equal(backend.calls["IssueRuntime.StartIssue"]??0,0,"opening the composer does not start execution");

 assert.equal(app.doc.querySelector('.app-rail [data-board-view="Backlog"]'),null);
 await page("Working");
 assert.equal(selected().dataset.page,"Working");

 await page("Chat");
 assert.ok(app.doc.querySelector(".chat-context-sidebar"),"chat retains its conversation navigation");
 const contextToggle=app.doc.querySelector(".section-sidebar .sidebar-toggle");
 contextToggle.click();
 assert.equal(app.doc.querySelector(".section-sidebar").hidden,true);
 assert.equal(contextToggle.getAttribute("aria-expanded"),"false");
 contextToggle.click();
 assert.equal(app.doc.querySelector(".section-sidebar").hidden,false);
 assert.ok(app.doc.querySelector(".sidebar-resize-handle"));

 await page("Team");
 assert.ok(app.doc.querySelector('.desk-team-tabs [data-tab="Agents"]'));
 await app.click('.desk-team-tabs [data-tab="Roles"]');
 assert.ok(app.doc.querySelector(".team-view"));
 await page("Engineering DNA");
 assert.ok(app.doc.querySelector(".section-sidebar"));
 await page("Workspace");
 assert.equal(app.doc.querySelector(".section-sidebar"),null);
 assert.ok(app.doc.querySelector(".workspace-view"));
 await page("Execution Tracer");
 assert.ok(app.doc.querySelector("#trace-root"));
 assert.equal(app.doc.querySelector(".section-sidebar"),null);

 // The breadcrumb follows the navigation sections and never repeats a name.
 const crumbs=()=>[...app.doc.querySelector(".app-breadcrumb").childNodes].filter(n=>n.nodeType===3).map(n=>n.textContent);
 for(const [name,trail] of [["Overview",["Workspace","Overview"]],["Workspace",["Workspace"]],["Pull Requests",["Workspace","Pull Requests"]],["Team",["People","Agents"]],["Sessions",["Operations","Executions"]],["Usage & Cost",["Operations","Usage & Cost"]],["Settings",["Manage","Settings"]],["Projects",["Manage","Projects"]]]){
  await page(name);
  assert.deepEqual(crumbs(),trail,name+" breadcrumb");
 }
 await page("Engineering DNA");
 assert.deepEqual(crumbs(),["Context","Knowledge","Overview"]);

 await settle(10);
 assert.equal(backend.calls["IssueRuntime.StartIssue"]??0,0,"navigation must not start paid inference");
} finally {
 await cleanup();
}
