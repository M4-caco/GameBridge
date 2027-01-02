// As peças do testador do app (site/pads/lado e desl) tiradas dos dois SVGs de Testador-de-controle.html, no formato que
// padview.js e GbPadView.java já desenham. Uso: node pecas.cjs PASTA_PADS
const { chromium } = require("/opt/node-tools/node_modules/playwright-core"), fs = require("fs"), { execFileSync } = require("child_process");
const K = 1.25, OUT = process.argv[2]; // 1200x760 -> 1500x950: o anel do analógico (68) cai no raio que os dois desenham (85)
const M = {
  lado: { svg: "padSvg", op: "simetrico", s0: [445, 515], s2: [755, 515], d: "", x: "", pct: ["pctL2", "pctR2"],
    p: { 0: "btn-cross", 1: "btn-circle", 2: "btn-square", 3: "btn-triangle", 4: "btn-l1", 5: "btn-r1", 6: "trig-l2", 7: "trig-r2", 8: "btn-create", 9: "btn-options", 17: "btn-touchpad" } },
  desl: { svg: "xbox-padSvg", op: "assimetrico", s0: [296, 342], s2: [748, 496], x: "xbox-", pct: ["xbox-pctLT", "xbox-pctRT"],
    p: { 0: "xbox-btn-a", 1: "xbox-btn-b", 2: "xbox-btn-x", 3: "xbox-btn-y", 4: "xbox-btn-lb", 5: "xbox-btn-rb", 6: "xbox-trig-lt", 7: "xbox-trig-rt", 8: "xbox-btn-view", 9: "xbox-btn-menu" } },
};
// recorta o print e, atrás da carcaça, tira o que ela tapa
const PY = `
import sys
from PIL import Image, ImageChops
i = Image.open("/tmp/peca.png").convert("RGBA")
if sys.argv[2] == "1": i.putalpha(ImageChops.multiply(i.getchannel("A"), ImageChops.invert(Image.open("/tmp/casca.png").getchannel("A"))))
x = i.getbbox(); i.crop(x).save(sys.argv[1], quality=92, method=6, alpha_quality=100); print(x[0], x[1])`;
(async () => {
  const b = await chromium.launch({ executablePath: "/usr/bin/google-chrome" });
  for (const [nome, m] of Object.entries(M)) {
    const D = `${OUT}/${nome}`, pos = {}, cruz = ["up", "down", "left", "right"].map(d => `${m.x}dpad-${d}`), cap = [`${m.x}cap-l`, `${m.x}cap-r`];
    fs.rmSync(D, { recursive: true, force: true }); fs.mkdirSync(D, { recursive: true });
    const p = await b.newPage({ viewport: { width: 1200, height: 760 }, deviceScaleFactor: K });
    await p.addInitScript(() => { window.requestAnimationFrame = () => 0; });
    await p.goto("file://" + __dirname + "/Testador-de-controle.html");
    await p.evaluate(([op, pct]) => { document.querySelector(`[value=${op}]`).click(); pct.forEach(i => document.getElementById(i).remove()); }, [m.op, m.pct]);
    await p.addStyleTag({ content: `* { transition: none !important } html, body { background: transparent !important } body { padding: 0 !important; display: block !important } body > *:not(.stage) { display: none !important }
      .stage { width: 1200px !important; padding: 0 !important; border: 0 !important; background: none !important; box-shadow: none !important } .trig-shell { filter: none !important } .trig-group, .btn-part { transform: none !important }
      .so * { visibility: hidden } .so .ver, .so .ver * { visibility: visible }` });
    const foto = f => p.screenshot({ path: f, omitBackground: true });
    const tira = async (k, ids, aceso) => {
      await p.evaluate(([svg, ids, aceso]) => {
        const s = document.getElementById(svg); s.classList.add("so"); s.querySelectorAll(".ver").forEach(e => e.classList.remove("ver", "pressed"));
        for (const i of ids) { const e = document.getElementById(i); e.classList.add("ver"); e.classList.toggle("pressed", !!aceso); e.style.setProperty("--v", aceso ? 1 : 0); }
      }, [m.svg, ids, aceso]);
      await foto("/tmp/peca.png"); pos[k] = execFileSync("python3", ["-I", "-c", PY, `${D}/${k}.webp`, /^[4-7]x?$/.test(k) ? "1" : "0"]).toString().trim().split(" ").map(Number);
    };
    const mexe = [...Object.values(m.p), ...cruz, ...cap];
    await p.evaluate(ids => ids.forEach(i => { document.getElementById(i).style.display = "none"; }), mexe);
    await foto("/tmp/casca.png"); execFileSync("python3", ["-I", "-c", `from PIL import Image; Image.open("/tmp/casca.png").convert("RGBA").save("${D}/fundo.webp", quality=94, method=6, alpha_quality=100)`]);
    await p.evaluate(ids => ids.forEach(i => { document.getElementById(i).style.display = ""; }), mexe);
    for (const [n, id] of Object.entries(m.p)) { await tira(n, [id]); await tira(n + "x", [id], true); }
    await tira("cruz", cruz); for (let i = 0; i < 4; i++) await tira(12 + i + "x", [cruz[i]], true);
    await tira("s0", [cap[0]]); await tira("s2", [cap[1]]);
    pos._ = { size: [1200 * K, 760 * K], s0: m.s0.map(v => v * K), s2: m.s2.map(v => v * K), down: 18, percent: [215, 1285, 72] };
    fs.writeFileSync(`${D}/pos.json`, JSON.stringify(pos)); await p.close();
  }
  await b.close();
})();
