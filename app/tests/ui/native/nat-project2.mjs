import { setValue } from "../natlib.mjs";
export default async ({ evaluate, screenshot, sleep, errors, click, text, waitFor }) => {
  await waitFor("document.body.innerText.length>50"); await sleep(2500);
  await click("Home"); await click("Projects"); await sleep(800);
  await click("+ New project"); await sleep(800);
  await setValue(evaluate, "#new-name", "Agentic Engineering — M1 Acceptance");
  await setValue(evaluate, "#new-description", "Native acceptance of M1 runtime hardening: disposable Go backend and TypeScript frontend.");
  console.log("save", await click("Save")); await sleep(1500);
  console.log((await text()).replace(/\s+/g, " ").slice(0, 400));
  await screenshot(process.env.DIR + "/after-create.png");
  await waitFor(`/M1 Acceptance/.test(document.body.innerText)`, 5000);
  await click("Projects");
  await evaluate(`[...document.querySelectorAll("button")].find(b=>/M1 Acceptance/.test(b.textContent))?.click()`); await sleep(1200);
  await click("Repositories"); await sleep(1000);
  console.log((await text()).replace(/\s+/g, " ").slice(0, 800));
  console.log(await evaluate(`[...document.querySelectorAll("main button, main input, main select, main textarea")].filter(e=>e.offsetParent).map(e=>e.tagName+":"+(e.id||e.placeholder||e.textContent.trim()).slice(0,45))`));
  await screenshot(process.env.DIR + "/repos-tab.png");
};
