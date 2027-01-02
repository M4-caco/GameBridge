// The controller's picture in the tester: each piece moves and lights with what is pressed, and the rest never changes.
// The pieces (pads/<model>: at rest "<n>", lit "<n>x", in the browser's standard button order; pos.json says where) are shared
// with the Android app (GbPadView.java), which draws them the same way.
const W = 1704, H = 1010, FIRE = "#FF6600", DOWN = 56, BUTTONS = 18; // DOWN: how far a trigger sinks
const STICKS = { s0: [264, 544, 0, 10], s2: [1435, 777, 2, 11] }; // middle, first axis, click

export class PadView {
  constructor(canvas, model = "tele") {
    this.canvas = canvas; canvas.width = W; canvas.height = H; this.c = canvas.getContext("2d");
    this.b = Array(BUTTONS).fill(0); this.ax = [0, 0, 0, 0]; this.seen = ""; this.img = null; this.cut = document.createElement("canvas");
    this.load("pads/" + model + "/").catch(() => {}); // no network: the names of what is pressed are still listed beside it
  }
  async load(dir) {
    const pos = await (await fetch(dir + "pos.json")).json(), img = {};
    await Promise.all(["fundo", ...Object.keys(pos)].map(k => { const i = img[k] = new Image(); i.src = dir + k + ".webp"; return i.decode(); }));
    this.pos = pos; this.img = img;
  }
  // p: a gamepad, or null. Called again and again while the tester is open; draws only when something moved.
  show(p) {
    const near = (now, want, k) => Math.abs(want - now) < .004 ? want : now + (want - now) * k;
    for (let n = 0; n < BUTTONS; n++) { const b = p?.buttons[n], want = b ? b.value || +b.pressed : 0; this.b[n] = near(this.b[n], want, want > this.b[n] ? .5 : .26); }
    for (let n = 0; n < 4; n++) this.ax[n] = near(this.ax[n], p?.axes[n] || 0, .42);
    const now = this.b.join() + this.ax.join(); if (!this.img || now === this.seen) return;
    this.seen = now; this.paint();
  }
  put(k, v = 1, dx = 0, dy = 0, size = 1) { // v: how strong; a lit piece glows
    const { c, img, pos } = this, i = img[k], [x, y] = pos[k], w = i.width * size, h = i.height * size;
    if (v < .01) return;
    c.save(); c.globalAlpha = v; if (k.endsWith("x")) { c.shadowColor = FIRE; c.shadowBlur = 24 * v; }
    c.drawImage(i, x + dx + (i.width - w) / 2, y + dy + (i.height - h) / 2, w, h); c.restore();
  }
  paint() {
    const { c, b, img, pos, cut } = this; c.clearRect(0, 0, W, H); c.drawImage(img.fundo, 0, 0);
    for (const n of [6, 7]) { // goes down behind the shoulder button: kept inside its own outline
      const v = b[n], i = img[n], t = (cut.width = i.width, cut.height = i.height, cut.getContext("2d"));
      t.drawImage(i, 0, v * DOWN); if (v > .01) { t.globalAlpha = .25 + v * .75; t.drawImage(img[n + "x"], 0, v * DOWN); t.globalAlpha = 1; }
      t.globalCompositeOperation = "destination-in"; t.drawImage(i, 0, 0);
      c.save(); if (v > .01) { c.shadowColor = FIRE; c.shadowBlur = 22 * v; } c.drawImage(cut, ...pos[n]); c.restore();
    }
    for (const n of [4, 5, 0, 1, 2, 3, 8, 9, 16, 17]) { const v = b[n], big = n === 4 || n === 5, dy = v * (big ? 5 : 3), size = 1 - v * (big ? .012 : .06); this.put("" + n, 1, 0, dy, size); this.put(n + "x", v, 0, dy, size); }
    const dx = (b[15] - b[14]) * 2, dy = b[13] * 3 - b[12] * 2 + (b[14] + b[15]) * 2; this.put("cruz", 1, dx, dy);
    for (const n of [12, 13, 14, 15]) this.put(n + "x", b[n], dx, dy);
    for (const k in STICKS) {
      const [x, y, a, n] = STICKS[k], X = this.ax[a], Y = this.ax[a + 1], v = b[n], on = Math.max(Math.min(1, Math.hypot(X, Y) * 3 - .15), v), i = img[k], w = i.width * (1 - v * .06), h = i.height * (1 - v * .06);
      c.save();
      if (on > .01) { c.globalAlpha = on; c.lineWidth = 9; c.strokeStyle = c.shadowColor = FIRE; c.shadowBlur = 24; c.beginPath(); c.arc(x, y, 85, 0, 7); c.stroke(); c.globalAlpha = 1; }
      c.shadowColor = "rgba(0,0,0,.6)"; c.shadowBlur = 14; c.shadowOffsetY = 6; c.drawImage(i, x + X * 22 - w / 2, y + 6 + Y * 22 - h / 2 + v * 3, w, h); c.restore();
    }
    c.font = "600 42px system-ui, sans-serif"; c.fillStyle = FIRE; c.textBaseline = "middle";
    for (const [n, x, side] of [[6, 57, "left"], [7, W - 57, "right"]]) { const v = Math.round(b[n] * 100); c.textAlign = side; if (v) c.fillText(v + "%" + (v > 98 ? " máx." : ""), x, 56); }
  }
}
