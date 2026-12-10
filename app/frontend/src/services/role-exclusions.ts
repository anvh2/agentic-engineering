// Markup for a role's saved skill exclusions. Pure so it can be tested without a DOM.
// Every exclusion in the draft is listed, whether or not skill discovery found it,
// so an owner can always remove one or clear all of them.
const escapes:Record<string,string>={"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"};
const esc=(value:string):string=>value.replace(/[&<>"']/g,char=>escapes[char]);

export function savedExclusionsHTML(harness:string,draft:ReadonlySet<string>,saved:ReadonlySet<string>):string{
 const names=[...draft].sort();
 const pending=[...saved].filter(name=>!draft.has(name)).length;
 // Codex cannot enforce an exclusion and refuses the role's turns while one is saved.
 const codexNote=harness==="CODEX"&&names.length?'<p class="team-note cap-warning">Codex cannot enforce skill exclusions, so this role\'s Codex turns are refused while any are saved. Remove them to use this role on Codex.</p>':"";
 const list=names.length
  ?'<ul class="cap-saved-list">'+names.map(name=>'<li data-exclusion-name="'+esc(name)+'"><span>'+esc(name)+(saved.has(name)?"":" <small>(unsaved)</small>")+'</span><button type="button" data-exclusion-remove="'+esc(name)+'" aria-label="Remove exclusion '+esc(name)+'">Remove</button></li>').join("")+"</ul>"
  :'<p class="team-note">No exclusions. This role inherits native skill defaults.</p>';
 const unsaved=pending?'<p class="team-note">'+pending+" removal"+(pending===1?"":"s")+" not saved yet.</p>":"";
 return '<div class="cap-heading"><strong>Saved exclusions ('+names.length+')</strong><button type="button" data-exclusion-clear '+(names.length?"":"disabled")+'>Clear all</button></div>'+codexNote+list+unsaved;
}
