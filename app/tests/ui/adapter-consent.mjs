// Regression for the managed ACP adapter consent and installation flow, driven
// through the real desktop frontend. The first half runs against the real
// backend and stops at Cancel, so no adapter is downloaded. The second half
// replaces the Wails bridge in the page with a scripted one, so the confirm,
// progress, failure and ready states are observed without any download.
// The webview has no native confirm(); the flow must not depend on it.
const results = [];
const check = (id, name, ok, detail = "") => { results.push({ id, ok: !!ok }); console.log(`${ok ? "PASS" : "FAIL"} ${id} ${name}${detail ? " — " + detail : ""}`); };

export default async ({ evaluate, screenshot, sleep, errors, waitFor }) => {
  const shot = (name) => screenshot(`${process.env.DIR}/adapter-${name}.png`);
  const clickSel = (sel) => evaluate(`(()=>{const b=document.querySelector(${JSON.stringify(sel)});if(!b||b.offsetParent===null)return false;b.click();return true})()`);
  const has = (sel) => evaluate(`!!document.querySelector(${JSON.stringify(sel)})`);
  const body = () => evaluate("document.body.innerText");

  await waitFor("document.body.innerText.length>50"); await sleep(2000);
  await evaluate(`(()=>{[...document.querySelectorAll("button")].find(b=>b.textContent.trim()==="Team")?.click()})()`); await sleep(600);
  await evaluate(`(()=>{[...document.querySelectorAll("[role=tab],button,a")].find(b=>b.textContent.trim()==="Harnesses")?.click()})()`); await sleep(1500);
  await clickSel('[data-harness="Claude"]'); await sleep(500);
  const shown = await waitFor(`!!document.querySelector('[data-install-adapter="Claude"]')`, 30000);
  check("CONSENT-01", "Claude detail shows the adapter action", shown, shown ? "" : (await body()).slice(0, 300));
  if (!shown) { await shot("00-missing"); process.exitCode = 1; return; }
  check("CONSENT-02", "the open licence review asks for confirmation (Review and install)", (await body()).includes("Review and install"));

  // Instrument: any use of the native confirm() and any call to the backend.
  await evaluate(`(()=>{window.__confirms=0;window.confirm=()=>{window.__confirms++;return false};
    const c=window.go.cmd.AgentConnection;window.__calls=[];const real=c.InstallAdapter;
    c.InstallAdapter=(...a)=>{window.__calls.push(a);return real(...a)};return true})()`);
  const before = await evaluate(`document.querySelector('.team-profile').innerText`);
  check("CONSENT-03", "clicking Review and install opens the confirmation dialog", await clickSel('[data-install-adapter="Claude"]') && await waitFor(`!!document.querySelector('.dialog[role=dialog]')`, 5000));
  await shot("01-dialog");
  const dialog = await evaluate(`document.querySelector('.dialog')?.innerText||""`);
  check("CONSENT-04", "the dialog states the open licence review and that consent is not a licence", /licence review/i.test(dialog) && /does not settle the licence/i.test(dialog), dialog.replace(/\s+/g, " ").slice(0, 160));
  check("CONSENT-05", "no backend call and no native confirm() before the user confirms", (await evaluate("window.__calls.length")) === 0 && (await evaluate("window.__confirms")) === 0);
  check("CONSENT-06", "Cancel closes the dialog and leaves the state unchanged",
    await evaluate(`(()=>{[...document.querySelectorAll('.dialog button')].find(b=>b.textContent.trim()==="Cancel")?.click();return true})()`)
    && !(await has('.dialog')) && typeof before === "string" && (await evaluate(`document.querySelector('.team-profile')?.innerText`)) === before && (await evaluate("window.__calls.length")) === 0);

  // Scripted bridge: install progress, a refused install, then success.
  await evaluate(`(()=>{
    const layer=(o)=>({state:"",diagnostic:"",kind:"",retryable:false,version:"0.115.0",done:0,total:0,action:"",notice:"",...o});
    const status=(adapter,protocol,ready)=>({name:"Claude",path:"/usr/local/bin/claude",version:"2.1.400",authentication:"Authenticated",state:"Connected",diagnostic:"",
      runtime:{ready,adapter,protocol,execution:layer({state:"Not verified"})}});
    window.__phase="idle";window.__scans=0;window.__calls=[];
    const c=window.go.cmd.AgentConnection;
    c.InstallAdapter=async(...a)=>{window.__calls.push(a);if(window.__phase==="refuse")throw new Error("desktop is not ready");window.__phase="installing";window.__scans=0;return layer({state:"Installing"})};
    c.ScanAgent=async()=>{
      const p=window.__phase;
      if(p==="installing"){window.__scans++;if(window.__scans>=3)window.__phase="done";
        return status(layer({state:"Installing",done:40,total:100}),layer({state:"Waiting"}),false)}
      if(p==="failed")return status(layer({state:"Failed",diagnostic:"The download server could not be reached. Check the connection and retry.",kind:"offline",retryable:true,action:"retry"}),layer({state:"Waiting"}),false);
      if(p==="done")return status(layer({state:"Installed"}),layer({state:"Ready"}),true);
      return status(layer({state:"Not installed",action:"confirm",notice:"licence review is open"}),layer({state:"Waiting"}),false)};
    return true})()`);

  // A refused request is shown, not swallowed.
  await evaluate(`window.__phase="refuse"`);
  await clickSel('[data-install-adapter="Claude"]'); await waitFor(`!!document.querySelector('.dialog')`, 5000);
  await clickSel('[data-adapter-confirm="Claude"]');
  const refused = await waitFor(`document.body.innerText.includes("Installation did not start")`, 8000);
  check("CONSENT-07", "a refused installation shows an actionable error", refused && (await body()).includes("desktop is not ready"));
  await shot("02-refused");

  // Confirm: the backend is asked with consent, progress shows, readiness refreshes.
  await evaluate(`window.__phase="idle";window.__calls=[]`);
  await clickSel('[data-install-adapter="Claude"]'); await waitFor(`!!document.querySelector('.dialog')`, 5000);
  check("CONSENT-08", "confirming starts the managed installation with consent", await clickSel('[data-adapter-confirm="Claude"]') && await waitFor(`window.__calls.length===1`, 5000)
    && JSON.stringify(await evaluate("window.__calls[0]")) === JSON.stringify(["Claude", true]));
  check("CONSENT-09", "the dialog closes and progress is visible", await waitFor(`!document.querySelector('.dialog') && !!document.querySelector('progress')`, 8000));
  await shot("03-progress");
  check("CONSENT-10", "readiness refreshes to Connected after the handshake", await waitFor(`document.querySelector('.team-profile')?.innerText.includes("Ready") && document.querySelector('.team-connection-status.connected')!==null`, 15000));
  await shot("04-ready");

  // Failure: actionable error and a Retry that asks again without a dialog.
  await evaluate(`window.__phase="failed";window.__calls=[]`);
  await evaluate(`(()=>{[...document.querySelectorAll("button")].find(b=>b.textContent.trim()==="Test connection")?.click()})()`);
  const failed = await waitFor(`document.body.innerText.includes("Retry install") && document.body.innerText.includes("Check the connection and retry")`, 8000);
  check("CONSENT-11", "a failed installation shows the cause and Retry", failed);
  await shot("05-failed");
  check("CONSENT-12", "no page errors", errors.length === 0, errors.join(" | ").slice(0, 300));
  const failedChecks = results.filter((r) => !r.ok).length;
  console.log(`${results.length - failedChecks}/${results.length} checks passed`);
  if (failedChecks) process.exitCode = 1;
};
