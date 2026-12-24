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
const { weighted } = context;

test("fleet utilization weights capacity and excludes offline or missing samples", () => {
  const hosts = [
    { online: true, stats: { cpu: { capacity: 2, percent: 25 } } },
    { online: true, stats: { cpu: { capacity: 6, percent: 75 } } },
    { online: false, stats: { cpu: { capacity: 20, percent: 100 } } },
    { online: true, stats: { cpu: null } },
  ];
  const result = weighted(hosts, "cpu");
  assert.equal(result.capacity, 8);
  assert.equal(result.count, 2);
  assert.equal(result.percent, 62.5);
  assert.equal(weighted(hosts, "ram"), null);
  assert.equal(weighted([], "disk"), null);
});

function fakeClock(update) {
  const timers = new Set();
  const doc = {
    hidden: false,
    addEventListener(event, fn) {
      this[event] = fn;
    },
    removeEventListener(event, fn) {
      if (this[event] === fn) delete this[event];
    },
  };
  Object.assign(context, {
    document: doc,
    setInterval(fn, delay) {
      assert.equal(delay, 10000);
      timers.add(fn);
      return fn;
    },
    clearInterval(fn) {
      timers.delete(fn);
    },
  });
  return {
    clock: context.fleetClock(update),
    doc,
    timers,
    async step() {
      await Promise.all([...timers].map((fn) => fn()));
    },
  };
}

test("fleet polling cadence, tab visibility and cleanup", async () => {
  const calls = [];
  const { clock, doc, timers, step } = fakeClock((opts) => calls.push(opts));
  await clock.manual();
  for (let i = 0; i < 6; i++) await step();
  assert.equal(calls.length, 7);
  assert.equal(calls.filter((x) => x.resources).length, 3);
  assert.equal(calls.filter((x) => x.history).length, 2);
  assert.equal(calls.filter((x) => x.passive).length, 6);
  doc.hidden = true;
  doc.visibilitychange();
  await step();
  assert.equal(calls.length, 7);
  doc.hidden = false;
  doc.visibilitychange();
  assert.equal(calls.length, 8);
  assert(
    calls.at(-1).history && calls.at(-1).resources && calls.at(-1).passive,
  );
  clock.stop();
  assert.equal(timers.size, 0);
  assert.equal(doc.visibilitychange, undefined);
});

test("slow requests do not overlap", async () => {
  let finish,
    count = 0;
  const { clock, step } = fakeClock(
    () =>
      new Promise((resolve) => {
        count++;
        finish = resolve;
      }),
  );
  const pending = clock.manual();
  await step();
  await step();
  assert.equal(count, 1);
  clock.stop();
  finish();
  await pending;
});
