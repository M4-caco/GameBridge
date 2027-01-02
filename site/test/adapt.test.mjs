// The cases of the Android app's GbAdaptTest.java, run with: node site/test/adapt.test.mjs
import assert from "node:assert/strict";
import { Adapt, MIN_KBPS } from "../adapt.js";

const feed = (a, t, n, loss, ping) => { // n seconds of the same reading; the last change asked for (-1 = none)
  let last = -1;
  for (let i = 0; i < n; i++) { const r = a.step(t[0], loss, ping); if (r !== -1) last = r; t[0] += 1000; }
  return last;
};
const cases = {
  cleanNetworkNeverChanges() { assert.equal(feed(new Adapt(20000, 20000), [0], 600, 0, 8), -1); },
  oneBadSecondIsIgnored() {
    const a = new Adapt(20000, 20000), t = [0];
    feed(a, t, 30, 0, 8); assert.equal(feed(a, t, 1, 20, 8), -1); assert.equal(feed(a, t, 30, 0, 8), -1);
  },
  lastingLossStepsDownThenWaits() {
    const a = new Adapt(20000, 20000), t = [0];
    feed(a, t, 20, 0, 8);
    assert.equal(feed(a, t, 5, 5, 8), 14000);
    assert.equal(feed(a, t, 10, 5, 8), -1); // calm for 15 s after a change
    assert.equal(feed(a, t, 10, 5, 8), 9800);
  },
  neverBelowTheFloor() {
    const a = new Adapt(20000, 3500), t = [0];
    feed(a, t, 20, 0, 8); assert.equal(feed(a, t, 20, 9, 8), MIN_KBPS); assert.equal(feed(a, t, 60, 9, 8), -1);
  },
  fullBuffersCountAsTrouble() { // the ping goes up and stays there
    const a = new Adapt(20000, 20000), t = [0];
    feed(a, t, 20, 0, 10); assert.equal(feed(a, t, 9, 0, 300), -1); assert.equal(feed(a, t, 6, 0, 300), 14000);
    assert.equal(feed(a, t, 60, 0, 300), -1); // it didn't help: that is this network's ping, not too much data
  },
  jumpyPingOnAGoodLinkNeverChanges() { // a real session: same house, best ping 2 ms, nothing lost, and the quality fell 3 times in 75 s
    const a = new Adapt(16174, 16174), t = [0];
    for (let i = 0; i < 100; i++) assert.equal(feed(a, t, 3, 0, 2) + feed(a, t, 6, 0, 45 + i * 3), -2);
  },
  noDataIsNeutral() { assert.equal(feed(new Adapt(20000, 10000), [0], 600, -1, -1), -1); },
  climbsBackSlowlyAndStopsAtTarget() {
    const a = new Adapt(20000, 10000), t = [0]; // reopened after a drop
    assert.equal(feed(a, t, 119, 0, 8), -1);
    assert.equal(feed(a, t, 2, 0, 8), 12500);
    feed(a, t, 120, 0, 8); feed(a, t, 120, 0, 8); feed(a, t, 120, 0, 8);
    assert.equal(a.now, 20000);
    assert.equal(feed(a, t, 300, 0, 8), -1);
  },
};
let failed = 0;
for (const [name, run] of Object.entries(cases)) {
  try { run(); console.log("ok  ", name); } catch (e) { failed++; console.log("FAIL", name, e.message); }
}
process.exit(failed ? 1 : 0);
