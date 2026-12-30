// node site/test/vpad.test.mjs — the controller on the screen's arithmetic (site/vpad-math.js).
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

// read as source, so the page's file needs no package.json to be a module for node
const src = readFileSync(new URL("../vpad-math.js", import.meta.url), "utf8");
const { stick, cross, face, trigger, pick, DEAD } = await import("data:text/javascript," + encodeURIComponent(src));
const near = (a, b) => assert.ok(Math.abs(a - b) < 1e-9, `${a} ≠ ${b}`);

test("stick: dead zone, then from 0, full at the ring and past it", () => {
  assert.deepEqual(stick(0, 0, 56), { x: 0, y: 0, px: 0, py: 0 });
  const dead = stick(56 * DEAD, 0, 56); near(dead.x, 0); near(dead.px, 5.6);
  near(stick(56 * .55, 0, 56).x, .5); // halfway between the dead zone and the ring
  near(stick(56, 0, 56).x, 1);
  const out = stick(0, -300, 56); near(out.y, -1); near(out.py, -56); near(out.x, 0); // saturates, knob stays on the ring
  const d = stick(30, 40, 50); near(Math.hypot(d.x, d.y), 1); near(d.x, .6); near(d.y, .8); // the way the finger went
});

test("cross: one arm, diagonals, nothing in the middle", () => {
  assert.equal(cross(0, 0), 0);
  assert.equal(cross(0, -.9), 1 << 12);
  assert.equal(cross(.9, .9), 1 << 13 | 1 << 15);
  assert.equal(cross(-.5, .2), 1 << 14);
});

test("face: one, two between neighbours, none in the middle", () => {
  const b = [{ n: 3, x: 82, y: 28 }, { n: 2, x: 28, y: 82 }, { n: 1, x: 136, y: 82 }, { n: 0, x: 82, y: 136 }], r = 40;
  assert.equal(face(82, 136, b, r), 1 << 0);
  assert.equal(face(109, 109, b, r), 1 << 0 | 1 << 1); // between A and B
  assert.equal(face(82, 82, b, r), 0);
});

test("trigger: 70 % on touch, more going down, never under 10 %", () => {
  near(trigger(0, 42), .7);
  near(trigger(42 * .45, 42), 1); near(trigger(500, 42), 1);
  near(trigger(-500, 42), .1);
});

test("pick: small pieces answer in 48 px, the nearer one wins", () => {
  const p = [{ l: 0, t: 0, r: 30, b: 30 }, { l: 0, t: 34, r: 30, b: 64 }];
  assert.equal(pick(p, 15, 15), 0);
  assert.equal(pick(p, 15, -5), 0); // grown to 48
  assert.equal(pick(p, 15, 33), 1); // in both grown ones, nearer the second
  assert.equal(pick(p, 200, 200), -1);
});
