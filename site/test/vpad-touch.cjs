// node site/test/vpad-touch.cjs — the controller on the screen in a real browser (Chrome, through playwright-core): fingers on
// the page's own layout, and what the game would get. A game is faked: app.js is served with a hook at its end.
const { chromium } = require("playwright-core");
const http = require("node:http"), fs = require("node:fs"), path = require("node:path"), assert = require("node:assert/strict");

const site = path.join(__dirname, ".."), types = { ".js": "text/javascript", ".css": "text/css", ".html": "text/html", ".png": "image/png", ".json": "application/json", ".webp": "image/webp" };
const hook = `\nwindow.__t = { drawn, go() { conn = { welcome: { guest: true }, pad: {}, pc: { getStats: async () => new Map() }, closed: false }; game = { name: "Teste", live: true, inline: true }; stage.hidden = false; menu = false; overlay(); } };\n`;
const server = http.createServer((q, r) => {
  const name = q.url.split("?")[0] === "/" ? "index.html" : q.url.split("?")[0].slice(1), file = path.join(site, name);
  if (!file.startsWith(site) || !fs.existsSync(file)) { r.writeHead(404); return r.end(); }
  let body = fs.readFileSync(file);
  if (name === "app.js") body = body.toString().replace(/\nstart\(\);\s*$/, "\n") + hook;
  if (name === "sw.js") body = "";
  r.writeHead(200, { "Content-Type": types[path.extname(name)] || "application/octet-stream" }); r.end(body);
});

(async () => {
  await new Promise(ok => server.listen(0, "127.0.0.1", ok));
  const browser = await chromium.launch({ channel: "chrome", headless: true });
  const p = await (await browser.newContext({ viewport: { width: 874, height: 402 }, hasTouch: true, isMobile: true })).newPage();
  p.on("pageerror", e => { console.log("page error:", e.message); process.exitCode = 1; });
  await p.goto(`http://127.0.0.1:${server.address().port}/`);
  await p.waitForFunction(() => window.__t);
  await p.evaluate(() => window.__t.go());
  await p.waitForSelector("#vpad:not([hidden])");
  const state = () => p.evaluate(() => { const d = window.__t.drawn; return { on: d.buttons.flatMap((b, n) => b.pressed ? [n] : []), axes: d.axes.map(a => Math.round(a * 100) / 100), lt: d.buttons[6].value, lit: [...document.querySelectorAll("#vpad .on")].map(e => e.className) }; });
  const mid = sel => p.evaluate(sel => { const r = document.querySelector(sel).getBoundingClientRect(); return [r.left + r.width / 2, r.top + r.height / 2]; }, sel);
  const fire = (type, id, [x, y]) => p.evaluate(([type, id, x, y]) => document.querySelector("#vpad").dispatchEvent(new PointerEvent(type, { pointerId: id, pointerType: "touch", clientX: x, clientY: y, bubbles: true, cancelable: true })), [type, id, x, y]);
  const step = name => console.log("ok:", name);

  const A = await mid('[data-k="0"]'), B = await mid('[data-k="1"]');
  await fire("pointerdown", 1, A); await fire("pointerdown", 2, B);
  assert.deepEqual((await state()).on, [0, 1]); step("two face buttons with two fingers");
  await fire("pointerup", 1, A); await fire("pointermove", 2, A);
  assert.deepEqual((await state()).on, [0]); step("a finger slides from B to A");
  await fire("pointerup", 2, A);
  assert.deepEqual((await state()).on, []);
  await fire("pointerdown", 3, [(A[0] + B[0]) / 2, (A[1] + B[1]) / 2]);
  assert.deepEqual((await state()).on, [0, 1]); await fire("pointerup", 3, A); step("one finger between A and B presses both");

  const L = [300, 260], R = [560, 260];
  await fire("pointerdown", 4, L); await fire("pointerdown", 5, R);
  let s = await state(); assert.deepEqual(s.axes, [0, 0, 0, 0]); assert.equal(s.lit.filter(c => c.includes("stick")).length, 2); step("both sticks appear where the fingers land");
  await fire("pointermove", 4, [L[0] + 3, L[1]]); assert.deepEqual((await state()).axes, [0, 0, 0, 0]); step("dead zone");
  await fire("pointermove", 4, [L[0] + 300, L[1]]); await fire("pointermove", 5, [R[0], R[1] - 30]);
  s = await state(); assert.equal(s.axes[0], 1); assert.equal(s.axes[1], 0); assert.ok(s.axes[3] < -.3 && s.axes[3] > -.8, s.axes); step("full past the ring, partial inside it");
  await fire("pointerup", 4, L); await fire("pointerup", 5, R);
  s = await state(); assert.deepEqual(s.axes, [0, 0, 0, 0]); assert.deepEqual(s.lit, []); step("let go: centred and hidden");
  await fire("pointerdown", 6, L); await fire("pointerup", 6, L); await fire("pointerdown", 6, L);
  assert.deepEqual((await state()).on, []); await fire("pointerup", 6, L); step("a second tap on a stick is no L3 (only its button)");

  const LT = await mid(".lt");
  await fire("pointerdown", 7, LT); assert.equal((await state()).lt, .7);
  await fire("pointermove", 7, [LT[0], LT[1] + 60]); s = await state(); assert.equal(s.lt, 1); assert.deepEqual(s.on, [6]); step("LT presses more going down, and keeps the finger off LB");
  await fire("pointerup", 7, LT);

  await fire("pointerdown", 8, await mid(".r3")); assert.deepEqual((await state()).on, [11]); await fire("pointerup", 8, [0, 0]); step("R3 button");
  const C = await mid("[data-cross]"), h = (await p.evaluate(() => document.querySelector("[data-cross]").getBoundingClientRect().height)) / 2;
  await fire("pointerdown", 9, [C[0] + h * .8, C[1] - h * .8]); assert.deepEqual((await state()).on, [12, 15]); await fire("pointerup", 9, C); step("cross diagonal");

  await p.evaluate(() => { localStorage.setItem("gbPadMode", "off"); window.gbPadPrefsChanged(); });
  await p.waitForSelector("#vpad.only:not([hidden])"); step("Desligado: only the menu's button");
  await p.evaluate(() => { localStorage.setItem("gbPadMode", "auto"); localStorage.setItem("gbPadSize", "l"); window.gbPadPrefsChanged(); });
  await p.waitForSelector("#vpad:not(.only):not([hidden])");
  assert.equal(await p.evaluate(() => getComputedStyle(document.querySelector("#vpad")).getPropertyValue("--k").trim()), "1.15"); step("size");
  // a short phone (Safari with its bar), Grande: big pieces, none on top of another
  await p.setViewportSize({ width: 740, height: 340 }); await p.waitForTimeout(100);
  const box = sel => p.evaluate(sel => { const r = document.querySelector(sel).getBoundingClientRect(); return [r.left, r.top, r.right, r.bottom]; }, sel);
  const apart = (a, b) => a[2] <= b[0] || b[2] <= a[0] || a[3] <= b[1] || b[3] <= a[1];
  for (const [a, b] of [[".l3", ".cross"], [".r3", '[data-k="3"]'], [".r3", '[data-k="1"]'], [".rb", '[data-k="3"]'], [".lb", ".l3"], [".rb", ".r3"]]) assert.ok(apart(await box("#vpad " + a), await box("#vpad " + b)), a + " on " + b);
  assert.ok((await box('[data-k="0"]'))[2] - (await box('[data-k="0"]'))[0] >= 56 * .9 * 1.15 - 1); step("short screen: nothing overlaps, buttons stay big");

  await fire("pointerdown", 10, await mid("[data-menu]")); await fire("pointerup", 10, await mid("[data-menu]"));
  await p.waitForSelector("#vpad", { state: "hidden" }); assert.equal(await p.evaluate(() => document.querySelector("#stage").classList.contains("live")), false); step("the PRO2SIR button opens the menu");

  // a real controller, made up: connected (as the browser tells the page) with nothing pressed yet
  await p.evaluate(() => { window.__pad = { connected: true, index: 0, id: "GameSir", mapping: "", axes: [0, 0, 0, 0], buttons: Array.from({ length: 17 }, () => ({ pressed: false, value: 0 })) }; window.__all = []; navigator.getGamepads = () => window.__all; });
  const plug = on => p.evaluate(on => { window.__all = on ? [window.__pad] : []; window.dispatchEvent(Object.assign(new Event(on ? "gamepadconnected" : "gamepaddisconnected"), { gamepad: window.__pad })); }, on);
  const press = async n => { await p.evaluate(n => { window.__pad.buttons[n].pressed = true; }, n); await p.waitForTimeout(80); await p.evaluate(n => { window.__pad.buttons[n].pressed = false; }, n); await p.waitForTimeout(80); };
  const at = () => p.evaluate(() => { const e = document.activeElement, s = getComputedStyle(e); return { id: e.id || e.textContent.slice(0, 20), seen: s.boxShadow !== "none" && s.boxShadow.includes("255, 106, 0") || s.outlineStyle === "solid" }; });
  await p.touchscreen.tap(20, 20); // the menu was opened, and closed again, by a finger
  await p.waitForSelector("#vpad:not([hidden])");
  await plug(true); await p.waitForSelector("#vpad", { state: "hidden", timeout: 1000 }); step("a controller is connected: the screen's hides before any button");
  await p.touchscreen.tap(430, 150); await p.waitForSelector("#vpad:not([hidden])"); step("a touch brings it back");
  await plug(false); await plug(true); await p.waitForSelector("#vpad", { state: "hidden", timeout: 1000 }); step("connected again: hides again");
  await plug(false); await p.waitForSelector("#vpad:not([hidden])"); step("disconnected: the screen's comes back");
  await fire("pointerdown", 11, await mid("[data-menu]")); await fire("pointerup", 11, await mid("[data-menu]")); await p.waitForSelector("#vpad", { state: "hidden" });
  await plug(true); await press(0);
  assert.deepEqual(await at(), { id: "full", seen: true }); step("A with nothing chosen: shows where it is, doesn't press blindly");
  await press(15); let now = await at(); assert.ok(now.seen && now.id !== "full", JSON.stringify(now)); step("the cross moves in the game's menu, and it shows");
  await p.touchscreen.tap(...await mid("#ovMore")); await p.waitForSelector("#settings[open]"); // by a finger: the browser then hides the focus
  await press(13); now = await at(); assert.ok(now.seen, JSON.stringify(now)); const first = now.id; await press(13); now = await at(); assert.ok(now.seen && now.id !== first, JSON.stringify(now)); step("and in the settings");
  await p.evaluate(() => { window.__pad.axes[1] = -1; }); await p.waitForTimeout(80); await p.evaluate(() => { window.__pad.axes[1] = 0; }); await p.waitForTimeout(80);
  now = await at(); assert.ok(now.seen && now.id === first, JSON.stringify(now)); step("the stick too");
  await press(1); assert.equal(await p.evaluate(() => document.querySelector("#settings").open), false); step("B goes back");

  // the tester's picture: a piece pressed changes only its own place, and comes back
  s = null; await p.evaluate(() => document.querySelector("#padTest").showModal());
  const look = () => p.evaluate(() => { const c = document.querySelector("#padPic"), a = c.getContext("2d").getImageData(0, 0, c.width, c.height).data, B = window.__rest ??= a; let x0 = 1e4, x1 = -1, y0 = 1e4, y1 = -1;
    for (let i = 0; i < a.length; i += 4) if (Math.abs(a[i] - B[i]) + Math.abs(a[i + 1] - B[i + 1]) + Math.abs(a[i + 2] - B[i + 2]) > 40) { const x = i / 4 % c.width, y = i / 4 / c.width | 0; x0 = Math.min(x0, x); x1 = Math.max(x1, x); y0 = Math.min(y0, y); y1 = Math.max(y1, y); } return x1 < 0 ? null : [x0, y0, x1, y1]; });
  await p.waitForFunction(() => { const c = document.querySelector("#padPic"); return c.width === 1704 && c.getContext("2d").getImageData(850, 500, 1, 1).data[3] === 255; }, null, { timeout: 15000 });
  assert.equal(await look(), null);
  const back = async what => { for (let i = 0; i < 50 && await look(); i++) await p.waitForTimeout(100); assert.equal(await look(), null, what + " didn't come back"); }; // it goes back little by little, slower on a busy machine
  const hold = (n, v) => p.evaluate(([n, v]) => { const B = window.__pad.buttons; while (B.length <= n) B.push({ pressed: false, value: 0 }); const b = B[n]; b.pressed = v > .1; b.value = v; }, [n, v]);
  for (const [n, x, y] of [[0, 1437, 533], [3, 1436, 385], [4, 210, 230], [5, 1496, 230], [6, 227, 140], [7, 1479, 140], [12, 269, 640], [15, 335, 703], [8, 369, 342], [16, 1332, 808], [17, 370, 810]]) {
    await hold(n, 1); await p.waitForTimeout(300); const d = await look(); assert.ok(d && d[0] <= x && d[2] >= x && d[1] <= y && d[3] >= y, n + ": " + d); if (n !== 6 && n !== 7) assert.ok(d[2] - d[0] < 330 && d[3] - d[1] < 260, n + " touches more than its place: " + d);
    await hold(n, 0); await back(n);
  }
  step("tester: each piece moves alone and comes back");
  await hold(6, .5); await p.waitForTimeout(400); const half = await look(); await hold(6, 1); await p.waitForTimeout(400); assert.notDeepEqual(await look(), half); await hold(6, 0); step("tester: the trigger goes down little by little");
  await hold(21, 1); await p.waitForTimeout(100); assert.equal(await p.textContent("#padKeys"), "Extra 22"); await hold(21, 0); step("tester: a button no picture has is still named");
  await hold(6, .5); await hold(7, 1); await hold(0, 1); await hold(15, 1); await hold(5, 1); await p.evaluate(() => { window.__pad.axes = [-.6, -.5, .7, .3]; }); await p.waitForTimeout(400);
  assert.equal(await p.textContent("#xyv0"), "X -0,60\nY -0,50"); assert.equal(await p.getAttribute("#xy2", "cx"), "35"); step("tester: X/Y of each stick");
  await p.screenshot({ path: process.env.SHOT || require("node:os").tmpdir() + "/testador.png" });
  for (const n of [0, 5, 6, 7, 15]) await hold(n, 0);
  for (const n of [0, 8, 9, 3]) await press(n); await press(1); // nothing does anything else here, and a short B neither
  const open = () => p.evaluate(() => document.querySelector("#padTest").open && document.querySelectorAll("dialog[open]").length === 1);
  await p.keyboard.press("Escape"); assert.ok(await open()); assert.equal(await p.isVisible("#padTest [data-close]"), false);
  await hold(1, 1); await p.waitForTimeout(700); assert.ok(await open()); await p.waitForTimeout(600); assert.equal(await open(), false); await hold(1, 0); step("tester: only B held for a second leaves");

  // which picture each controller gets, the same rules in the Android app
  const models = await p.evaluate(async () => { const { modelOf } = await import("./padview.js"); return [["GameSir-X2 Pro", "3537"], ["Xbox 360 Controller", "3537"], ["GameSir-G8 Galileo", "3537"], ["GameSir-G7 SE", "3537"], ["GameSir-Nova Lite", "3537"], ["GameSir-T4k", "3537"], ["Razer Kishi V2", "1532"], ["Razer Wolverine", "1532"], ["Backbone One PlayStation Edition", "358a"],
    ["Wireless Controller", "054c"], ["DualSense Wireless Controller", ""], ["PS4 Controller", "0f0d"], ["Xbox Wireless Controller", "045e"], ["8BitDo Ultimate", "2dc8"], ["Controle", ""]].map(a => modelOf(...a)).join(); });
  assert.equal(models, "tele,tele,tele,desl,desl,desl,tele,desl,tele,lado,lado,lado,desl,desl,desl");
  const js = fs.readFileSync(path.join(site, "padview.js"), "utf8"), java = fs.readFileSync(path.join(site, "../app/src/main/java/com/limelight/GbPadView.java"), "utf8");
  const rules = [...java.matchAll(/Pattern\.compile\("(.*?)", /g)].map(m => m[1].replaceAll("\\\\", "\\")); assert.equal(rules.length, 3); for (const r of rules) assert.ok(js.includes(`/${r}/i`), r);
  step("identification: the same in the page and in the app");

  const shot = process.env.SHOT || require("node:os").tmpdir() + "/testador.png";
  const ready = w => p.waitForFunction(w => { const c = document.querySelector("#padPic"); return c.width === w && c.getContext("2d").getImageData(c.width / 2, 520, 1, 1).data[3] === 255; }, w, { timeout: 15000 });
  for (const [id, model, names, spots] of [
    ["Wireless Controller (STANDARD GAMEPAD Vendor: 054c Product: 0ce6)", "lado", ["✕", "L1", "Touchpad"], [[0, 938, 521], [1, 1015, 446], [5, 1000, 230], [7, 960, 140], [14, 199, 446], [16, 600, 560], [17, 600, 296], [11, 766, 668]]],
    ["Xbox Wireless Controller (STANDARD GAMEPAD Vendor: 045e Product: 0b13)", "desl", ["A", "LB", "Captura"], [[0, 938, 525], [3, 938, 375], [4, 200, 230], [6, 240, 140], [13, 426, 717], [9, 698, 296], [17, 600, 400], [10, 262, 446]]]]) {
    await p.evaluate(id => { window.__pad.id = id; window.__pad.axes = [0, 0, 0, 0]; window.__rest = null; }, id); await plug(true);
    await p.evaluate(() => document.querySelector("#padTest").showModal()); await ready(1200); await p.waitForTimeout(700); await look();
    for (const [n, x, y] of spots) {
      await hold(n, 1); await p.waitForTimeout(300); const d = await look(); assert.ok(d && d[0] <= x && d[2] >= x && d[1] <= y && d[3] >= y, model + " " + n + ": " + d);
      await hold(n, 0); await back(model + " " + n);
    }
    await hold(0, 1); await hold(4, 1); await hold(17, 1); await hold(7, 1); await hold(15, 1); await hold(18, 1); await p.evaluate(() => { window.__pad.axes = [-.6, -.5, .7, .3]; }); await p.waitForTimeout(400);
    const said = await p.evaluate(() => [...document.querySelectorAll("#padKeys b")].map(b => b.textContent)); for (const n of [...names, "Extra 19"]) assert.ok(said.includes(n), said.join());
    assert.equal(await p.isVisible("#padExtra"), false);
    await p.screenshot({ path: shot.replace(".png", "-" + model + ".png") });
    for (const n of [0, 4, 17, 7, 15, 18]) await hold(n, 0);
    if (model === "lado") { await hold(1, 1); await p.waitForTimeout(1300); await hold(1, 0); }
  }
  step("tester: the other two pictures, their letters and the extra buttons");
  await p.touchscreen.tap(...await mid("#padModel")); await ready(1704); assert.equal(await p.evaluate(() => localStorage.getItem("gbPadModel:045e:0b13")), "tele");
  await press(0); await press(9); await p.waitForTimeout(200); assert.equal(await p.evaluate(() => localStorage.getItem("gbPadModel:045e:0b13")), "tele"); step("tester: a touch changes the picture, kept for that controller; its buttons don't");
  await p.evaluate(() => { window.__pad.id = "GameSir-X2 Pro (Vendor: 3537 Product: 1051)"; }); await p.waitForTimeout(100); assert.equal(await p.isVisible("#padExtra"), true); await p.waitForTimeout(700); await p.screenshot({ path: shot.replace(".png", "-tele.png") });
  await hold(1, 1); await p.waitForTimeout(1300); await hold(1, 0);

  // the way in: the first line of the settings, with the controller's name, and back to it
  await p.evaluate(() => document.querySelector("#gear").onclick()); await p.waitForTimeout(150); await p.screenshot({ path: shot.replace(".png", "-config.png") });
  const first1 = await p.evaluate(() => { const b = document.querySelector("#groups button"), r = b.getBoundingClientRect(); return { text: b.textContent, seen: r.top >= 0 && r.bottom <= innerHeight }; }); assert.deepEqual(first1, { text: "Testar controleGameSir-X2 Pro", seen: true });
  await press(12); await press(0); assert.ok(await p.evaluate(() => document.querySelector("#padTest").open && document.activeElement.id === "padTest")); await hold(1, 1); await p.waitForTimeout(1300); await hold(1, 0); await p.waitForTimeout(150);
  assert.ok((await at()).id.startsWith("Testar controle")); step("settings: the tester is the first line, opened with the controller and back to it");
  await browser.close(); server.close();
})().catch(e => { console.log("FAILED", e); process.exit(1); });
