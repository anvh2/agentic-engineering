import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"issue-format-"));
const load=async (name,folder="services")=>{
 const outfile=join(dir,name+".mjs");
 await build({entryPoints:[join(root,"src/"+folder+"/"+name+".ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 return import(pathToFileURL(outfile).href);
};
try{
 const {renderMarkdown,safeLink}=await load("markdown");
 const {messageTime,messageTimeTitle}=await load("message-time");
 const {renderChatAvatar,renderChatView,renderMessage}=await load("chat-view","components");
 const {agentChatAvatar,harnessAvatar,roleAvatar,systemChatMessage}=await load("chat-conversation");

 const verdict='Review verdict: APPROVED\n\nFindings:\nAll criteria hold.\n\nVerification:\n'+JSON.stringify([{id:"AC-1",status:"PASSED",evidence:"<img src=x onerror=alert(1)>",command:"go test ./..."}]);
 const reviewed=renderMessage({author:"Rev",body:verdict,markdown:true});
 assert.match(reviewed,/data-review-evidence/);
 assert.match(reviewed,/&quot;id&quot;:&quot;AC-1&quot;/);
 assert.match(reviewed,/go test \.\/\.\.\./);
 assert.match(reviewed,/>Approved</);
 assert.doesNotMatch(reviewed,/<table/);
 assert.doesNotMatch(reviewed,/<img/);
 assert.match(renderMessage({author:"Rev",body:"Review verdict: APPROVED\n\nFindings:\nx\n\nVerification:\ngo test passed\nUnicode 界",markdown:true}),/<pre>go test passed\nUnicode 界<\/pre>/);
 assert.doesNotMatch(renderMessage({author:"Claude",body:verdict}),/data-review-evidence/);

 assert.equal(renderMarkdown("plain text"),"<p>plain text</p>");
 assert.equal(renderMarkdown("one\ntwo"),"<p>one<br>two</p>");
 assert.equal(renderMarkdown("a\n\nb"),"<p>a</p><p>b</p>");
 assert.equal(renderMarkdown("**bold** and *italic* and _also_"),"<p><strong>bold</strong> and <em>italic</em> and <em>also</em></p>");
 assert.equal(renderMarkdown("use `go test ./...` now"),"<p>use <code>go test ./...</code> now</p>");
 assert.equal(renderMarkdown("- one\n- **two**"),"<ul><li>one</li><li><strong>two</strong></li></ul>");
 assert.equal(renderMarkdown("1. one\n2) two"),"<ol><li>one</li><li>two</li></ol>");
 assert.equal(renderMarkdown("> quoted\n> more"),"<blockquote>quoted<br>more</blockquote>");
 assert.equal(renderMarkdown("## Title"),'<p class="md-heading"><strong>Title</strong></p>');
 const bar=lang=>'<div class="md-code-bar"><span>'+lang+'</span><button type="button" class="md-code-copy" data-copy-code aria-label="Copy code" title="Copy code">Copy</button></div>';
 assert.equal(renderMarkdown("```go\nif a < b {\n}\n```"),'<div class="md-code">'+bar("go")+'<pre><code data-lang="go"><span class="tok-keyword">if</span> a &lt; b {\n}</code></pre></div>');
 assert.equal(renderMarkdown("```\nunterminated <b>"),'<div class="md-code">'+bar("Code")+'<pre><code>unterminated &lt;b&gt;</code></pre></div>');
 assert.equal(renderMarkdown("```<img src=x onerror=alert(1)>\nx\n```"),'<div class="md-code">'+bar("Code")+'<pre><code>x</code></pre></div>',"a fence label that is not a language name is dropped");
 assert.equal(renderMarkdown("snake_case_name and 2*3*4"),"<p>snake_case_name and 2*3*4</p>");
 assert.equal(renderMarkdown("`**not bold** <b>`"),"<p><code>**not bold** &lt;b&gt;</code></p>");

 assert.equal(safeLink("https://example.com/a?b=1"),"https://example.com/a?b=1");
 assert.equal(safeLink("javascript:alert(1)"),undefined);
 assert.equal(safeLink("data:text/html,<script>alert(1)</script>"),undefined);
 assert.equal(safeLink("file:///etc/passwd"),undefined);
 assert.equal(safeLink("not a url"),undefined);
 assert.equal(renderMarkdown("[docs](https://example.com/x)"),'<p><a href="https://example.com/x" data-external-link rel="noopener noreferrer">docs</a></p>');
 assert.equal(renderMarkdown("[`code`](https://example.com)"),'<p><a href="https://example.com/" data-external-link rel="noopener noreferrer"><code>code</code></a></p>');

 const hostile=[
  "<script>alert(1)</script>",
  "<img src=x onerror=alert(1)>",
  "[x](javascript:alert(1))",
  "[x](JaVaScRiPt:alert(1))",
  "[x](data:text/html;base64,PHNjcmlwdD4=)",
  "[x](vbscript:msgbox(1))",
  '[a](https://example.com" onmouseover="alert(1))',
  "[a](https://example.com/\"onmouseover=\"alert(1)\")",
  "![img](https://example.com/x.png)",
  "<a href=\"javascript:alert(1)\">x</a>",
  "**<script>**",
  "`<script>`",
  "" + "0" + "<script>alert(1)</script>",
  "> <iframe src=//evil></iframe>",
  "- <svg onload=alert(1)>",
  "# <style>*{display:none}</style>",
 ];
 for(const body of hostile){
  const html=renderMarkdown(body);
  const residue=html.replace(/<a href="https?:\/\/[^"<>\s]*" data-external-link rel="noopener noreferrer">/g,"")
   .replace(/<\/?(p|br|strong|em|code|pre|ul|ol|li|blockquote|a)( class="md-heading")?>/g,"");
  assert.ok(!/[<>]/.test(residue),"unexpected markup for "+JSON.stringify(body)+": "+html);
  assert.ok(!/href="(?!https?:)/i.test(html),"unsafe link for "+JSON.stringify(body)+": "+html);
  assert.ok(!/\suon\w+=/i.test(html.replace(/&quot;|&#39;/g,"")) || !/<[^>]*\son\w+=/i.test(html),"event handler for "+JSON.stringify(body)+": "+html);
 }
 assert.ok(!renderMarkdown("0").includes(""),"a forged placeholder survived");
 const attribute=renderMarkdown('[a](https://example.com/"onmouseover="x)');
 assert.match(attribute,/^<p><a href="[^"\s<>]*" data-external-link rel="noopener noreferrer">a<\/a><\/p>$/,attribute);
 assert.ok(attribute.includes("%22"),"the quote was not neutralised: "+attribute);

 const now=new Date("2026-12-06T10:00:00Z");
 assert.equal(messageTime("2026-12-06T08:05:00Z",now,"UTC"),"08:05");
 assert.equal(messageTime("2026-12-05T23:59:00Z",now,"UTC"),"5 Dec, 23:59");
 assert.equal(messageTime("2025-12-31T09:00:00Z",now,"UTC"),"31 Dec 2025, 09:00");
 assert.equal(messageTime("2026-12-06T02:30:00Z",now,"Asia/Ho_Chi_Minh"),"09:30");
 assert.equal(messageTime("2026-12-06T23:30:00Z",now,"Asia/Ho_Chi_Minh"),"7 Dec, 06:30");
 assert.equal(messageTime("",now,"UTC"),"");
 assert.equal(messageTime("not a time",now,"UTC"),"");
 assert.equal(messageTime(undefined,now,"UTC"),"");
 assert.match(messageTimeTitle("2026-12-06T08:05:09Z","UTC"),/6 Dec 2026.*08:05:09/);
 assert.equal(messageTimeTitle("bad","UTC"),"");

 const direct=renderMessage({author:"You",body:"**x** <b>"});
 assert.equal(direct,'<article class="group-message human"><span class="group-avatar">Y</span><div class="group-message-content"><header>You<button type="button" class="message-copy" data-copy-message aria-label="Copy message" title="Copy message"><svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true"><rect x="8" y="8" width="12" height="12" rx="2"/><path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2"/></svg></button></header><div ><div class="group-body">**x** &lt;b&gt;</div></div></div></article>');
 assert.ok(!direct.includes("<time")&&!direct.includes("markdown"));
 assert.match(renderMessage({author:"Claude",body:"hi"}),/class="group-message claude"/);
 assert.match(renderMessage({author:"Codex",body:"hi"}),/class="group-message codex"/);
 const issue=renderMessage({author:"Dev",body:"**x** <b>",markdown:true,at:"2026-12-06T08:05:00Z",avatar:{initial:"D",tone:"claude",title:"Dev · ASSIGNEE · CLAUDE"}});
 assert.match(issue,/class="group-message claude"/);
 assert.match(issue,/<span class="group-avatar claude" title="Dev · ASSIGNEE · CLAUDE">D<\/span>/);
 assert.match(issue,/<div class="group-body markdown"><p><strong>x<\/strong> &lt;b&gt;<\/p><\/div>/);
 assert.match(issue,/<time class="message-time" datetime="2026-12-06T08:05:00Z" title="[^"]+">[^<]+<\/time>/);
 assert.ok(!/<b>/.test(issue));

 const andrew=agentChatAvatar("Andrew","CLAUDE",undefined,"1");
 const alex=agentChatAvatar("Alex","CLAUDE",undefined,"2");
 const matthew=agentChatAvatar("Matthew","CODEX",undefined,"3");
 assert.notEqual(andrew.color,alex.color);
 assert.equal(andrew.color,agentChatAvatar("Renamed","CODEX","Reviewer","1").color);
 assert.equal(systemChatMessage("notice").avatar.color,undefined);
 assert.match(renderChatAvatar(andrew,"chat-avatar"),/chat-avatar claude personal-avatar[^>]*>A<\/span>/);
 assert.match(renderChatAvatar(matthew,"group-avatar"),/group-avatar codex personal-avatar[^>]*>M<\/span>/);
 assert.match(renderChatAvatar(andrew,"team-avatar"),new RegExp("--avatar-fill:"+andrew.color+'">A<'));
 assert.match(renderChatView({title:"Andrew",headerAvatar:andrew,messages:[],composer:""}),new RegExp("group-header-avatar claude personal-avatar[^>]*--avatar-fill:"+andrew.color+'">A<'));
 assert.notEqual(roleAvatar("Lead").color,roleAvatar("Reviewer").color);
 assert.equal(harnessAvatar("Claude","Claude Code").tone,"claude");
 assert.equal(harnessAvatar("Codex","Codex CLI").tone,"codex");
 assert.notEqual(harnessAvatar("Claude","Claude Code").color,harnessAvatar("Codex","Codex CLI").color);
 assert.equal(agentChatAvatar("Alex",undefined).tone,"agent");
 assert.equal(agentChatAvatar("  émilie","claude").initial,"É");
 const system=renderMessage(systemChatMessage("Execution summary, attempt 3. **Completed**.", "2026-12-06T08:05:00Z"));
 assert.match(system,/class="group-message system"/);
 assert.match(system,/<span class="group-avatar system" title="System-generated message">S<\/span>/);
 assert.match(system,/<header>System <time/);
 assert.match(system,/Execution summary, attempt 3\. <strong>Completed<\/strong>/);

 console.log("issue-message-format: all checks passed");
}finally{
 await rm(dir,{recursive:true,force:true});
}
