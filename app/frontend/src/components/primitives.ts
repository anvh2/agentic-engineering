export const escapeHTML = (value) => String(value ?? "").replace(/[&<>"']/g, (char) => ({"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"}[char]));
export const cash=(n)=>"$"+Number(n||0).toFixed(2);
export const sum=(records,key)=>records.reduce((n,r)=>n+Number(r[key]||0),0);
export const pill=(name)=>`<span class="pill" data-status="${escapeHTML(name)}">${escapeHTML(name)}</span>`;
export const action=(text,attr,primary=false)=>`<button class="${primary?"primary":""}" ${attr}>${escapeHTML(text)}</button>`;
export const heading=(title,subtitle,actions="")=>`<div class="heading"><div><h1>${escapeHTML(title)}</h1><small>${escapeHTML(subtitle)}</small></div><div class="heading-actions">${actions}</div></div>`;
export const panel=(title,body)=>`<section class="panel"><h2>${escapeHTML(title)}</h2>${body}</section>`;
export const line=(left,right="")=>`<div class="line between"><span>${left}</span><span>${right}</span></div>`;

// Shared empty-state presentation; callers supply existing navigation actions.
export function emptyState(title:string, description:string, cta="", icon="folder"):string {
 const paths:Record<string,string>={folder:'<path d="M3 7h7l2 2h9v11H3z"/>',terminal:'<rect x="3" y="4" width="18" height="16" rx="2"/><path d="m7 8 4 4-4 4m7 0h3"/>',team:'<circle cx="12" cy="8" r="3"/><path d="M5 21v-3a7 7 0 0 1 14 0v3"/>',chat:'<path d="M21 11a9 9 0 0 1-9 9H3l2-5a9 9 0 1 1 16-4z"/>',book:'<path d="M12 5v15M3 4h4l5 2 5-2h4v15h-4l-5 2-5-2H3z"/>',chart:'<path d="M4 3v18h17M8 16v-5m5 5V7m5 9V4"/>'};
 return `<section class="ae-empty"><span class="ae-empty-icon" aria-hidden="true"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round">${paths[icon]||paths.folder}</svg></span><h2>${escapeHTML(title)}</h2><p>${escapeHTML(description)}</p>${cta}</section>`;
}
