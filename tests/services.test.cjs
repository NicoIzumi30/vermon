const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");
const context = vm.createContext({});
vm.runInContext(
  fs
    .readFileSync(require.resolve("../frontend/src/metrics.mjs"), "utf8")
    .replace(/^export /gm, ""),
  context,
);
test("service states and valid actions", () => {
  for (const [load, active, sub, state, actions] of [
    ["loaded", "active", "running", "Running", "Stop Restart Reload"],
    ["loaded", "active", "exited", "Active", "Stop Restart Reload"],
    ["loaded", "failed", "failed", "Failed", "Start Restart"],
    ["loaded", "inactive", "dead", "Stopped", "Start Restart"],
    ["not-found", "inactive", "dead", "Unavailable", ""],
    ["loaded", "activating", "start", "Changing", ""],
  ]) {
    const unit = { load, active, sub, control: load === "loaded" };
    assert.equal(context.serviceState(unit), state);
    assert.equal(context.serviceActions(unit).join(" "), actions);
  }
});
