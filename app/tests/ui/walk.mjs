// Visits every screen and tab of the application, checks that each renders
// real content with no placeholder text or page errors, and takes a screenshot.
import { writeFileSync } from "node:fs";
const bad = /\bundefined\b|\bNaN\b|\[object Object\]|\bnull\b/;
export default async ({ evaluate, screenshot, sleep, errors, click, text, waitFor }) => {
  await waitFor("document.body.innerText.length>50"); await sleep(2500);
  const rows = [];
  const visit = async (name, steps) => {
    let ok = true; const missing = [];
    for (const s of steps) { const hit = await click(s); if (!hit) { ok = false; missing.push(s); } await sleep(900); }
    const t = await text();
    const main = t.replace(/\s+/g, " ");
    const issues = [];
    if (missing.length) issues.push("missing control: " + missing.join(", "));
    if (bad.test(main)) issues.push("placeholder text: " + (main.match(bad) || [""])[0]);
    if (main.length < 120) issues.push("nearly empty page");
    rows.push({ name, ok: ok && !issues.length, issues, chars: main.length });
    console.log(`${ok && !issues.length ? "PASS" : "FAIL"} ${name} ${issues.join("; ")}`);
    await screenshot(`${process.env.DIR}/walk-${name.replace(/[^A-Za-z0-9]+/g, "_")}.png`);
  };
  await visit("Home / Overview", ["Home", "Overview"]);
  await visit("Home / Projects", ["Home", "Projects"]);
  await visit("Work / Working", ["Work", "Working"]);
  await visit("Work / Backlog", ["Work", "Backlog"]);
  await visit("Team / Agents", ["Team", "Agents"]);
  await visit("Team / Agent profile", ["Team", "Agents", "AAndrew"]);
  const profile = await text();
  const props = await evaluate(`({role:!!document.querySelector("#profile-role"),harness:!!document.querySelector("#profile-harness"),model:!!document.querySelector("#profile-model"),save:!!document.querySelector("[data-profile-save]"),refresh:/Refresh/.test(document.body.innerText)})`);
  rows.push({ name: "Agent Properties", ok: props.role && props.harness && props.model && props.save && !props.refresh, issues: [JSON.stringify(props)] });
  console.log(`${rows.at(-1).ok ? "PASS" : "FAIL"} Agent Properties editable controls, no redundant Refresh ${JSON.stringify(props)}`);
  const preview = /Execution Context|Context Preview|Effective instructions|Engineering Knowledge/i.test(profile);
  rows.push({ name: "Execution Context Preview", ok: preview, issues: [] });
  console.log(`${preview ? "PASS" : "FAIL"} Execution Context Preview renders in the agent profile`);
  await visit("Team / Roles", ["Team", "Roles"]);
  const names = await evaluate(`[...document.querySelectorAll(".team-view tbody [data-team-role]")].map(b=>b.dataset.teamRole)`);
  await evaluate(`document.querySelector('[data-team-role="Developer"]')?.click()`); await sleep(900);
  const roles = { options: names, readonly: await evaluate(`document.querySelector("#role-knowledge")?.readOnly`) };
  const rolesOk = ["Architect", "Developer", "Lead", "Reviewer"].every((r) => roles.options.includes(r)) && roles.readonly === true;
  rows.push({ name: "Roles synchronization", ok: rolesOk, issues: [JSON.stringify(roles)] });
  console.log(`${rolesOk ? "PASS" : "FAIL"} Roles synchronization: imported roles listed and read-only ${JSON.stringify(roles)}`);
  await visit("Team / Harnesses", ["Team", "Harnesses"]);
  await visit("Chat", ["Chat"]);
  await visit("Knowledge / Overview", ["Knowledge", "Overview"]);
  await visit("Knowledge / All documents", ["Knowledge", "All documents*"]);
  await visit("Knowledge / Global documents", ["Knowledge", "Global documents"]);
  await visit("Knowledge / Sources", ["Knowledge", "Sources"]);
  await visit("Knowledge / Import-Export", ["Knowledge", "Import / Export"]);
  await visit("Insights / Executions", ["Insights", "Executions"]);
  await visit("Insights / Usage & Cost", ["Insights", "Usage & Cost"]);
  await visit("Settings", ["Settings"]);
  // The knowledge flow graph is in the agent profile. It must say that it is a
  // simulated preview, and Replay must animate it: edges go from dashed to solid.
  await click("Team"); await click("Agents"); await click("AAndrew"); await sleep(1500);
  const g0 = await evaluate(`({svg:document.querySelector('svg[aria-label*="simulated" i]')?.getAttribute("aria-label")||"",edges:document.querySelectorAll("[data-knowledge-edge]").length,solid:[...document.querySelectorAll("[data-knowledge-edge]")].filter(e=>e.getAttribute("stroke-dasharray")==="none").length,replay:!![...document.querySelectorAll("button")].find(b=>/Replay/.test(b.textContent))})`);
  const sawDifferent = new Set();
  await click("Replay");
  for (let i = 0; i < 20; i++) { await sleep(250); sawDifferent.add(await evaluate(`[...document.querySelectorAll("[data-knowledge-edge]")].filter(e=>e.getAttribute("stroke-dasharray")==="none").length`)); }
  const graphOk = /simulated/i.test(g0.svg) && g0.edges > 0 && g0.replay && sawDifferent.size > 1;
  rows.push({ name: "Knowledge Graph", ok: graphOk, issues: [JSON.stringify({ g0, activeEdgeCounts: [...sawDifferent] })] });
  console.log(`${graphOk ? "PASS" : "FAIL"} Knowledge Graph is labelled simulated and Replay animates it ${JSON.stringify({ g0, activeEdgeCounts: [...sawDifferent] })}`);
  await screenshot(`${process.env.DIR}/walk-Knowledge_graph.png`);
  rows.push({ name: "page errors", ok: errors.length === 0, issues: errors.slice(0, 3) });
  console.log(`${errors.length === 0 ? "PASS" : "FAIL"} no page or console errors across all screens ${JSON.stringify(errors.slice(0, 3))}`);
  writeFileSync(`${process.env.DIR}/walk-results.json`, JSON.stringify(rows, null, 2));
  console.log(`SUMMARY ${rows.filter((r) => r.ok).length}/${rows.length} passed`);
  if (rows.some((r) => !r.ok)) process.exitCode = 1;
};
