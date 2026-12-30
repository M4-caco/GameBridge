// Automatic quality, the same as the Android app's (GbAdapt.java, same numbers and tests: site/test/adapt.test.mjs).
// The picture can't change its data rate while it plays, so every change opens it again (a short wait): it steps down
// only after trouble that lasts, and climbs back slowly. Called once a second; -1 means "no data", neither good nor bad.
export const MIN_KBPS = 3000, WINDOW_S = 10, BAD_TO_DROP = 4, DOWN_GAP_MS = 15000, UP_AFTER_MS = 120000;

export class Adapt {
  constructor(targetKbps, startKbps) {
    this.target = targetKbps;
    this.now = Math.max(Math.min(startKbps, targetKbps), Math.min(MIN_KBPS, targetKbps));
    this.log = Array(WINDOW_S).fill(false); this.at = 0; this.bad = 0;
    this.changed = this.clean = -1; this.bestPing = Infinity;
  }
  // Returns the data rate to switch to, or -1 to stay.
  step(nowMs, lossPct, pingMs) {
    if (this.changed < 0) this.changed = this.clean = nowMs; // the picture just (re)opened
    if (pingMs > 0) this.bestPing = Math.min(this.bestPing, pingMs);
    // lost packets are the network; a ping well above this connection's best means its buffers are filling up
    const lag = pingMs > 0 && this.bestPing !== Infinity && pingMs > this.bestPing * 2 + 40;
    const bad = lossPct >= 2 || lag, clean = lossPct >= 0 && lossPct < .5 && pingMs > 0 && !lag;
    if (this.log[this.at]) this.bad--;
    this.log[this.at] = bad; if (bad) this.bad++;
    this.at = (this.at + 1) % WINDOW_S;
    if (!clean) this.clean = nowMs;
    if (this.bad >= BAD_TO_DROP && nowMs - this.changed >= DOWN_GAP_MS && this.now > MIN_KBPS) return this.change(nowMs, Math.max(MIN_KBPS, Math.trunc(this.now * 70 / 100)));
    if (this.now < this.target && nowMs - this.clean >= UP_AFTER_MS && nowMs - this.changed >= UP_AFTER_MS) return this.change(nowMs, Math.min(this.target, Math.trunc(this.now * 125 / 100)));
    return -1;
  }
  change(nowMs, kbps) {
    this.now = kbps; this.changed = this.clean = nowMs;
    this.log.fill(false); this.bad = 0;
    return kbps;
  }
}
