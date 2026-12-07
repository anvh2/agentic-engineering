// The Director's two routes to Done, driven with real pointer input.
import { drag } from "./lib.mjs";

export const completionDriver = ({ evaluate, send, sleep, click }) => {
  const js = JSON.stringify;
  const mouse = async (expression) => {
    const at = await evaluate(`(()=>{const e=${expression};if(!e)return null;e.scrollIntoView({block:"center"});const r=e.getBoundingClientRect();return r.width?{x:r.x+r.width/2,y:r.y+r.height/2}:null})()`);
    if (!at) return false;
    for (const type of ["mouseMoved", "mousePressed", "mouseReleased"]) await send("Input.dispatchMouseEvent", { type, ...at, button: "left", clickCount: 1 });
    return true;
  };
  const press = (selector) => evaluate(`(()=>{const e=document.querySelector(${js(selector)});if(!e)return false;e.click();return true})()`);
  const board = async () => {
    await press('[data-page="Objectives"]'); await press("[data-board-close]"); await sleep(500);
  };
  const open = async (id) => { await board(); await press(`[data-board-id="${id}"]`); await sleep(900); };
  const dialog = () => evaluate(`document.querySelector("[data-completion-dialog]")?.innerText??""`);
  const statusShown = () => evaluate(`document.querySelector('.wk-property button[aria-label="Status"]')?.textContent.trim()??""`);
  const routes = {
    drag: async (id) => { await board(); const moved = await drag(evaluate, id, "Done"); await sleep(600); return moved; },
    dropdown: async (id) => {
      await open(id); await click("Properties"); await sleep(400);
      if (!(await mouse(`document.querySelector('.wk-property button[aria-label="Status"]')`))) return false;
      await sleep(500);
      const picked = await mouse(`[...document.querySelectorAll('[role="option"]')].find(o=>o.textContent.trim()==="Done")`);
      await sleep(700);
      return picked;
    },
  };
  const confirm = async (reason) => {
    await evaluate(`(()=>{const e=document.querySelector("[data-completion-dialog] textarea");Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,"value").set.call(e,${js(reason)});e.dispatchEvent(new Event("input",{bubbles:true}))})()`);
    await sleep(300);
    await click("Move to Done"); await sleep(1500);
  };
  return { routes, confirm, dialog, statusShown, board, open, press };
};

// For one eligible issue: cancel on one route changes nothing, and the other
// route completes it with a reason.
export async function completeByBothRoutes(driver, { check, record, exec, click, sleep }, { id, label, situation, cancelBy, confirmBy }) {
  const before = await record(id), execution = JSON.stringify(await exec(id));
  const opened = await driver.routes[cancelBy](id);
  const text = await driver.dialog();
  check("F08", `${label}: ${cancelBy} asks for confirmation`, opened && text.includes(situation), text.split("\n")[1] ?? "no dialog");
  await click("Cancel"); await sleep(600);
  const kept = (await record(id)).status === before.status && !(await driver.dialog());
  const shown = cancelBy === "dropdown" ? await driver.statusShown() : "";
  check("F08", `${label}: Cancel changes nothing`, kept && shown !== "Done", shown);
  await driver.routes[confirmBy](id);
  const asked = (await driver.dialog()).includes(situation);
  const reason = `${label} completed by hand via ${confirmBy}`;
  await driver.confirm(reason);
  const after = await record(id);
  check("F08", `${label}: ${confirmBy} with a reason moves it to Done`, asked && after.status === "DONE" && after.completions?.at(-1)?.reason === reason, after.status);
  check("F08", `${label}: the execution record is unchanged`, JSON.stringify(await exec(id)) === execution);
}
