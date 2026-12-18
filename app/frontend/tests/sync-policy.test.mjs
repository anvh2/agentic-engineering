import {test} from "node:test";
import assert from "node:assert/strict";
import {compareTracker, trackerCategory} from "../src/work/sync-policy.mjs";

test("GitHub only sees open or closed and never starts an execution", () => {
  for (const status of ["BACKLOG", "TODO", "IN_PROGRESS", "IN_REVIEW"]) {
    assert.equal(trackerCategory(status, "GitHub"), "TODO");
  }
  const result = compareTracker({status:"DONE"}, {category:"TODO"}, "GitHub");
  assert.equal(result.reopen, true);
  assert.equal(result.target, "closed");
});
test("Jira status never substitutes for approval and rich text is protected", () => {
  const result = compareTracker({status:"IN_REVIEW", description:"A"}, {
    category:"DONE", description:"B", richText:true,
    transitions:[{id:"1", category:"TODO"}, {id:"2", category:"IN_PROGRESS"}]
  }, "Jira");
  assert.equal(result.close, true);
  assert.equal(result.protectedBody, true);
  assert.deepEqual(result.transitions.map(t => t.id), ["2"]);
});
test("No transition for unmapped workflow or matching category", () => {
  const result = compareTracker({status:"BACKLOG"}, {category:"TODO"}, "Jira");
  assert.equal(result.status, false);
  assert.deepEqual(result.transitions, []);
});
