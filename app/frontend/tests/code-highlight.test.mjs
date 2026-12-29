import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";

const {outputFiles:[out]}=await build({entryPoints:[new URL("../src/services/code-highlight.ts",import.meta.url).pathname],bundle:true,format:"esm",platform:"node",write:false,logLevel:"error"});
const {highlightCode,knownLanguage}=await import("data:text/javascript;base64,"+Buffer.from(out.text).toString("base64"));

const text=html=>html.replace(/<[^>]+>/g,"").replace(/&lt;/g,"<").replace(/&gt;/g,">").replace(/&quot;/g,'"').replace(/&#39;/g,"'").replace(/&amp;/g,"&");

test("colours keywords, strings, numbers and comments per language",()=>{
 const go=highlightCode('func main() { s := "x" // done\n return 42 }',"go");
 assert.match(go,/<span class="tok-keyword">func<\/span>/);
 assert.match(go,/<span class="tok-string">&quot;x&quot;<\/span>/);
 assert.match(go,/<span class="tok-comment">\/\/ done<\/span>/);
 assert.match(go,/<span class="tok-number">42<\/span>/);
 assert.doesNotMatch(go,/<span class="tok-keyword">main<\/span>/);
 const py=highlightCode("def f():\n  # note\n  return None","python");
 assert.match(py,/<span class="tok-keyword">def<\/span>/);
 assert.match(py,/<span class="tok-comment"># note<\/span>/);
 assert.match(highlightCode("SELECT id FROM t -- all","sql"),/<span class="tok-keyword">SELECT<\/span>.*<span class="tok-comment">-- all<\/span>/);
 assert.match(highlightCode('{"a": 1, "b": true}',"json"),/<span class="tok-string">&quot;a&quot;<\/span>: <span class="tok-number">1<\/span>.*<span class="tok-keyword">true<\/span>/);
});

test("never changes the source text and escapes markup",()=>{
 const samples=[
  ["go",'x := `raw <b>` + "a\\"b" /* c */'],
  ["ts","const t = `a ${b} <img src=x onerror=alert(1)>`; // </span>"],
  ["bash","echo 'it''s' # <script>"],
  ["sql","select '<b>' /* unterminated"],
  ["json",'{"k": "</code>"}'],
  ["unknown","<b>&amp;</b>"],
 ];
 for(const [lang,code] of samples){
  const html=highlightCode(code,lang);
  assert.equal(text(html),code,lang);
  assert.doesNotMatch(html.replace(/<\/?span[^>]*>/g,""),/<(?!\/?span)/,lang+" leaves no markup of its own");
 }
});

test("an untrusted language name cannot reach the object prototype",()=>{
 for(const lang of ["constructor","__proto__","toString","hasOwnProperty"]){
  assert.equal(knownLanguage(lang),false);
  assert.equal(highlightCode("a < b",lang),"a &lt; b");
 }
 assert.equal(knownLanguage("Go"),true);
});

test("hostile or oversized blocks stay linear",()=>{
 const hostile="/*".repeat(20000)+'"'.repeat(20000)+"`".repeat(10000);
 const started=performance.now();
 for(const lang of ["ts","go","sql","python","json"])assert.equal(text(highlightCode(hostile,lang)),hostile);
 assert.ok(performance.now()-started<2000,"five passes over 50 KB finish quickly");
 const big="let x = 1;\n".repeat(7000);
 assert.equal(highlightCode(big,"ts"),big.replace(/&/g,"&amp;"),"blocks over the limit are shown as plain text");
});
