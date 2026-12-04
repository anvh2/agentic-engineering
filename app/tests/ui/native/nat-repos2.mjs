export default async ({ evaluate, screenshot, sleep, errors, click, text, waitFor }) => {
  await waitFor("document.body.innerText.length>50"); await sleep(2500);
  await click("Home"); await click("Projects"); await sleep(800);
  await click("AEAgentic Engineering — M1*"); await sleep(1200);
  await click("Repositories"); await sleep(800);
  // The macOS folder picker cannot be driven; return the path it would return.
  console.log("override", await evaluate(`(()=>{const c=window.go?.cmd?.HarnessConsole;if(!c)return false;c.BrowseRepository=async()=>${JSON.stringify(process.env.HOME + "/ae-m1-acceptance")};return true})()`));
  await click("+ Add folder"); await sleep(3000);
  console.log((await text()).replace(/\s+/g, " ").slice(0, 700));
  console.log(await evaluate(`[...document.querySelectorAll("#project-default-repo option")].map(o=>o.value+"|"+o.textContent)`));
  await screenshot(process.env.DIR + "/repos-linked.png");
};
