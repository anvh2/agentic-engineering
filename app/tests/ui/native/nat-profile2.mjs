import { setValue } from "../natlib.mjs";
export default async ({ evaluate, screenshot, sleep, errors, click, text, waitFor }) => {
  await waitFor("document.body.innerText.length>50"); await sleep(2500);
  await click("Home"); await click("Projects"); await sleep(800);
  await click("AEAgentic Engineering — M1*"); await sleep(1200);
  await click("Profile"); await sleep(900);
  await setValue(evaluate, "#project-application", "Disposable service used to accept Agentic Engineering M1.");
  await setValue(evaluate, "#project-architecture", "Go HTTP backend and a TypeScript frontend in two repositories.");
  for (const lang of ["go", "typescript"]) {
    await evaluate(`(()=>{const el=document.querySelectorAll('input[placeholder="Search or add…"]')[0];const set=Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,"value").set;set.call(el,${JSON.stringify(lang)});el.dispatchEvent(new Event("input",{bubbles:true}));})()`);
    await evaluate(`[...document.querySelectorAll("button")].filter(b=>b.textContent.trim()==="+ Add")[0]?.click()`); await sleep(500);
  }
  await setValue(evaluate, "#project-instructions", "Keep changes small and tested. Report only commands you ran.");
  console.log("save", await click("Save changes")); await sleep(1500);
  await click("Context preview"); await sleep(900);
  console.log((await text()).replace(/\s+/g, " ").slice(200, 900));
};
