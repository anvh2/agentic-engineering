export const drag = (evaluate, id, status) => evaluate(`(()=>{
  const card=document.querySelector('[data-board-id="${id}"]');
  const col=[...document.querySelectorAll(".wk-column")].find(c=>c.querySelector("header strong")?.textContent.trim()===${JSON.stringify(status)});
  if(!card||!col) return false;
  const dt=new DataTransfer(); dt.setData("text/plain","${id}");
  card.dispatchEvent(new DragEvent("dragstart",{dataTransfer:dt,bubbles:true}));
  col.dispatchEvent(new DragEvent("dragover",{dataTransfer:dt,bubbles:true,cancelable:true}));
  col.dispatchEvent(new DragEvent("drop",{dataTransfer:dt,bubbles:true,cancelable:true}));
  return true})()`);
export const probe = (evaluate) => evaluate(`(()=>{
  window.__perf={drift:[],long:0,start:performance.now()};
  let last=performance.now();
  setInterval(()=>{const n=performance.now();window.__perf.drift.push(n-last-50);last=n},50);
  try{new PerformanceObserver(l=>{window.__perf.long+=l.getEntries().length}).observe({type:"longtask",buffered:true})}catch{}
  return true})()`);
export const perf = (evaluate) => evaluate(`(()=>{const d=[...window.__perf.drift].sort((a,b)=>a-b);const q=p=>d[Math.floor((d.length-1)*p)];return {samples:d.length,p50:q(.5),p95:q(.95),p99:q(.99),max:d[d.length-1],longTasks:window.__perf.long,seconds:(performance.now()-window.__perf.start)/1000}})()`);
export const sleepMs = (ms) => new Promise((r) => setTimeout(r, ms));
