// Drives a real browser through the page as an iPhone would: opens the link, starts the game, checks that the picture is
// decoded and holds A on a made-up controller. Run by e2e_test.go. Usage: node site.js <link> <profile folder> <step>
const { chromium } = require("playwright-core");
(async () => {
  const [link, profile, step] = process.argv.slice(2);
  const ctx = await chromium.launchPersistentContext(profile, { channel: "chrome", headless: true, viewport: { width: 874, height: 402 }, screen: { width: 402, height: 874 }, deviceScaleFactor: 3, hasTouch: true, isMobile: true,
    userAgent: "Mozilla/5.0 (iPhone; CPU iPhone OS 18_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.5 Mobile/15E148 Safari/604.1" });
  const p = await ctx.newPage();
  p.on("console", m => console.log("page:", m.text())); p.on("pageerror", e => console.log("page error:", e.message));
  await p.addInitScript(() => { localStorage.setItem("format", "wide"); window.held = 0; navigator.getGamepads = () => [{ connected: true, axes: [0.5, 0, 0, 0], index: 0, buttons: Array.from({ length: 17 }, (_, i) => ({ pressed: !!window.held && i === 0, value: 0 })) }]; });
  await p.goto(link);
  const ready = () => p.waitForSelector("#library:not([hidden]) [aria-current=true], #help:not([hidden])", { timeout: 40000 });
  await ready();
  if ((await p.textContent("#helpTitle")).startsWith("Este link é para mandar")) { // this browser is on the PC itself
    console.log("OWN PC"); await p.click("#retry"); await p.waitForSelector("#help", { state: "hidden" }); await ready();
  }
  if (step === "refused") { console.log("RESULT", await p.textContent("#helpTitle")); return ctx.close(); }
  console.log("GAMES", JSON.stringify(await p.$$eval(".game b", l => l.map(b => b.textContent))));
  if (step === "list") return ctx.close();
  const open = async which => { // the first tap picks a game that isn't in the middle yet
    await p.evaluate(which => { const g = [...document.querySelectorAll(".game")].find(which.name ? g => g.textContent.includes(which.name) : which.open ? g => g.querySelector("small") : g => g); if (g.getAttribute("aria-current") !== "true") g.click(); }, which);
    await p.tap("#play");
  };
  await open({ name: step.split(":")[1], open: step === "watch" }); // the open one, or the first one: Jogo Teste
  if (step.startsWith("swap:")) { await p.waitForSelector("#ask[open]", { timeout: 20000 }); console.log("ASKED", await p.textContent("#askText")); await p.click("#askOk"); }
  await p.waitForFunction(() => document.querySelector("#stage").classList.contains("live") && document.querySelector("#video").videoWidth !== 1280, null, { timeout: 90000 });
  await p.evaluate(() => { window.held = 1; });
  const at = () => p.evaluate(() => { const v = document.querySelector("#video"), q = v.getVideoPlaybackQuality(); return { w: v.videoWidth, h: v.videoHeight, frames: q.totalVideoFrames, full: !!document.fullscreenElement, sound: !document.querySelector("#sound").paused }; });
  console.log("PLAYING", JSON.stringify(await at()), await p.textContent("#overTitle"));
  await p.waitForTimeout(step === "reload" ? 45000 : step === "watch" ? 4000 : /^(quick|end|swap):/.test(step) ? 1000 : 12000); // e2e_test.go looks at the PC's virtual controller and screen meanwhile
  console.log("STILL", JSON.stringify(await at()));
  await p.screenshot({ path: profile + ".png" });
  if (step === "reload") { // in the middle of the game: the page comes back and gets the game again
    await p.reload(); await p.waitForSelector(".game", { timeout: 40000 }); await open({});
    await p.waitForFunction(() => document.querySelector("#stage").classList.contains("live") && document.querySelector("#video").videoWidth !== 1280, null, { timeout: 60000 });
    console.log("RELOADED", JSON.stringify(await at()));
  }
  await p.evaluate(() => document.exitFullscreen().catch(() => {})); await p.waitForTimeout(500);
  if (step.startsWith("end:")) { // back in the list, with the game still open; then closed on the PC, from the list
    await p.click("#leave"); await p.waitForSelector("#endOpen:not([hidden])"); console.log("OPEN", await p.textContent("#endOpen"));
    await p.click("#endOpen"); await p.click("#askOk"); await p.waitForSelector("#library:not([hidden])", { timeout: 40000 });
    await p.waitForSelector("#endOpen", { state: "hidden", timeout: 20000 }); console.log("ENDED", await p.locator(".game small").count());
    await ctx.close(); return;
  }
  await p.click("#leave"); await p.waitForSelector("#library:not([hidden])"); await p.waitForTimeout(1500);
  await ctx.close();
})().catch(e => { console.log("FAILED", e.message); process.exit(1); });
