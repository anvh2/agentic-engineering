import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";

// markdown.ts imports the code highlighter, so it is bundled, not transpiled alone.
const {outputFiles:[out]} = await build({entryPoints:[new URL("../src/services/markdown.ts", import.meta.url).pathname],bundle:true,format:"esm",platform:"node",write:false,logLevel:"error"});
const {renderMarkdown,safeLink} = await import("data:text/javascript;base64,"+Buffer.from(out.text).toString("base64"));

test("renders table headers, rows and inline formatting",()=>{
 assert.equal(renderMarkdown("| Name | Status |\n| --- | --- |\n| **Build** | `PASS` |"),"<table><thead><tr><th>Name</th><th>Status</th></tr></thead><tbody><tr><td><strong>Build</strong></td><td><code>PASS</code></td></tr></tbody></table>");
});
test("escaped pipe stays inside a cell",()=>{
 assert.match(renderMarkdown("| A | B |\n| --- | --- |\n| x\\|y | z |"),/<td>x\|y<\/td><td>z<\/td>/);
});
test("table cells escape HTML and reject unsafe links",()=>{
 const html=renderMarkdown("| A | B |\n| --- | --- |\n| <img src=x onerror=alert(1)> | [bad](javascript:alert) |");
 assert.ok(html.includes("&lt;img"));
 assert.ok(!html.includes("<img"));
 assert.ok(!html.includes("<a "));
});
test("malformed separator remains plain text",()=>{
 assert.ok(!renderMarkdown("| A | B |\n| --- | x |").includes("<table>"));
});
test("only HTTP and HTTPS links are accepted",()=>{
 for(const url of ["javascript:alert(1)","data:text/html,x","file:///tmp/x","./local.md"]) assert.equal(safeLink(url),undefined);
 assert.equal(safeLink("https://example.com"),"https://example.com/");
});
test("fenced code keeps its exact text under the colouring and a copy control",()=>{
 const source="const a = \"<b>\" // note\nlet n = 42";
 const html=renderMarkdown("```ts\n"+source+"\n```");
 assert.match(html,/data-copy-code/);
 assert.match(html,/<span class="tok-keyword">const<\/span>/);
 const code=/<code[^>]*>([\s\S]*)<\/code>/.exec(html)[1].replace(/<[^>]+>/g,"").replace(/&lt;/g,"<").replace(/&gt;/g,">").replace(/&quot;/g,'"').replace(/&#39;/g,"'").replace(/&amp;/g,"&");
 assert.equal(code,source);
});

test("document mode keeps the heading hierarchy and rules; chat keeps headings as bold lines",()=>{
 assert.equal(renderMarkdown("## Goal\n\n---\n\nText",{document:true}),'<h2 class="md-h2">Goal</h2><hr><p>Text</p>');
 assert.equal(renderMarkdown("## Goal\n\n---"),'<p class="md-heading"><strong>Goal</strong></p><p>---</p>');
});

test("document mode nests indented list items and mixes bullets and numbers by level",()=>{
 const html=renderMarkdown("- Waiting issues:\n  - AEP-38 QA\n  - AEP-39 **message**\n- Open items:\n  1. CI rerun\n  2. Stress\n    - not run\n- Done",{document:true});
 assert.equal(html,"<ul><li>Waiting issues:<ul><li>AEP-38 QA</li><li>AEP-39 <strong>message</strong></li></ul></li><li>Open items:<ol><li>CI rerun</li><li>Stress<ul><li>not run</li></ul></li></ol></li><li>Done</li></ul>");
 assert.equal(renderMarkdown("1. one\n- two",{document:true}),"<ol><li>one</li></ol><ul><li>two</li></ul>","a different list type at the same level starts a new list");
 assert.equal(renderMarkdown("- a\n  - b"),"<ul><li>a</li><li>b</li></ul>","chat lists stay flat as before");
});
