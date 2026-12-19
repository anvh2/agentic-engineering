// UI to backend: the Native harness panel reads, saves and re-reads the real
// settings, and nothing else that saves settings resets them.
import assert from "node:assert/strict";
import {test,after} from "node:test";
import {boot,cleanup,settle} from "../harness/app-harness.mjs";
import {startGoBackend,realBackend} from "./go-bridge.mjs";

const go=await startGoBackend();
after(async()=>{await go.stop();await cleanup();});

const view=async harness=>go.call("IssueRuntime","NativeHarnessSettings",[harness]);
const stored=async()=>(await go.call("IssueRuntime","Settings",[])).metadata.desktop;

test("the Settings page reads, saves and keeps the native harness choices", async()=>{
 const {backend}=realBackend(go,{});
 const app=await boot(backend);
 const q=s=>app.doc.querySelector(s);
 const change=async(el)=>{el.dispatchEvent(new app.w.Event("change",{bubbles:true}));await settle(150);};

 await app.click('[data-page="Settings"]');
 await settle(150);

 // A fresh install shows Optimized and STRICT/1, the behavior before the choice existed.
 assert.ok(q("[data-lever]"),"the levers are listed");
 assert.ok(q('[data-isolation-mode][value="OPTIMIZED"]').checked);
 assert.match(app.doc.body.textContent,/NATIVE\+isolation:STRICT\/1/);
 assert.ok(q("[data-save-isolation]").disabled,"nothing to save yet");
 assert.equal((await stored()).claude_isolation??"","" ,"nothing is written until the Owner chooses");

 // Choose Native defaults and save.
 const radio=q('[data-isolation-mode][value="NATIVE_DEFAULTS"]');
 radio.checked=true;await change(radio);
 assert.ok(!q("[data-save-isolation]").disabled);
 await app.click("[data-save-isolation]");await settle(200);
 assert.equal((await stored()).claude_isolation,"NATIVE_DEFAULTS");
 assert.equal((await view("CLAUDE")).fingerprint,"NATIVE","the effective launch has no isolation");
 assert.match(app.doc.body.textContent,/Saved\. Applies to sessions started from now on/);
 assert.ok(q('[data-isolation-mode][value="NATIVE_DEFAULTS"]').checked,"the page re-read the saved choice");

 // Saving the budget does not reset it.
 const budget=q("#budget");budget.value="3.50";
 await app.click("[data-save-budget]");await settle(200);
 const afterBudget=await stored();
 assert.equal(afterBudget.budget_cents,350);
 assert.equal(afterBudget.claude_isolation,"NATIVE_DEFAULTS","a budget save keeps the native harness choice");

 // Custom with one lever.
 const custom=q('[data-isolation-mode][value="CUSTOM"]');custom.checked=true;await change(custom);
 const lever=q('[data-isolation-lever][value="native-subagents"]');
 assert.ok(!lever.disabled,"Custom lets you tick levers");
 lever.checked=true;await change(lever);
 await app.click("[data-save-isolation]");await settle(200);
 const saved=await view("CLAUDE");
 assert.equal(saved.fingerprint,"NATIVE+isolation:CUSTOM/1:native-subagents");
 assert.deepEqual(saved.effective.disallowedTools,["Agent"]);
 assert.deepEqual((await stored()).claude_isolation_levers,["native-subagents"]);

 // The exclusion policy is a separate Owner choice and survives the isolation save.
 const policy=q("[data-exclusion-policy]");policy.checked=true;await change(policy);
 assert.equal((await stored()).require_skill_exclusions,true);
 assert.equal((await view("CLAUDE")).requireExclusions,true);
 const inline=q("[data-inline-knowledge]");inline.checked=true;await change(inline);
 assert.equal((await stored()).inline_chat_knowledge,true);
 assert.equal((await stored()).require_skill_exclusions,true,"saving one policy keeps the other");
 assert.equal((await view("CLAUDE")).inlineChatKnowledge,true);
 const back=q('[data-isolation-mode][value="OPTIMIZED"]');back.checked=true;await change(back);
 await app.click("[data-save-isolation]");await settle(200);
 const final=await stored();
 assert.equal(final.claude_isolation,"OPTIMIZED");
 assert.equal(final.require_skill_exclusions,true,"choosing an isolation mode keeps the exclusion policy");
 assert.equal(final.inline_chat_knowledge,true,"choosing an isolation mode keeps the knowledge policy");
 assert.equal((await view("CLAUDE")).fingerprint,"NATIVE+isolation:STRICT/1");

 // Codex has no levers and says why.
 assert.match(app.doc.body.textContent,/Codex has no context settings Antra narrows/);
});
