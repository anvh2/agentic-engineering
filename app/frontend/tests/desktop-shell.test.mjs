import assert from "node:assert/strict";
import {boot,cleanup,defaultBackend,settle} from "./harness/app-harness.mjs";

const backend=defaultBackend();
try {
 const app=await boot(backend);
 const nav=()=>app.doc.querySelector(".app-rail");
 const selected=()=>nav().querySelector('[aria-current="page"]');
 const page=async(name)=>app.click('.app-rail [data-page="'+name+'"]');

 assert.equal(nav().querySelectorAll(".rail-item").length,17,"all primary destinations share one navigation");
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
 primaryToggle.click();
 assert.equal(primaryToggle.getAttribute("aria-expanded"),"true");

 await app.click('[data-switch-project="1"]');
 await page("Today");
 assert.equal(selected().dataset.page,"Today");
 assert.equal(app.doc.querySelector(".section-sidebar"),null);
 assert.equal(app.doc.querySelector(".antra-titlebar [data-home-issue]"),null,"titlebar has no issue action");
 assert.equal(app.doc.querySelectorAll(".antra-titlebar button").length,1,"only search remains in titlebar");
 await page("Objectives");
 await app.click(".desk-page-head [data-board-new]");
 assert.ok(app.doc.querySelector(".wk-issue-composer"),"Working action mounts the real, existing New Issue composer");
 assert.equal(backend.calls["IssueRuntime.SaveWorkingIssue"]??0,0,"opening the composer does not create an issue");
 assert.equal(backend.calls["IssueRuntime.StartIssue"]??0,0,"opening the composer does not start execution");

 await app.click('.app-rail [data-board-view="Backlog"]');
 assert.equal(selected().dataset.boardView,"Backlog");
 await page("Objectives");
 assert.equal(selected().dataset.page,"Objectives");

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

 await settle(10);
 assert.equal(backend.calls["IssueRuntime.StartIssue"]??0,0,"navigation must not start paid inference");
} finally {
 await cleanup();
}
