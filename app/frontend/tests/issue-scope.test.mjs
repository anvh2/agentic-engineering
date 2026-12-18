import assert from "node:assert/strict";
import test from "node:test";
import {build} from "esbuild";
import {pathToFileURL} from "node:url";
import {mkdtempSync, writeFileSync} from "node:fs";
import {tmpdir} from "node:os";
import {join} from "node:path";

async function load() {
  const out = await build({entryPoints: [new URL("../src/services/issue-scope.ts", import.meta.url).pathname], bundle: true, format: "esm", write: false, platform: "neutral"});
  const file = join(mkdtempSync(join(tmpdir(), "issue-scope-")), "issue-scope.mjs");
  writeFileSync(file, out.outputFiles[0].text);
  return import(pathToFileURL(file).href);
}

test("an issue scope keeps one entry per repository", async () => {
  const {scopeIds} = await load();
  assert.deepEqual(scopeIds(""), []);
  assert.deepEqual(scopeIds("2, 3,2,,"), ["2", "3"]);
});

test("choosing every repository means the whole project, and the last one stays chosen", async () => {
  const {toggleRepository} = await load();
  const linked = ["1", "2", "3"];
  assert.deepEqual(toggleRepository([], "2", false, linked), ["1", "3"]);
  assert.deepEqual(toggleRepository(["1", "3"], "2", true, linked), []);
  assert.deepEqual(toggleRepository(["3"], "1", true, linked), ["1", "3"]);
  assert.deepEqual(toggleRepository(["2"], "2", false, linked), ["2"]);
  assert.deepEqual(toggleRepository(["9", "2"], "1", true, linked), ["1", "2"]);
});

test("the summary names the chosen repositories", async () => {
  const {scopeSummary} = await load();
  const names = new Map([["1", "api"], ["2", "web"]]);
  assert.equal(scopeSummary([], names), "All linked repositories");
  assert.equal(scopeSummary(["2", "7"], names), "web, Unlinked repository");
});
