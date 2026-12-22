import {readFileSync} from "node:fs";
import assert from "node:assert/strict";
import test from "node:test";

const daily=readFileSync(new URL("../src/daily/daily.css",import.meta.url),"utf8");
const productivity=readFileSync(new URL("../src/daily/productivity.css",import.meta.url),"utf8");
const shared=readFileSync(new URL("../src/style.css",import.meta.url),"utf8");

test("daily screens inherit shell headings and use shared typography tokens",()=>{
 // Disallow local font shorthand and literal size/weight overrides so future
 // changes to the application typography remain consistent across these views.
 assert.doesNotMatch(daily+productivity,/\bfont\s*:(?!\s*inherit\b)/);
 for(const [,value] of (daily+productivity).matchAll(/\bfont-(?:size|weight|family)\s*:\s*([^;}]+)/g)){
  const trimmed=value.trim();
  if(trimmed==="inherit")continue;
  const token=trimmed.match(/^var\((--(?:type|weight|font)-[\w-]+)\)$/)?.[1];
  assert.ok(token,`Use shared typography tokens, not ${trimmed}`);
  assert.ok(shared.includes(token+":"),`Unknown token ${token}`);
 }
 for(const [,selector,body] of daily.matchAll(/([^{}]+)\{([^{}]*)\}/g)){
  if(/\.daily-view\s+h[123]\b/.test(selector))assert.doesNotMatch(body,/font-(size|weight|family)|letter-spacing/);
 }
});

test("only numeric metrics use the shared large metric size",()=>{
 const styles=daily.matchAll(/([^{}]+)\{([^{}]*)\}/g);
 for(const [,selector,body] of styles)if(body.includes("font-size:var(--type-metric)")){
  assert.match(selector,/\.daily-metric>strong\[data-numeric="true"\]/);
 }
 const component=readFileSync(new URL("../src/daily/Daily.tsx",import.meta.url),"utf8");
 assert.match(component,/data-numeric=\{typeof value==="number"\}/);
});
