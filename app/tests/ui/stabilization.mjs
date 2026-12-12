// Drives the real desktop application (built with -tags agentmock) through the
// stabilization findings F01–F08 as the Director sees them. Run with run.sh:
//   tests/ui/run.sh <empty-dir> stabilization.mjs --restart stabilization-restart.mjs
import { drag } from "./lib.mjs";
import { completionDriver, completeByBothRoutes } from "./completion-lib.mjs";
import { writeFileSync, readFileSync, existsSync, chmodSync } from "node:fs";

const uid = (n) => `00000000-0000-4000-8000-0000000000${n}`;
const REVIEWED = "10000000-0000-4000-8000-000000000001"; // reaches In Review
const ACTIVE = "10000000-0000-4000-8000-000000000002"; // observed while running
const FAILS = "10000000-0000-4000-8000-000000000003"; // its reviewer records no verdict
const NEVER_RAN = "10000000-0000-4000-8000-000000000004";
const FAILS_TOO = "10000000-0000-4000-8000-000000000005";
const STOPPED = "10000000-0000-4000-8000-000000000006";
const INTERRUPTED = "10000000-0000-4000-8000-000000000007"; // left running when the app is killed
const REASON = "Verified by hand: the reviewer could not record a verdict.";

export default async ({ evaluate, screenshot, sleep, send: cdp, errors, click, text, waitFor }) => {
  const results = [];
  const check = (id, name, ok, detail = "") => { results.push({ id, name, ok: !!ok, detail }); console.log(`${ok ? "PASS" : "FAIL"} ${id} ${name}${detail ? " — " + detail : ""}`); };
  const dir = process.env.DIR, js = JSON.stringify;
  const shot = (name) => screenshot(`${dir}/stab-${name}.png`);
  const bridge = (expr) => evaluate(`(async()=>{try{return {ok:await ${expr}}}catch(e){return {err:String(e)}}})()`);
  const IR = "window.go.cmd.IssueRuntime";
  const exec = async (id) => (await bridge(`${IR}.GetIssueExecution(${js(id)})`)).ok;
  const record = async (id) => (await bridge(`${IR}.ListWorkingIssues()`)).ok.find((i) => i.id === id);
  const waitPhase = async (id, phases) => { let e; for (let i = 0; i < 240; i++) { e = await exec(id); if (phases.includes(e.phase) && !e.active) return e; await sleep(500); } return e; };
  const press = (selector) => evaluate(`(()=>{const e=document.querySelector(${js(selector)});if(!e||e.disabled)return false;e.click();return true})()`);
  // Sets a value the way typing does, so both React and delegated listeners see it.
  const type = (selector, value) => evaluate(`(()=>{const e=document.querySelector(${js(selector)});if(!e)return false;const p=e instanceof HTMLTextAreaElement?HTMLTextAreaElement.prototype:HTMLInputElement.prototype;Object.getOwnPropertyDescriptor(p,"value").set.call(e,${js(value)});e.dispatchEvent(new Event("input",{bubbles:true}));return true})()`);
  const alerts = () => evaluate("window.__alerts.splice(0)");
  const hookAlerts = () => evaluate("window.__alerts=[];window.alert=m=>window.__alerts.push(String(m));true");
  const board = async () => { await press('[data-page="Objectives"]'); await press("[data-board-close]"); await sleep(600); };
  const openIssue = async (id) => { await board(); await press(`[data-board-id="${id}"]`); await sleep(900); };

  await waitFor("document.body.innerText.length>50"); await sleep(2000);
  await hookAlerts();

  const driver = completionDriver({ evaluate, send: cdp, sleep, click });
  const tools = { check, record, exec, click, sleep };

  // F02: both harnesses point at executables that record any launch.
  const tripwire = `${dir}/tripwire.sh`, tripped = `${dir}/tripwire.log`;
  writeFileSync(tripwire, `#!/bin/sh\necho "$0 $@" >> ${js(tripped)}\nexit 1\n`); chmodSync(tripwire, 0o755);
  await bridge(`${IR}.ConfigureHarnessPaths(${js({ Claude: tripwire, Codex: tripwire })},false)`);

  const base = (await record(REVIEWED));
  const added = await bridge(`${IR}.SaveWorkingIssue(${js({ ...base, id: FAILS, issueKey: "HLTH", title: "Implement service health monitoring [fail]", revision: 0, status: "TODO", comments: [] })})`);
  check("SETUP", "a third issue whose review records no verdict is created", added.ok?.status === "TODO", added.err);
  for (const [id, title] of [[NEVER_RAN, "Document the health endpoint"], [FAILS_TOO, "Implement health alerts [fail]"], [STOPPED, "Implement health history [slow]"], [INTERRUPTED, "Implement health export [slow]"]]) {
    const created = await bridge(`${IR}.SaveWorkingIssue(${js({ ...base, id, issueKey: "HLTH", title, revision: 0, status: "TODO", comments: [] })})`);
    check("SETUP", `issue "${title}" is created`, created.ok?.status === "TODO", created.err);
  }
  await evaluate("location.reload()"); await sleep(3500); await waitFor("document.body.innerText.length>50"); await hookAlerts();
  if (!(await click("Work"))) await press('[data-page="Objectives"]');
  await sleep(1000);

  // F08: an active execution cannot be completed by hand.
  await drag(evaluate, ACTIVE, "In Progress"); await sleep(1200);
  check("SETUP", "the second issue is running", (await exec(ACTIVE)).active === true, (await exec(ACTIVE)).error);
  await drag(evaluate, ACTIVE, "Done"); await sleep(600);
  const activeIssue = await record(ACTIVE);
  check("F08", "dragging a running issue to Done opens no confirmation", !(await evaluate(`!!document.querySelector("[data-completion-dialog]")`)));
  check("F08", "the running issue is told to stop first", /Stop the execution before moving this issue/.test(await text()));
  const forced = await bridge(`${IR}.CompleteIssueManually(${js(ACTIVE)},"x",${activeIssue.revision})`);
  check("F08", "the backend refuses completion while the execution is active", /already being executed/.test(forced.err), forced.err);

  await drag(evaluate, FAILS, "In Progress");
  const failed = await waitPhase(FAILS, ["FAILED"]);
  check("F08", "the scripted failure leaves the issue In Progress with a failed execution", failed.phase === "FAILED" && (await record(FAILS)).status === "IN_PROGRESS", failed.phase);
  await sleep(1000);
  const before = js(await exec(FAILS));

  // F08: Done -> Cancel changes nothing.
  await board(); await shot("f08-1-failed-in-progress");
  await drag(evaluate, FAILS, "Done"); await sleep(600);
  check("F08", "dragging the failed issue to Done asks for confirmation", await evaluate(`!!document.querySelector("[data-completion-dialog]")`));
  check("F08", "Move to Done stays disabled without a reason", await evaluate(`[...document.querySelectorAll("[data-completion-dialog] button")].find(b=>b.textContent==="Move to Done").disabled`));
  await shot("f08-2-dialog");
  await click("Cancel"); await sleep(600);
  check("F08", "Cancel closes the dialog and keeps the issue In Progress", !(await evaluate(`!!document.querySelector("[data-completion-dialog]")`)) && (await record(FAILS)).status === "IN_PROGRESS");

  const current = await record(FAILS);
  const blank = await bridge(`${IR}.CompleteIssueManually(${js(FAILS)},"   ",${current.revision})`);
  check("F08", "the backend refuses a missing reason", /needs a reason/.test(blank.err), blank.err);
  const bySave = await bridge(`${IR}.SaveWorkingIssue(${js({ ...current, status: "DONE" })})`);
  check("F08", "an ordinary board save cannot move it to Done", !!bySave.err, bySave.err);

  // F08: Done -> Confirm with a reason.
  await drag(evaluate, FAILS, "Done"); await sleep(600);
  await type('[data-completion-dialog] textarea', REASON); await sleep(300);
  await shot("f08-3-reason");
  await click("Move to Done"); await sleep(1500);
  const done = await record(FAILS);
  await shot("f08-4-done");
  check("F08", "confirming moves the issue to Done and keeps the reason", done.status === "DONE" && done.completions?.[0]?.reason === REASON, done.status);
  check("F08", "the card says it was completed manually and the execution failed", await evaluate(`(()=>{const c=document.querySelector('[data-board-id="${FAILS}"]');return !!c&&/Completed manually/.test(c.textContent)&&/Failed/.test(c.textContent)})()`));
  check("F08", "the failed execution, runs, usage and messages are unchanged", js(await exec(FAILS)) === before);
  const delivery = await bridge(`window.go.cmd.DeliveryRuntime.IssueDelivery("project-m1",${js(FAILS)})`);
  check("F08", "no delivery was created", !delivery.err && !delivery.ok?.repositories?.length, js(delivery).slice(0, 200));
  await openIssue(FAILS);
  const detail = await text(); await shot("f08-detail");
  check("F08", "the issue shows the reason and offers no retry while Done", detail.includes(REASON) && !/Retry execution/.test(detail) && /Reopen issue/.test(detail));
  await click("Execution"); await sleep(600);
  await shot("f08-5-execution-failed");
  check("F08", "the Execution view of the Done issue still reports the failure", /The execution stays Failed|Failed/.test(await text()) && (await exec(FAILS)).phase === "FAILED");

  // F08: every eligible state, through both drag-and-drop and the Status dropdown.
  await board(); await drag(evaluate, FAILS_TOO, "In Progress");
  await waitPhase(FAILS_TOO, ["FAILED"]);
  await board(); await drag(evaluate, STOPPED, "In Progress"); await sleep(1500);
  await bridge(`${IR}.StopIssue(${js(STOPPED)})`);
  await waitPhase(STOPPED, ["STOPPED"]); await sleep(800);
  await completeByBothRoutes(driver, tools, { id: NEVER_RAN, label: "never executed", situation: "never been executed", cancelBy: "drag", confirmBy: "dropdown" });
  await completeByBothRoutes(driver, tools, { id: FAILS_TOO, label: "failed", situation: "execution failed", cancelBy: "dropdown", confirmBy: "dropdown" });
  await completeByBothRoutes(driver, tools, { id: STOPPED, label: "stopped", situation: "was stopped", cancelBy: "dropdown", confirmBy: "drag" });
  await driver.open(NEVER_RAN);
  const bare = await text(); await shot("f08-never-ran");
  check("F08", "a never executed issue says no execution ran and offers none while Done", /No execution ran/.test(bare) && !/Start execution|Accepted/.test(bare));
  await click("Reopen issue"); await sleep(1500);
  check("F08", "a manually completed issue can be reopened", (await record(NEVER_RAN)).status === "TODO" && (await record(NEVER_RAN)).completions?.length === 1);

  // F08: the automated gate stays for a reviewed result.
  const reviewed = await (async () => { await board(); await drag(evaluate, REVIEWED, "In Progress"); return waitPhase(REVIEWED, ["IN_REVIEW", "FAILED"]); })();
  check("SETUP", "the first issue reaches In Review", reviewed.phase === "IN_REVIEW", reviewed.phase);
  await sleep(1000); await board();
  await drag(evaluate, REVIEWED, "Done"); await sleep(600);
  await driver.routes.dropdown(REVIEWED);
  check("F08", "the Status dropdown does not offer the override for a reviewed result", !(await driver.dialog()) && (await record(REVIEWED)).status === "IN_REVIEW");
  await board(); await drag(evaluate, REVIEWED, "Done"); await sleep(600);
  check("F08", "a reviewed result still needs Accept, not the override", !(await evaluate(`!!document.querySelector("[data-completion-dialog]")`)) && /Use Accept/.test(await text()) && (await record(REVIEWED)).status === "IN_REVIEW");

  // F01: a Director message after review keeps the trace complete.
  await openIssue(REVIEWED);
  await press("[data-issue-chat]"); await sleep(1500);
  const send = async (body) => { await type("#issue-chat-prompt", body); await sleep(400); await press("[data-issue-send]"); await sleep(1500); };
  await send("@andrew please confirm the result is unchanged");
  const after = await waitPhase(REVIEWED, ["IN_REVIEW", "FAILED"]);
  check("F01", "the Director message runs a response turn", (after.runs?.length ?? 0) > reviewed.runs.length, `${reviewed.runs.length} -> ${after.runs?.length} runs, ${after.phase}`);
  await sleep(2500);
  const trace = (await bridge(`window.go.cmd.ExecutionTracer.GetExecutionTrace(${js(REVIEWED)},0)`)).ok;
  const log = readFileSync(`${process.env.W}/wails.log`, "utf8");
  check("F01", "the trace records no telemetry loss and nothing failed to persist", trace.available && !js(trace).includes("telemetry.loss") && !log.includes("telemetry fragment not persisted"), js({ status: trace.attempt?.status, spans: trace.attempt?.spans?.length, coverage: trace.attempt?.tokenCoverage }));

  // F06: the conversation shows the verdict as evidence.
  await sleep(1500);
  const chat = await evaluate(`({rows:document.querySelectorAll(".chat-transcript [data-review-evidence] tbody tr").length,raw:/\\[\\{"id":"AC-/.test(document.querySelector(".chat-transcript")?.innerText??"")})`);
  await shot("f06-conversation");
  check("F06", "the conversation renders review verification as a table, not JSON", chat.rows >= 5 && !chat.raw, js(chat));

  // F04: the Transport row names what is missing.
  await send("/status @andrew");
  const status = await text(); await shot("f04-status");
  const transport = (status.match(/Transport\s*\n?[^\n]*/) || [""])[0];
  check("F04", "/status does not claim that no turn is recorded when turns exist", /Transport/.test(status) && !/no turn is recorded/.test(transport), transport.replace(/\s+/g, " "));

  // F03: the Team list shows recorded runs.
  await press('[data-page="Team"]'); await sleep(2000);
  const rows = await evaluate(`Object.fromEntries([...document.querySelectorAll(".team-view tbody tr")].filter(r=>r.querySelector("[data-runs]")).map(r=>[r.querySelector(".team-link").textContent.trim().slice(1),[r.querySelector("[data-last-active]").textContent,r.querySelector("[data-runs]").textContent]]))`);
  await shot("f03-team");
  const andrew = Object.entries(rows).find(([k]) => k.endsWith("ndrew"))?.[1], alex = Object.entries(rows).find(([k]) => k.endsWith("lex"))?.[1];
  check("F03", "an agent that ran shows its runs and last activity", andrew && Number(andrew[1]) > 0 && andrew[0] !== "Never" && andrew[0] !== "—", js(rows));
  check("F03", "an agent that never ran shows Never and 0", alex && alex[0] === "Never" && alex[1] === "0", js(alex));

  // F02: direct Chat answers from the mock without starting a harness.
  await press(`[data-harness="${uid(12)}"]`); await sleep(900);
  await press("[data-profile-chat]"); await sleep(1500);
  await type("#agent-chat-prompt", "Say hello"); await sleep(400);
  const sent = await press("[data-agent-send]");
  const replied = await waitFor(`/AgentMock reply from Claude; no provider was called/.test(document.body.innerText)`, 30000);
  await shot("f02-direct-chat");
  check("F02", "direct Chat is answered by the mock transport", sent && replied);
  check("F02", "no configured harness executable was started", !existsSync(tripped), existsSync(tripped) ? readFileSync(tripped, "utf8") : "");

  // F05: a project save refuses a repository path that does not exist.
  const projects = (await bridge(`${IR}.WorkingProjects([],false)`)).ok;
  const broken = structuredClone(projects);
  broken[0].repositories.push({ id: "repo-missing", name: "missing", path: "/nonexistent/ae-stabilization" });
  const rejected = await bridge(`${IR}.WorkingProjects(${js(broken)},false)`);
  const kept = (await bridge(`${IR}.WorkingProjects([],false)`)).ok;
  check("F05", "saving a nonexistent repository path is refused with the reason", /not an existing Git repository root/.test(rejected.err) && kept[0].repositories.length === projects[0].repositories.length, rejected.err);

  // F07: the Director sees why each value is refused.
  const messages = {};
  const profile = { id: uid(21), name: "Dana", username: "Not Valid", role: "Developer", harness: "Claude", model: "Default", knowledgeRoot: "", languages: [], assigned: [], assignedGroups: [] };
  messages.username = (await bridge(`${IR}.SaveTeamAgents(${js([profile])})`)).err;
  messages.name = (await bridge(`${IR}.SaveTeamAgents(${js([{ ...profile, username: "dana", name: " " }])})`)).err;
  messages.taken = (await bridge(`${IR}.SaveTeamAgents(${js([{ ...profile, username: "andrew" }])})`)).err;
  messages.comment = (await bridge(`${IR}.CommentOnIssue(${js(ACTIVE)},"not-a-uuid","hello")`)).err;
  await hookAlerts();
  await press('[data-page="Settings"]'); await sleep(900);
  await type("#budget", "999999999999"); await press("[data-save-budget]"); await sleep(900);
  messages.budget = await evaluate(`document.querySelector("#budget-error")?.textContent||window.__alerts.join(" ")`);
  await shot("f07-budget");
  await alerts();
  const unique = new Set(Object.values(messages));
  check("F07", "each failure has its own message and none is the generic one", unique.size === Object.keys(messages).length && [...unique].every((m) => m && !/invalid issue execution request/.test(m)), js(messages));

  // Left running for the crash step, which recovery reports as interrupted.
  await board(); await drag(evaluate, INTERRUPTED, "In Progress"); await sleep(2500);
  check("SETUP", "an execution is left running", (await exec(INTERRUPTED)).active === true);

  check("PAGE", "no page errors during the run", errors.filter((e) => !/Send issue message|Save budget/i.test(e)).length === 0, js(errors.slice(0, 5)));
  writeFileSync(`${dir}/stabilization-results.json`, js({ results, expected: { issue: FAILS, reason: REASON }, execution: before, errors }, null, 2));
  console.log(`SUMMARY ${results.filter((r) => r.ok).length}/${results.length} passed`);
  if (results.some((r) => !r.ok)) process.exitCode = 1;
};
