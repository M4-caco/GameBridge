// PRO2SIR in the browser: made for the iPhone, works on others. This page has no secrets and no server: it talks straight
// to the PC over WebRTC, with some help to find it from another network (relay.js).
// The link's part after "#" never leaves the phone; it says where the PC is, which certificate it must show, and
// carries a secret that works once. From then on the phone has a key of its own.
import { meet, stun } from "./relay.js";

const $ = s => document.querySelector(s);
const el = (tag, text) => { const e = document.createElement(tag); if (text) e.textContent = text; return e; };
const wait = ms => new Promise(r => setTimeout(r, ms));
const utf8 = s => new TextEncoder().encode(s);
const b64 = b => btoa(String.fromCharCode(...new Uint8Array(b)));
const unb64 = s => Uint8Array.from(atob(s.replace(/-/g, "+").replace(/_/g, "/")), c => c.charCodeAt(0));
const hex = b => [...new Uint8Array(b)].map(x => x.toString(16).padStart(2, "0")).join("");
const join = (...parts) => { const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0)); let at = 0; for (const p of parts) { out.set(p, at); at += p.length; } return out; };
const sha256 = async b => new Uint8Array(await crypto.subtle.digest("SHA-256", b));
const colons = fp => hex(fp).toUpperCase().match(/../g).join(":");
async function hmac(key, msg) {
  const k = await crypto.subtle.importKey("raw", key, { name: "HMAC", hash: "SHA-256" }, false, ["sign"]);
  return new Uint8Array(await crypto.subtle.sign("HMAC", k, msg));
}

// what this device is, for the texts: the page also works on Android and on computers
const kind = /iPhone|iPod/.test(navigator.userAgent) ? "iPhone" : /Android/.test(navigator.userAgent) ? "Android" : navigator.maxTouchPoints > 1 && /Mac/.test(navigator.userAgent) ? "iPad" : "computador";
const mobile = kind !== "computador", thing = mobile ? "aparelho" : "computador";

// ---- what the phone remembers: one entry for each PC, by its certificate
const db = new Promise((ok, no) => {
  const r = indexedDB.open("pro2sir", 1);
  r.onupgradeneeded = () => r.result.createObjectStore("pcs", { keyPath: "id" });
  r.onsuccess = () => ok(r.result); r.onerror = () => no(r.error);
});
const inDB = async (mode, f) => { const s = (await db).transaction("pcs", mode).objectStore("pcs"); return new Promise((ok, no) => { const r = f(s); r.onsuccess = () => ok(r.result); r.onerror = () => no(r.error); }); };
const remember = pc => inDB("readwrite", s => s.put({ ...pc, used: Date.now() }));
const forget = pc => inDB("readwrite", s => s.delete(pc.id));
const lastPC = async () => (await inDB("readonly", s => s.getAll())).sort((a, b) => b.used - a.used)[0];

// ---- the link (encodeLink in host/web.go)
function readLink(text) {
  try {
    const b = unb64(text.slice(text.indexOf("#") + 1).trim());
    if (b[0] !== 1 || b.length < 56) return null;
    const link = { port: b[1] << 8 | b[2], fp: b.slice(3, 35), secret: b.slice(35, 51), addrs: [] };
    for (let i = 51; i < b.length;) {
      const n = b[i] === 4 ? 4 : 16, ip = b.slice(i + 1, i + 1 + n);
      if (ip.length !== n) return null;
      link.addrs.push(n === 4 ? ip.join(".") : hex(ip).match(/.{4}/g).join(":"));
      i += 1 + n;
    }
    return link;
  } catch { return null; }
}

// ---- the connection
class Refused extends Error {}
class Unreachable extends Error { constructor(why) { super(why); this.why = why; } } // why: see meet in relay.js
class OwnPC extends Error {}

let conn = null; // the live connection
class Connection {
  // open connects as id (a link or this phone's key), known to the PC by its knock. Straight to its addresses, or away:
  // both sides agree on a path first.
  async open({ fp, port, addrs, id, knock, away }) {
    const pc = this.pc = new RTCPeerConnection({ bundlePolicy: "max-bundle", iceServers: away ? stun : [] });
    this.ctl = pc.createDataChannel("control", { negotiated: true, id: 0 });
    this.pad = pc.createDataChannel("pad", { negotiated: true, id: 1, ordered: false, maxRetransmits: 0 });
    this.pad.binaryType = this.ctl.binaryType = "arraybuffer";
    this.waiting = new Map(); this.closed = false; this.fp = fp;
    this.ctl.onmessage = e => this.hear(e.data);
    await pc.setLocalDescription();
    const mine = /a=fingerprint:sha-256 ([0-9A-F:]+)/i.exec(pc.localDescription.sdp)[1];
    this.myFP = Uint8Array.from(mine.split(":"), x => parseInt(x, 16));
    const name = id + "/" + hex(crypto.getRandomValues(new Uint8Array(8)));
    const challenge = this.next("challenge");
    if (away) await this.agree(knock);
    // the PC's half, written here: only a PC with this very certificate can finish the handshake
    else await pc.setRemoteDescription({ type: "answer", sdp: ["v=0", "o=- 1 1 IN IP4 127.0.0.1", "s=-", "t=0 0", "a=group:BUNDLE 0", "a=ice-lite",
      "m=application 9 UDP/DTLS/SCTP webrtc-datachannel", "c=IN IP4 0.0.0.0", "a=mid:" + /a=mid:(\S+)/.exec(pc.localDescription.sdp)[1],
      "a=ice-ufrag:" + name, "a=ice-pwd:" + knock, "a=fingerprint:sha-256 " + colons(fp), "a=setup:passive", "a=sctp-port:5000", "a=max-message-size:65536",
      ...addrs.map((a, i) => `a=candidate:${i + 1} 1 udp ${2130706431 - i * 256} ${a} ${port} typ host`), "a=end-of-candidates", ""].join("\r\n") });
    const c = await Promise.race([challenge, wait(away ? 12000 : 5000)]);
    if (!c) { this.close(); throw new Unreachable(away && "blocked"); }
    pc.onconnectionstatechange = async () => { // "disconnected" is often only a Wi-Fi hiccup
      if (["failed", "closed"].includes(pc.connectionState)) return this.lost();
      if (pc.connectionState === "disconnected") { await wait(8000); if (pc.connectionState === "disconnected") this.lost(); }
    };
    this.ctl.onclose = () => this.lost();
    this.own = c.own; // this browser runs on the PC itself
    return unb64(c.challenge);
  }
  async agree(knock) {
    const pc = this.pc;
    await Promise.race([wait(3000), new Promise(ok => { const done = () => pc.iceGatheringState === "complete" && ok(); pc.onicegatheringstatechange = done; done(); })]);
    const a = await meet(knock, pc.localDescription.sdp), certs = a.sdp?.match(/^a=fingerprint:.*$/gm);
    // here too, only the PC with the very certificate from the link
    if (!certs?.every(l => l.trim().toUpperCase() === "A=FINGERPRINT:SHA-256 " + colons(this.fp))) { this.close(); throw new Unreachable(a.why || "blocked"); }
    await pc.setRemoteDescription({ type: "answer", sdp: a.sdp });
  }
  lost() { if (this.closed) return; this.close(); if (conn === this) onLost(); }
  close() { this.closed = true; this.pc.close(); for (const w of this.waiting.values()) w.no(new Unreachable()); this.waiting.clear(); }
  send(o) { if (this.ctl.readyState === "open") this.ctl.send(JSON.stringify(o)); }
  next(t) { return new Promise((ok, no) => this.waiting.set(t, { ok, no })); }
  ask(o, answer = o.t) { const p = this.next(answer); this.send(o); return p; }
  hear(data) {
    if (typeof data !== "string") { // a piece of a cover
      const c = this.cover; if (!c) return;
      c.parts.push(data); c.left -= data.byteLength;
      if (c.left <= 0) { this.cover = null; this.waiting.get("cover")?.ok(new Blob(c.parts)); }
      return;
    }
    const m = JSON.parse(data), t = m.t === "refused" ? "welcome" : m.t === "error" ? ({ play: "playing", icon: "icon" })[m.for] || m.for : m.t;
    if (m.t === "ended") return onEnded(m.msg);
    if (m.t === "hold") return onHold(m.on);
    if (m.t === "cover" && m.size) { this.cover = { left: m.size, parts: [] }; return; }
    const w = this.waiting.get(t); this.waiting.delete(t);
    if (!w) return;
    if (m.t === "refused") w.no(new Refused(m.msg)); else if (m.t === "error") w.no(new Error(m.msg)); else w.ok(m.t === "cover" ? null : m);
  }
  // transcript in host/web.go: ties the proof to this connection alone
  async transcript(challenge, pub) { return join(utf8("PRO2SIR web 1\0"), challenge, this.fp, this.myFP, await sha256(pub)); }
}

const sign = async (key, msg) => new Uint8Array(await crypto.subtle.sign({ name: "ECDSA", hash: "SHA-256" }, key, msg));

let useHere = false; // use the link on the PC that made it

// enterWithLink registers this phone. It remembers its key before saying hello, so a page closed halfway wastes nothing.
async function enterWithLink(link, id, away, halfway) {
  const c = new Connection(), knock = async what => b64(await hmac(link.secret, utf8(what))).replace(/=+$/, "");
  const challenge = await c.open({ ...link, id, away, knock: await knock("knock") });
  if (c.own && !useHere) { c.close(); throw new OwnPC(); } // the link stays good
  let pc = halfway;
  if (!pc) {
    const keys = await crypto.subtle.generateKey({ name: "ECDSA", namedCurve: "P-256" }, false, ["sign", "verify"]); // can't be copied out of this phone
    const pub = new Uint8Array(await crypto.subtle.exportKey("spki", keys.publicKey));
    pc = { id: hex(link.fp), fp: link.fp, port: link.port, addrs: link.addrs, key: keys.privateKey, pub, keyID: hex((await sha256(pub)).slice(0, 8)), knock: await knock("again"), link: id, halfway: true };
    await remember(pc);
  }
  const msg = await c.transcript(challenge, pc.pub);
  const w = await c.ask({ t: "hello", hello: { id, kind, pub: b64(pc.pub), mac: b64(await hmac(link.secret, join(utf8("enter"), msg))), sig: b64(await sign(pc.key, msg)) } }, "welcome");
  return ready(c, w, pc);
}

async function enterAgain(pc, away) {
  const c = new Connection();
  const challenge = await c.open({ fp: pc.fp, port: pc.port, addrs: pc.addrs, id: pc.keyID, knock: pc.knock, away });
  const w = await c.ask({ t: "hello", hello: { id: pc.keyID, sig: b64(await sign(pc.key, await c.transcript(challenge, pc.pub))) } }, "welcome");
  return ready(c, w, pc);
}

// ready also prepares picture and sound, so a game opens faster.
async function ready(c, welcome, pc) {
  c.welcome = welcome; delete pc.halfway;
  if (welcome.addrs.length) pc.addrs = welcome.addrs; // the PC's address may have changed since
  await remember(pc);
  c.media = new MediaStream();
  c.pc.ontrack = e => {
    if ("jitterBufferTarget" in e.receiver) e.receiver.jitterBufferTarget = 0;
    if ("playoutDelayHint" in e.receiver) e.receiver.playoutDelayHint = 0;
    if (e.track.kind === "video") c.media.addTrack(e.track); else $("#sound").srcObject = new MediaStream([e.track]);
  };
  c.pc.addTransceiver("video", { direction: "recvonly" }); c.pc.addTransceiver("audio", { direction: "recvonly" });
  await c.pc.setLocalDescription();
  const a = await c.ask({ t: "sdp", sdp: c.pc.localDescription.sdp });
  await c.pc.setRemoteDescription({ type: "answer", sdp: a.sdp });
  conn = c;
}

// ---- screens
const show = id => ["wait", "help", "library"].forEach(s => $("#" + s).hidden = s !== id);
const waiting = text => { $("#waitTitle").textContent = text; show("wait"); };
function help(title, text, list = [], retry) {
  $("#helpTitle").textContent = title; $("#helpText").textContent = text; $("#helpText").hidden = !text;
  $("#helpList").replaceChildren(...list.map(t => el("li", t))); $("#helpList").hidden = !list.length;
  $("#copy").hidden = true;
  $("#retry").textContent = "Tentar de novo"; $("#retry").hidden = !retry; $("#retry").onclick = retry; show("help");
}
// On iOS other browsers need a permission to reach the home network, and Safari doesn't. Safari says Version/ and no other name.
const iosNotSafari = /iPhone|iPad|iPod/.test(navigator.userAgent) && !navigator.standalone && (!/Version\//.test(navigator.userAgent) || /(EdgiOS|OPT|DuckDuckGo|Ddg)\//.test(navigator.userAgent));
$("#copy").onclick = () => navigator.clipboard.writeText(location.href).then(() => toast("Link copiado. Agora cole no Safari."), () => toast("Não deu para copiar. Toque no endereço, em cima, e copie."));
let toastT;
const toast = text => { $("#toast").textContent = text; $("#toast").hidden = false; clearTimeout(toastT); toastT = setTimeout(() => $("#toast").hidden = true, 5000); };

async function start() {
  const link = location.hash.length > 1 ? readLink(location.hash) : null;
  waiting("Conectando ao PC…"); $("#pc").textContent = ""; $("#pc").className = "";
  try {
    if (!window.RTCPeerConnection || !crypto.subtle) return help("Este navegador não serve", kind === "iPhone" ? "Abra este link no Safari, com o iPhone atualizado." : "Abra este link no Chrome, no Edge ou no Safari, atualizado.");
    let known = link ? await inDB("readonly", s => s.get(hex(link.fp))) : await lastPC();
    const linkID = link && hex((await hmac(link.secret, utf8("id"))).slice(0, 8));
    if (!link && !known) return help("Peça um link", location.hash.length > 1 ? "Este link está incompleto. Peça para mandarem de novo." : "Para jogar, peça o link para o dono do PC: ele cria no PRO2SIR e manda por mensagem.");
    const enter = away => {
      if (!link || (known?.link === linkID && !known.halfway)) return enterAgain(known, away);
      if (known?.link !== linkID) return enterWithLink(link, linkID, away); // not used on this phone yet
      return Promise.any([enterWithLink(link, linkID, away, known), enterAgain(known, away)]).catch(e => { throw e.errors[0]; }); // no telling if the PC got the first hello
    };
    const next = (say, away) => async e => {
      if (!(e instanceof Unreachable) || e.why === "blocked") throw e;
      waiting(say);
      if (link) known = await inDB("readonly", s => s.get(hex(link.fp)));
      return enter(away).catch(x => { throw x instanceof Unreachable && !x.why ? e : x; }); // the last try has no reason of its own
    };
    await enter().catch(next("Procurando um caminho até o PC…", true)).catch(next("Ainda procurando o PC…")); // a device that just woke up may need one more
  } catch (e) {
    if (e instanceof OwnPC) {
      help("Este link é para mandar para outra pessoa", "Você abriu o link no próprio PC dos jogos. Ele vale uma vez só, então não usei: copie a mensagem de novo no PRO2SIR e mande para quem vai jogar.", [], () => { useHere = true; start(); });
      return $("#retry").textContent = "Usar neste computador mesmo";
    }
    if (e instanceof Refused) return help("Este " + thing + " não tem acesso", "O link já foi usado, venceu ou foi cancelado. Peça um link novo para o dono do PC.");
    if (!(e instanceof Unreachable)) { console.error(e); return help("Algo deu errado", e.message, [], start); }
    if (!navigator.onLine) return help("Este " + thing + " está sem internet", mobile ? "Ligue o Wi-Fi ou os dados móveis." : "Confira a conexão deste computador.", [], start);
    if (iosNotSafari && e.why !== "silent") {
      help("Abra no Safari", "O iPhone costuma impedir outros navegadores de chegar ao PC. O link continua valendo.", [
        "Toque em “Copiar link”.",
        "Abra o Safari, cole no endereço e toque em Ir.",
        "Já é no Safari que não vai? Veja se o PC está ligado e se o iPhone está no mesmo Wi-Fi dele.",
        "Prefere continuar aqui? Em Ajustes → Privacidade e Segurança → Rede Local, ligue este navegador."], start);
      $("#copy").hidden = !link;
      return;
    }
    if (e.why === "blocked") return help("A internet não deixou conectar", "O PC está ligado e respondeu, mas a internet dos dois lados não deixa um falar direto com o outro.", [
      mobile ? "Troque de rede: se está no Wi-Fi, tente os dados móveis; se está nos dados móveis, tente um Wi-Fi." : "Troque de rede: por exemplo, use a internet do celular neste computador.",
      "Desligue a VPN, se tiver uma.",
      "Na mesma rede do PC sempre funciona."], start);
    if (e.why === "silent") return help("O PC não respondeu", "", [
      "O PC precisa estar ligado e com internet, com o PRO2SIR aberto. Peça para o dono conferir.",
      link ? "O link vale uma vez e tem prazo. Se já passou, peça outro." : `Se o dono do PC removeu este ${thing}, peça um link novo.`,
      "O dono também pode ter desligado “Jogar no navegador fora de casa” no PRO2SIR. Aí só funciona na mesma rede do PC."], start);
    return help("Não consegui chegar ao PC", "", [
      "O PC precisa estar ligado, com o PRO2SIR aberto.",
      `Em casa, este ${thing} precisa estar na mesma rede do PC, com a VPN desligada.`,
      "Fora de casa, a internet dos dois lados precisa deixar os aparelhos se falarem direto. Teste com outra rede" + (mobile ? ", por exemplo os dados móveis." : ", por exemplo a internet do celular."),
      link ? "O link vale uma vez e tem prazo. Se já passou, peça outro." : `Se o dono do PC removeu este ${thing}, peça um link novo.`], start);
  }
  $("#pc").textContent = conn.welcome.pc; $("#pc").className = "on";
  await library();
}

let watchNow = new URLSearchParams(location.search).has("assistir");
const covers = new Map();
async function library() {
  show("library");
  const c = conn, { games } = await c.ask({ t: "games" });
  $("#none").hidden = games.length > 0;
  const open = games.find(g => g.close); // left open: it goes on running on the PC
  $("#endOpen").hidden = !open; $("#endOpen").textContent = "Encerrar " + open?.name; $("#endOpen").onclick = () => endGame(open.name);
  const tiles = games.map(g => {
    const b = el("button"), cover = el("div", g.name.trim()[0]?.toUpperCase());
    b.className = "game"; cover.className = "cover"; cover.setAttribute("aria-hidden", "true");
    b.append(cover, el("b", g.name)); if (g.open) b.append(el("small", g.by ? "● " + g.by + " está jogando. Toque para assistir" : "Aberto agora"));
    b.onclick = () => play(g);
    return { g, b, cover };
  });
  $("#games").replaceChildren(...tiles.map(t => t.b));
  if (watchNow) { // opened by "Assistir" in the PC's window
    watchNow = false; const g = games.find(g => g.by);
    if (g) play(g); else toast("Ninguém está jogando agora.");
  }
  for (const { g, cover } of tiles) { // one at a time, so a tap on a game never waits behind pictures
    if (!g.cover) continue;
    if (!covers.has(g.id)) { while (game && !c.closed) await wait(500); if (c.closed) return; covers.set(g.id, await c.ask({ t: "cover", id: g.id }).then(b => b && URL.createObjectURL(b), () => null)); }
    if (covers.get(g.id)) { const i = el("img"); i.alt = ""; i.src = covers.get(g.id); cover.replaceChildren(i); }
  }
}

const ask = (title, text, ok) => new Promise(done => {
  const d = $("#ask"); $("#askTitle").textContent = title; $("#askText").textContent = text; $("#askOk").textContent = ok;
  d.returnValue = ""; d.onclose = () => done(d.returnValue === "ok"); d.showModal();
  $("#askOk").onclick = e => { e.preventDefault(); d.close("ok"); done(true); }; // still inside the tap: the iPhone needs one for full screen
});

// ---- the game
// The sound has its own player: the video's stays muted, so the iPhone lets it play at any time and its mute button,
// which starts pressed in full screen, silences nothing.
const video = $("#video"), sound = $("#sound"), stage = $("#stage");
let game = null, lock = null;

// The iPhone lets only a <video> fill the screen, only from a tap, and only once it has a picture. So the video always
// has one: a black "opening" card, which gives way to the game's own picture without leaving full screen.
const card = document.createElement("canvas"); card.width = 1280; card.height = 592;
const cardStream = card.captureStream ? card.captureStream(10) : null;
function drawCard(text) {
  const g = card.getContext("2d"); g.fillStyle = "#0F0F0F"; g.fillRect(0, 0, 1280, 592);
  g.fillStyle = "#FF6A00"; g.fillRect(600, 360, 80, 6);
  g.fillStyle = "#F2F2F2"; g.font = "700 44px -apple-system, system-ui, sans-serif"; g.textAlign = "center"; g.fillText(text, 640, 310, 1200);
}
let cardT;
function showCard(text) {
  clearInterval(cardT); drawCard(text); cardT = setInterval(() => drawCard(text), 200); // a still canvas sends no pictures
  if (video.srcObject !== cardStream) video.srcObject = cardStream;
  video.play().catch(() => {});
}

const inFull = () => !!(document.fullscreenElement || video.webkitDisplayingFullscreen);
async function goFull() {
  sound.play().catch(() => {}); // both need a tap
  try {
    if (inFull()) return;
    if (document.fullscreenEnabled) { await stage.requestFullscreen({ navigationUI: "hide" }); screen.orientation?.lock?.("landscape").catch(() => {}); }
    else video.webkitEnterFullscreen();
  } catch (e) { console.warn("tela cheia:", e); }
  overlay();
}
function overlay() {
  const live = !game || inFull() || (game.watch && game.live && kind === "computador") || (!document.fullscreenEnabled && !video.webkitSupportsFullscreen && !!game.live);
  stage.classList.toggle("live", live);
  $("#end").hidden = !game?.close; $("#overTitle").textContent = game?.name || ""; $("#overText").textContent = game?.live ? "" : "Abrindo no PC…";
}

function size() {
  const w = Math.max(screen.width, screen.height) * devicePixelRatio, h = Math.min(screen.width, screen.height) * devicePixelRatio;
  const q = $("#quality").value, near = conn.welcome.near;
  let k = q === "720" ? 720 / h : q === "1080" || !near ? 1080 / h : 1;
  k = Math.min(k, 1, 3840 / w);
  const W = Math.round(w * k / 2) * 2, H = Math.round(h * k / 2) * 2;
  return { w: W, h: H, fps: 60, kbps: Math.round(W * H * 60 * (near ? 0.13 : 0.06) / 1000) };
}

// Safari doesn't tell Wi-Fi from mobile data: there, being away from the PC's network is enough to warn.
const net = navigator.connection;
let dataOk = false; // the person said yes, until the network changes
net?.addEventListener?.("change", () => dataOk = false);
const mayCost = () => mobile && !dataOk && !conn.welcome.near && (net?.type ? net.type === "cellular" : true);

async function play(g, force) {
  const c = conn;
  if (!c || c.closed) return start();
  if (mayCost()) {
    const use = (size().kbps * 3600 / 8e6).toFixed(1).replace(".", ",");
    if (!await ask(net?.type ? "Você está nos dados móveis" : "Você está no Wi-Fi?", `Jogar gasta até ${use} GB por hora. ` + (net?.type ? "No Wi-Fi não gasta o seu plano." : "Nos dados móveis, isso sai do seu plano."), "Jogar assim mesmo")) return;
    dataOk = true;
  }
  game = { id: g.id, name: g.by ? g.by + " em " + g.name : g.name, live: false, watch: !!g.by }; stage.hidden = false;
  if (game.watch && !mobile) sound.play().catch(() => {}); else goFull(); // on a computer, watching stays in its window
  showCard("Abrindo " + g.name + "…"); overlay();
  navigator.wakeLock?.request("screen").then(l => lock = l).catch(() => {});
  try {
    c.send({ t: "play", Play: { game: g.id, force: !!force, watch: !!g.by, ...size() } });
    const { close } = await c.next("playing");
    if (game) { game.close = close; overlay(); }
  } catch (e) {
    leave(true);
    if (e.message.startsWith("busy:")) { if (await ask("Fechar o jogo que está aberto?", `${e.message.slice(5)} está aberto no PC. O que não foi salvo nele se perde.`, "Fechar e abrir " + g.name)) play(g, true); return; }
    if (!(e instanceof Unreachable)) toast(e.message);
    return;
  }
  whenPicture(c);
}

const decoded = async c => [...(await c.pc.getReceivers().find(r => r.track.kind === "video").getStats()).values()].find(s => s.type === "inbound-rtp")?.framesDecoded || 0;
async function whenPicture(c) { // the game's picture takes the card's place when the first new one arrives
  for (const mine = game; game === mine && !game.live && !c.closed; await wait(100)) {
    const n = await decoded(c);
    if (game === mine && !game.held && !game.live && n > (c.before || 0)) {
      clearInterval(cardT); video.srcObject = c.media; video.play().catch(() => {});
      game.live = true; overlay();
    }
  }
}

async function leave(quiet) {
  if (!game) return;
  game = null; clearInterval(cardT);
  if (video.webkitDisplayingFullscreen) video.webkitExitFullscreen();
  if (document.fullscreenElement) document.exitFullscreen().catch(() => {});
  stage.hidden = true; sound.pause(); lock?.release().catch(() => {}); lock = null;
  sendPads(true);
  if (!conn || conn.closed) return;
  if (!quiet) conn.send({ t: "stop" });
  conn.before = [...(await conn.pc.getStats()).values()].find(s => s.type === "inbound-rtp" && s.kind === "video")?.framesDecoded || 0;
  showCard("PRO2SIR");
  if (!quiet) library().catch(() => {});
}
async function endGame(name) { // closes it on the PC; leaving only stops the picture
  const c = conn;
  if (!await ask("Encerrar " + name + "?", "O jogo fecha no PC. O que não foi salvo se perde.", "Encerrar")) return;
  if (c.closed) return;
  leave(true); waiting("Fechando no PC…");
  await c.ask({ t: "close" }).catch(e => toast(e.message || "Não deu para fechar agora."));
  if (!c.closed) library().catch(start);
}
async function onHold(on) { // for a moment there is something else than the game on the PC's screen
  const mine = game, c = conn; if (!mine) return;
  mine.held = on;
  if (!on) return whenPicture(c);
  mine.live = false; showCard("Voltando ao jogo…"); overlay();
  c.before = await decoded(c);
}
function onEnded(msg) { if (game) { leave(); if (msg) toast(msg); } }
function onLost() { const was = game; if (was) leave(true); toast("A conexão com o PC caiu."); start(); }

video.onclick = () => sound.play().catch(() => {}); video.ondblclick = () => game && goFull(); // sound may need a click first
$("#full").onclick = goFull; $("#leave").onclick = () => leave(); $("#end").onclick = () => endGame(game.name);
video.addEventListener("pause", () => { if (game) video.play().catch(() => {}); }); // the iPhone's player has a pause button; a game doesn't stop
for (const e of ["webkitbeginfullscreen", "webkitendfullscreen"]) video.addEventListener(e, () => { overlay(); if (game) video.play().catch(() => {}); });
document.addEventListener("fullscreenchange", overlay);
document.addEventListener("visibilitychange", () => {
  if (document.visibilityState !== "visible") return;
  if (game) { video.play().catch(() => {}); sound.play().catch(() => {}); navigator.wakeLock?.request("screen").then(l => lock = l).catch(() => {}); }
});

// ---- controllers. A timer, not requestAnimationFrame: that one stops while the iPhone's own player is on screen.
let seq = 0, lastPads = "", lastSent = 0, exitAt = 0, nav = {};
// The browser may list a controller that isn't one ahead of the real one, and a game listens to the first: the first here
// is the one whose buttons are used.
const used = [];
function pads() {
  const all = [...(navigator.getGamepads?.() || [])].filter(p => p && p.connected);
  for (const p of all) if (!used.includes(p.index) && p.buttons.some(b => b.pressed)) used.push(p.index);
  const on = used.map(i => all.find(p => p.index === i)).filter(Boolean);
  return on.length ? on.slice(0, 4) : all.slice(0, 1);
}
function sendPads(none) {
  const list = none ? [] : pads(), v = new DataView(new ArrayBuffer(2 + 15 * list.length));
  const axis = x => Math.round(Math.max(-1, Math.min(1, x || 0)) * 32767);
  list.forEach((p, i) => {
    const at = 2 + 15 * i; let bits = 0;
    p.buttons.forEach((b, n) => { if (n < 17 && b.pressed) bits |= 1 << n; });
    v.setUint8(at, i); v.setUint32(at + 1, bits >>> 0);
    v.setUint8(at + 5, Math.round((p.buttons[6]?.value || 0) * 255)); v.setUint8(at + 6, Math.round((p.buttons[7]?.value || 0) * 255));
    [0, 1, 2, 3].forEach(n => v.setInt16(at + 7 + 2 * n, axis(p.axes[n])));
  });
  const now = performance.now(), sig = new Uint8Array(v.buffer, 2).join();
  if (sig === lastPads && now - lastSent < 50 && !none) return; // again now and then: packets may get lost
  lastPads = sig; lastSent = now; seq = seq + 1 & 0xffff; v.setUint16(0, seq);
  if (conn?.pad.readyState === "open") conn.pad.send(v.buffer);
}
setInterval(() => {
  const p = pads()[0];
  if (game) {
    sendPads();
    const out = p && [4, 5, 8, 9].every(n => p.buttons[n]?.pressed); // LB + RB + Select + Start
    if (!out) exitAt = 0; else if (!exitAt) exitAt = performance.now(); else if (performance.now() - exitAt > 900) { exitAt = 0; leave(); }
    return;
  }
  if (p) navigate(p);
}, 4);
function navigate(p) {
  const x = p.axes[0] || 0, y = p.axes[1] || 0, on = { a: p.buttons[0]?.pressed, up: p.buttons[12]?.pressed || y < -.6, down: p.buttons[13]?.pressed || y > .6, left: p.buttons[14]?.pressed || x < -.6, right: p.buttons[15]?.pressed || x > .6 };
  const now = performance.now();
  for (const k in on) {
    if (!on[k]) { nav[k] = 0; continue; }
    if (nav[k] && (k === "a" || now < nav[k])) continue;
    nav[k] = now + (nav[k] ? 130 : 350);
    if (k === "a") document.activeElement?.click?.(); else move(k);
  }
}
function move(dir) {
  const all = [...document.querySelectorAll("button, select, input")].filter(e => e.offsetParent && (!$("#ask").open || $("#ask").contains(e)));
  const now = document.activeElement, from = all.includes(now) ? now.getBoundingClientRect() : null;
  if (!from) return ($(".game") || all[0])?.focus();
  const v = dir === "up" || dir === "down", sign = dir === "up" || dir === "left" ? -1 : 1;
  const mid = r => [r.left + r.width / 2, r.top + r.height / 2], [fx, fy] = mid(from);
  let best = null, bestD = Infinity;
  for (const e of all) {
    const [ex, ey] = mid(e.getBoundingClientRect()), ahead = (v ? ey - fy : ex - fx) * sign, side = Math.abs(v ? ex - fx : ey - fy);
    if (ahead > 8 && ahead + side * 3 < bestD) { best = e; bestD = ahead + side * 3; }
  }
  best?.focus(); best?.scrollIntoView({ block: "nearest" });
}
const padText = () => $("#padState").textContent = pads().length ? "Controle conectado" : mobile ? "Ligue o controle por Bluetooth e aperte um botão" : "Ligue um controle neste computador e aperte um botão";
addEventListener("gamepadconnected", padText); addEventListener("gamepaddisconnected", padText); padText();

// ---- the rest
$("#paste").onsubmit = e => {
  e.preventDefault();
  const text = $("#link").value;
  if (!readLink(text)) return toast("Isto não é um link do PRO2SIR.");
  history.replaceState(null, "", "#" + text.slice(text.indexOf("#") + 1).trim()); start();
};
// The Home Screen icon has storage of its own on the iPhone, so it needs a link of its own: it goes in the address the icon keeps.
$("#iconBtn").hidden = matchMedia("(display-mode: standalone)").matches || navigator.standalone !== false;
$("#iconBtn").onclick = async () => {
  try {
    const { url } = await conn.ask({ t: "icon" });
    history.replaceState(null, "", url.slice(url.indexOf("#")));
    await ask("Falta um passo", "Toque em Compartilhar (o quadrado com a seta) e depois em “Adicionar à Tela de Início”. Abra pelo ícone nos próximos 10 minutos: depois disso ele conecta sozinho sempre.", "Entendi");
  } catch (e) { toast(e.message || "Não deu certo agora."); }
};
addEventListener("hashchange", () => { conn?.close(); conn = null; start(); });
$("#quality").value = localStorage.getItem("quality") || "full";
$("#quality").onchange = () => localStorage.setItem("quality", $("#quality").value);
if ("serviceWorker" in navigator) navigator.serviceWorker.register("sw.js").catch(() => {});
navigator.storage?.persist?.();
showCard("PRO2SIR");
start();
