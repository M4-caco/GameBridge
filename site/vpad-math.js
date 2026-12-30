// The controller on the screen, its arithmetic only (site/test/vpad.test.mjs checks it with node; app.js does the touching).

export const DEAD = .1; // dead zone of a stick, of its reach (L3/R3 are buttons only: a tap again on a stick was a crouch by mistake)

// A floating stick: where the finger landed is the middle. dx, dy: how far it went from there, in px; reach: the ring's radius.
// Axes -1..1 (y down, as the browser's controllers), nothing in the dead zone, the rest scaled to start at 0, full at the ring
// and beyond it; px, py: where the knob is drawn, kept inside the ring.
export function stick(dx, dy, reach) {
  const r = Math.hypot(dx, dy), ux = r ? dx / r : 0, uy = r ? dy / r : 0, f = r / reach;
  const m = f <= DEAD ? 0 : Math.min(1, (f - DEAD) / (1 - DEAD)), k = Math.min(r, reach);
  return { x: ux * m, y: uy * m, px: ux * k, py: uy * k };
}

// The cross: x, y from its middle, -1..1. Bits of ↑ ↓ ← → in the browser's order (12-15); diagonals press two.
export const cross = (x, y) => (y < -.35) << 12 | (y > .35) << 13 | (x < -.35) << 14 | (x > .35) << 15;

// A B X Y: every button whose circle (r, bigger than the drawn one) holds the finger; between two, both.
export function face(x, y, buttons, r) {
  let bits = 0;
  for (const b of buttons) if (Math.hypot(x - b.x, y - b.y) <= r) bits |= 1 << b.n;
  return bits;
}

// LT/RT: a touch presses 70 %, the finger going down from there presses more (all of it after .45 of the tab's height),
// going up less (never under 10 %, a press a game still sees).
export const trigger = (dy, h) => Math.max(.1, Math.min(1, .7 + dy / (1.5 * h)));

// The piece under a finger: each piece answers in its rectangle grown to at least min px on each side (small ones on small
// screens); where two grown ones meet, the nearer drawn one wins. Pieces: {l, t, r, b}. -1: none (a stick's place).
export function pick(pieces, x, y, min = 48) {
  let best = -1, bestD = Infinity;
  for (let i = 0; i < pieces.length; i++) {
    const p = pieces[i], gx = Math.max(0, (min - (p.r - p.l)) / 2), gy = Math.max(0, (min - (p.b - p.t)) / 2);
    if (x < p.l - gx || x > p.r + gx || y < p.t - gy || y > p.b + gy) continue;
    const d = Math.hypot(Math.max(p.l - x, 0, x - p.r), Math.max(p.t - y, 0, y - p.b));
    if (d < bestD) { best = i; bestD = d; }
  }
  return best;
}
