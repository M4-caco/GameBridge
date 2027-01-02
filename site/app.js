// PRO2SIR in the browser: made for the iPhone, works on others. This page has no secrets and no server: it talks straight
// to the PC over WebRTC, with some help to find it from another network (relay.js).
// The link's part after "#" never leaves the phone; it says where the PC is, which certificate it must show, and
// carries a secret that works once. From then on the phone has a key of its own.
import { meet, stun } from "./relay.js";
import { Adapt } from "./adapt.js";
import * as V from "./vpad-math.js";
import { PadView, NAMES, modelOf } from "./padview.js";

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
const linkIn = text => /(?:#|^\s*)([\w-]{70,})/.exec(text)?.[1]; // also inside a whole message
function readLink(text) {
  try {
    const b = unb64(linkIn(text));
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
    this.waiting = new Map(); this.closed = false; this.fp = fp; this.away = !!away;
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
    const ours = Promise.race([wait(3000), new Promise(ok => {
      pc.onicegatheringstatechange = () => pc.iceGatheringState === "complete" && ok();
      pc.onicecandidate = e => / typ srflx/.test(e.candidate?.candidate) && setTimeout(ok, 300); // the address the internet sees is what was missing: a server that doesn't answer isn't waited for
    })]).then(() => { if (this.closed) throw new Unreachable(); return pc.localDescription.sdp; }); // the direct way got there first: nothing to ask the PC
    const a = await meet(knock, ours), certs = a.sdp?.match(/^a=fingerprint:.*$/gm);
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
    if (m.t === "dialog") return pcAsks(m.text);
    if (m.t === "focus") return onFocus(m.on, m.asked);
    if (m.t === "art") return artNews().catch(() => {});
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

// reach goes straight to the PC's addresses and, when that takes longer than it does at home, also looks for a path from
// another network. The first to get through wins; who this is, the PC only hears there. far: where it was the last time;
// last: one more try of the direct way alone.
async function reach(o, far, last) {
  const near = new Connection(), other = new Connection(), straight = near.open(o).then(c => [near, c]);
  if (last) return straight;
  let won = false;
  const around = Promise.race([wait(far ? 0 : 800), straight.catch(() => {})]).then(() => {
    if (won) throw new Unreachable();
    if (!far) waiting("Procurando um caminho até o PC…");
    return other.open({ ...o, away: true }).then(c => [other, c]);
  });
  try {
    const first = await Promise.any([straight, around]); won = true;
    const lost = first[0] === near ? other : near; if (lost.pc) lost.close();
    return first;
  } catch (e) { throw e.errors.find(x => !(x instanceof Unreachable)) || e.errors[1]; }
}

// enterWithLink registers this phone. It remembers its key before saying hello, so a page closed halfway wastes nothing.
async function enterWithLink(link, id, last, halfway) {
  const knock = async what => b64(await hmac(link.secret, utf8(what))).replace(/=+$/, "");
  const [c, challenge] = await reach({ ...link, id, knock: await knock("knock") }, false, last);
  if (c.own && !useHere) { c.close(); throw new OwnPC(); } // the link stays good
  let pc = halfway;
  if (!pc) {
    const keys = await crypto.subtle.generateKey({ name: "ECDSA", namedCurve: "P-256" }, false, ["sign", "verify"]); // can't be copied out of this phone
    const pub = new Uint8Array(await crypto.subtle.exportKey("spki", keys.publicKey));
    pc = { id: hex(link.fp), fp: link.fp, port: link.port, addrs: link.addrs, key: keys.privateKey, pub, keyID: hex((await sha256(pub)).slice(0, 8)), knock: await knock("again"), link: id, halfway: true };
    await remember(pc);
  }
  const msg = await c.transcript(challenge, pc.pub);
  const mac = b64(await hmac(link.secret, join(utf8("enter"), msg))), sig = b64(await sign(pc.key, msg));
  return ready(c, c.ask({ t: "hello", hello: { id, kind, pub: b64(pc.pub), mac, sig } }, "welcome"), pc);
}

async function enterAgain(pc, last) {
  const [c, challenge] = await reach({ fp: pc.fp, port: pc.port, addrs: pc.addrs, id: pc.keyID, knock: pc.knock }, pc.away, last);
  const sig = b64(await sign(pc.key, await c.transcript(challenge, pc.pub)));
  return ready(c, c.ask({ t: "hello", hello: { id: pc.keyID, sig } }, "welcome"), pc);
}

// ready also prepares picture and sound, so a game opens faster. It and the list of games are asked for right behind the
// hello: the PC answers in order, so the three cost one round trip.
async function ready(c, hello, pc) {
  c.media = new MediaStream();
  c.pc.ontrack = e => {
    if ("jitterBufferTarget" in e.receiver) e.receiver.jitterBufferTarget = 0;
    if ("playoutDelayHint" in e.receiver) e.receiver.playoutDelayHint = 0;
    if (e.track.kind === "video") c.media.addTrack(e.track); else $("#sound").srcObject = new MediaStream([e.track]);
  };
  for (const [what, codec] of [["video", "video/h264"], ["audio", "audio/opus"]]) { // only what the PC sends: the offer fits in one packet
    const t = c.pc.addTransceiver(what, { direction: "recvonly" }), only = RTCRtpReceiver.getCapabilities?.(what)?.codecs.filter(x => x.mimeType.toLowerCase() === codec);
    try { if (only?.length) t.setCodecPreferences(only); } catch { } // the longer offer works too
  }
  const offered = c.pc.setLocalDescription().then(() => { const a = c.ask({ t: "sdp", sdp: c.pc.localDescription.sdp }); c.list = c.ask({ t: "games" }); c.list.catch(() => {}); return a; });
  offered.catch(() => {}); // refused: the hello says so
  c.welcome = await hello; delete pc.halfway; pc.away = c.away;
  if (c.welcome.addrs.length) pc.addrs = c.welcome.addrs; // the PC's address may have changed since
  await remember(pc);
  await c.pc.setRemoteDescription({ type: "answer", sdp: (await offered).sdp });
  conn = c;
  note("aberta, " + navigator.userAgent.slice(0, 160));
}

// note leaves a line in the PC's own log, to find out why someone's screen has no picture.
async function note(what) {
  const c = conn; if (!c || c.closed) return;
  const seen = stage.hidden ? "" : `; vídeo ${video.videoWidth}x${video.videoHeight} pronto ${video.readyState} parado ${video.paused}; tela ${stage.className || "menu"} cheia ${inFull()} controle ${!$("#vpad").hidden}`;
  const v = [...(await c.pc.getStats()).values()].find(s => s.type === "inbound-rtp" && s.kind === "video") || {};
  c.send({ t: "note", note: `${what}; página de ${document.lastModified}; ícone ${!!navigator.standalone}; quadros ${v.framesDecoded || 0} de ${v.framesReceived || 0}, perdidos ${v.packetsLost || 0}, pedidos ${v.pliCount || 0}${seen}` });
}

// ---- screens
const show = id => { ["wait", "help", "library"].forEach(s => $("#" + s).hidden = s !== id); $("#gear").hidden = id !== "library"; if (id !== "library") setArt(null); loader(id === "wait"); };
const waiting = text => { $("#waitTitle").textContent = text; show("wait"); };
function help(title, text, list = [], retry, how = "") { // how: "steps" (icon, what to touch, a hint) or "paste" (only the link)
  $("#help").className = "card center " + how;
  $("#helpTitle").textContent = title; $("#helpText").textContent = text; $("#helpText").hidden = !text;
  $("#helpList").replaceChildren(...list.map(t => { if (!how) return el("li", t); const li = el("li"); li.append(svgIcon(t[0]), el("b", t[1]), el("span", t[2])); return li; })); $("#helpList").hidden = !list.length;
  $("#copy").hidden = true;
  $("#retry").textContent = "Tentar de novo"; $("#retry").hidden = !retry; $("#retry").onclick = retry; show("help");
}
// On iOS other browsers need a permission to reach the home network, and Safari doesn't. Safari says Version/ and no other name.
const iosNotSafari = /iPhone|iPad|iPod/.test(navigator.userAgent) && !navigator.standalone && (!/Version\//.test(navigator.userAgent) || /(EdgiOS|OPT|DuckDuckGo|Ddg)\//.test(navigator.userAgent));
$("#copy").onclick = () => navigator.clipboard.writeText(location.href).then(() => toast(addr("colar") ? "Link copiado. Agora abra o ícone PRO2SIR." : "Link copiado. Agora cole no Safari."), () => toast("Não deu para copiar. Toque no endereço, em cima, e copie."));
let toastT;
const toast = text => { $("#toast").textContent = text; $("#toast").hidden = false; clearTimeout(toastT); toastT = setTimeout(() => $("#toast").hidden = true, 5000); };

// back: the game to go back to after the connection dropped, and which try this is
async function start(back) {
  if (!back?.g) back = null; // also called by buttons and on errors
  const given = location.hash.length > 1 ? readLink(location.hash) : null;
  let link = given;
  let newIcon = false; // a Home Screen icon that knows no PC yet (on the iPhone it keeps its data apart from the browser)
  if (ios && !app && !back) { // the owner's two steps (CreateWebLink in host/web.go); everywhere else these addresses work as any other
    if (addr("icone") && location.hash.length < 2) return stepOne();
    if (addr("colar") && link) return stepTwo();
  }
  waiting(back ? `A conexão caiu. Reconectando… (${back.n} de 3)` : "Conectando ao PC…"); $("#pc").textContent = ""; $("#pc").className = "";
  try {
    if (!window.RTCPeerConnection || !crypto.subtle) return help("Este navegador não serve", kind === "iPhone" ? "Abra este link no Safari, com o iPhone atualizado." : "Abra este link no Chrome, no Edge ou no Safari, atualizado.");
    let known = link ? await inDB("readonly", s => s.get(hex(link.fp))) : await lastPC();
    const linkID = link && hex((await hmac(link.secret, utf8("id"))).slice(0, 8));
    newIcon = app && !known;
    // ?icone: the link waiting in the address for the Home Screen icon. Who already knows the PC enters with its own key.
    const other = link && known && known.link !== linkID && !known.halfway;
    if (other && addr("icone")) link = null;
    if (newIcon && !link) return pasteHere();
    if (!link && !known) return help("Peça um link", location.hash.length > 1 ? "Este link está incompleto. Peça para mandarem de novo." : "Para jogar, peça o link para o dono do PC: ele cria no PRO2SIR e manda por mensagem.");
    const enter = last => {
      if (!link || (known?.link === linkID && !known.halfway)) return enterAgain(known, last);
      if (known?.link !== linkID) return enterWithLink(link, linkID, last); // not used on this phone yet
      return Promise.any([enterWithLink(link, linkID, last, known), enterAgain(known, last)]).catch(e => { throw e.errors[0]; }); // no telling if the PC got the first hello
    };
    const go = () => enter().catch(async e => { // a device that just woke up may need one more
      if (!(e instanceof Unreachable) || e.why === "blocked") throw e;
      waiting("Ainda procurando o PC…");
      if (link) known = await inDB("readonly", s => s.get(hex(link.fp)));
      return enter(true).catch(x => { throw x instanceof Unreachable && !x.why ? e : x; }); // the last try has no reason of its own
    });
    await go().catch(async e => { // a used or expired link must not keep out a device the PC knows, nor an old key a good link
      if (!other || !(e instanceof Refused || e.why === "silent")) throw e;
      link = link ? null : given; known = await inDB("readonly", s => s.get(hex(given.fp)));
      return go();
    });
    navigator.storage?.persist?.().catch(() => {}); // the key to the PC is kept there
    if (iosPage) iconAddr(); // an icon added from Safari's Share menu keeps this address, so it gets a link of its own
    else if (link && location.hash.length > 1) history.replaceState(null, "", location.pathname + location.search); // used invite: an icon added later must not keep it
  } catch (e) {
    if (back && back.n < 3 && !(e instanceof Refused) && !(e instanceof OwnPC)) return reconnect(back.g, back.n + 1);
    if (back) played.end(); // given up: the session ends when the connection dropped, not at the next game
    if (back && fullForGame) { fullForGame = false; document.exitFullscreen?.().catch(() => {}); } // no game to go back to: the help needs no full screen
    if (e instanceof OwnPC) {
      help("Este link é para mandar para outra pessoa", "Você abriu o link no próprio PC dos jogos. Ele vale uma vez só, então não usei: copie a mensagem de novo no PRO2SIR e mande para quem vai jogar.", [], () => { useHere = true; start(); });
      return $("#retry").textContent = "Usar neste computador mesmo";
    }
    if (newIcon && link && (e instanceof Refused || e.why === "silent")) return pasteHere(e.why ? "O PC não respondeu. Veja se ele está ligado, com o PRO2SIR aberto. Se o link já foi usado ou venceu, gere outro no PC." : "Este link já foi usado, venceu ou foi cancelado. Gere outro no PC.");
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
  if (pcOld() && !toldOld) { toldOld = true; toast("O PRO2SIR do PC está desatualizado. Atualize no PC para tudo funcionar."); }
  await library().catch(e => { if (!conn?.closed) help("O PC não mostrou os jogos", e.message, [], start); });
  if (iosPage && !document.fullscreenEnabled && !back && !localStorage.getItem("gbToldHome") && !$("#library").hidden) { localStorage.setItem("gbToldHome", "1"); toHome("Para jogar em tela cheia, adicione à Tela de Início"); }
  if (back && conn && !conn.closed && !$("#library").hidden) play(games.find(g => g.id === back.g.id) || back.g, false, back.n);
  else if (back) played.end();
}

// The page is always the newest; the PC updates on its own, but may be behind (or never, built at home).
const PC_MIN = "1.0.0"; // the oldest PRO2SIR on the PC this page fully works with: raise it when the messages change
const pcOld = () => { const v = conn?.welcome.v; if (!v) return true; const a = v.split(".").map(Number), b = PC_MIN.split(".").map(Number); const i = a.findIndex((x, k) => x !== b[k]); return i >= 0 && !(a[i] > b[i]); };
let toldOld = false;

let watchNow = new URLSearchParams(location.search).has("assistir");

// pictures come from the PC one at a time: covers, and the game's wide picture and logo ("hero", "logo")
const pictures = new Map(), wanted = [];
let fetching = false;
function picture(g, kind = "", later) {
  const key = picKey(g, kind), c = conn;
  if (!pictures.has(key)) {
    pictures.set(key, kept(key).then(have => have || new Promise(done => {
      wanted[kind && !later ? "unshift" : "push"]({ c, id: g.id, kind, key, done });
      if (!fetching) fetchPictures();
    })).then(i => { if (!i) pictures.delete(key); return i; }));
  }
  return pictures.get(key);
}
// They stay on this device until they change on the PC, so opening the page again downloads none. No date (an older PC): not kept.
const picKey = (g, kind) => `pics/${hex(conn.fp)}/${kind || "cover"}/${g[kind || "at"] || 0}/${encodeURIComponent(g.name)}`;
async function kept(key) {
  try { const r = !key.includes("/0/") && await (await caches.open("pics")).match(key); return r ? await loaded(URL.createObjectURL(await r.blob())) : null; } catch { return null; }
}
const keep = (key, b) => key.includes("/0/") || caches.open("pics").then(s => s.put(key, new Response(b))).catch(() => {});
async function dropOld(list) { // what this PC no longer has
  const now = new Set(list.flatMap(g => ["", "hero", "logo"].map(k => new URL(picKey(g, k), location.href).href))), mine = new URL(`pics/${hex(conn.fp)}/`, location.href).href, s = await caches.open("pics");
  for (const r of await s.keys()) if (r.url.startsWith(mine) && !now.has(r.url)) s.delete(r);
}
async function fetchPictures() {
  fetching = true;
  for (let w; w = wanted.shift();) {
    while (game && !w.c.closed) await wait(500); // the game needs the connection for itself
    w.done(w.c.closed ? null : await w.c.ask({ t: "cover", id: w.id, kind: w.kind }).then(b => { if (b) keep(w.key, b); return b && loaded(URL.createObjectURL(b)); }).catch(() => null));
  }
  fetching = false;
}
const loaded = async url => { const i = el("img"); i.alt = ""; i.src = url; await i.decode(); return i; };
function setArt(img, blurred) { // the new one fades in over the old one
  const box = $("#art");
  if (!img) return box.replaceChildren();
  if (box.lastChild === img) return;
  img.className = blurred ? "blurred" : ""; box.append(img);
  setTimeout(() => { while (box.lastChild === img && box.firstChild !== img) box.firstChild.remove(); }, 450);
}

let games = [], chosen = -1;
async function library() {
  show("library");
  const c = conn;
  const asked = c.list || c.ask({ t: "games" }); c.list = null; // the first one went with the hello
  ({ games } = await asked);
  dropOld(games).catch(() => {});
  const off = hiddenHere(); games = games.filter(g => !off.includes(g.name));
  $("#none").hidden = games.length > 0; $("#info").hidden = $("#games").hidden = !games.length;
  const open = games.find(g => g.close); // left open: it goes on running on the PC
  $("#endOpen").hidden = !open; $("#endOpen").textContent = "Fechar " + open?.name; $("#endOpen").onclick = () => endGame(open.name);
  $("#games").replaceChildren(...games.map(g => {
    const b = el("div"), cover = el("span", g.name);
    b.className = "game"; b.setAttribute("role", "option"); cover.className = "cover"; cover.setAttribute("aria-hidden", "true");
    b.append(cover, el("b", g.name)); if (g.open) b.append(el("small", g.by ? "● " + g.by : "● Aberto"));
    if (g.cover) picture(g).then(img => img && cover.replaceChildren(img.cloneNode()));
    return b;
  }));
  const first = games.findIndex(g => g.open), last = games.findIndex(g => g.name === localStorage.getItem("last"));
  chosen = -1; if (games.length) { pos = target = Math.max(0, first >= 0 ? first : last); choose(); place(); }
  $("#games").focus({ preventScroll: true });
  for (const g of games) for (const kind of ["hero", "logo"]) if (g[kind]) picture(g, kind, true); // so going through the list never waits
  if (watchNow) { // opened by "Assistir" in the PC's window
    watchNow = false; const g = games.find(g => g.by);
    if (g) play(g); else toast("Ninguém está jogando agora.");
  }
}

// The list goes round, as in the phone's app: pos is where it is (between two games while it moves) and target where it
// is going. Only position, size and light change, so nothing else on the screen moves.
let pos = 0, target = 0, moving = 0, drag = null;
const LIGHT = [1, .72, .42, .18, 0];
function place() {
  const row = $("#games"), n = games.length, cards = row.children, w = cards[0]?.offsetWidth, W = row.clientWidth;
  if (!w) return;
  for (let i = 0; i < n; i++) {
    let d = i - pos;
    if (n > 2) { d = (d % n + n) % n; if (d > n / 2) d -= n; } // the shortest way round
    const a = Math.abs(d), near = Math.min(a, 1), k = Math.min(Math.floor(a), 3), side = Math.max(-1, Math.min(1, d));
    let light = a >= 4 ? 0 : LIGHT[k] + (LIGHT[k + 1] - LIGHT[k]) * (a - k);
    if (n > 2) light *= Math.max(0, Math.min(1, (n / 2 - a) * 2)); // where the two ends meet
    const s = cards[i].style;
    s.transform = `translate3d(${W / 2 - w / 2 + d * w * 1.12 + side * w * .22}px,0,0) scale(${1.38 - .43 * near - .05 * Math.max(0, a - 1)})`;
    s.opacity = light; s.visibility = light < .02 ? "hidden" : "visible"; s.zIndex = 9 - Math.round(a);
  }
}
function roll() {
  let before = performance.now(); cancelAnimationFrame(moving);
  const frame = now => {
    const dt = Math.min(50, now - before); before = now;
    pos = still.matches || Math.abs(target - pos) < .002 ? target : pos + (target - pos) * (1 - Math.exp(-dt / 75));
    place(); moving = pos === target || drag?.moved ? 0 : requestAnimationFrame(frame);
  };
  moving = requestAnimationFrame(frame);
}
function step(by) {
  if (!games.length) return;
  target = Math.round(target) + by; if (games.length < 3) target = Math.max(0, Math.min(games.length - 1, target));
  choose(); roll();
}
function choose() {
  const n = games.length, i = (Math.round(target) % n + n) % n, g = games[i];
  if (i === chosen) return;
  chosen = i;
  [...$("#games").children].forEach((x, k) => { x.setAttribute("aria-current", k === i); x.setAttribute("aria-selected", k === i); });
  $("#gameState").textContent = g.by ? g.by + " está jogando agora" : g.open ? "Aberto no PC. Continue de onde parou" : "Pronto para jogar no PC";
  $("#play").textContent = g.by ? "Assistir" : g.open ? "Continuar" : "Jogar"; $("#play").onclick = () => play(g); $("#opts").onclick = () => gameOptions(g);
  if (!g.logo) $("#gameName").replaceChildren(g.name);
  dress(g).catch(() => {});
}
async function dress(g) { // the game's own look behind the list
  const mine = () => games[chosen] === g && !$("#library").hidden;
  const logo = g.logo !== 0 && picture(g, "logo"), hero = g.hero !== 0 && picture(g, "hero"); // unknown: a PC not updated yet
  if (g.logo) {
    const l = await Promise.race([logo, wait(700)]);
    if (mine()) { if (l) l.alt = g.name; $("#gameName").replaceChildren(l || g.name); }
  }
  await wait(90); if (!mine()) return; // still going through the list
  const wide = hero && await hero;
  if (!mine()) return;
  if (wide && (g.hero || wide.naturalWidth > wide.naturalHeight)) return setArt(wide);
  const c = g.cover && await picture(g); if (mine()) setArt(c || null, true);
}
async function artNews() { // the PC just found more pictures
  if (game || $("#library").hidden) return;
  const now = (await conn.ask({ t: "games" })).games;
  for (const g of games) { const m = now.find(x => x.id === g.id); if (m) { g.hero = m.hero; g.logo = m.logo; } }
  if (games[chosen]) await dress(games[chosen]);
}
{
  const row = $("#games");
  row.onpointerdown = e => { if (e.button) return; cancelAnimationFrame(moving); moving = 0; drag = { x: e.clientX, from: pos, at: e.timeStamp, last: pos, speed: 0, moved: false }; };
  row.onpointermove = e => {
    if (!drag || !drag.moved && Math.abs(e.clientX - drag.x) < 8) return;
    if (!drag.moved) { drag.moved = true; row.setPointerCapture(e.pointerId); }
    pos = target = drag.from - (e.clientX - drag.x) / (row.firstChild.offsetWidth * 1.12);
    if (games.length < 3) pos = target = Math.max(-.3, Math.min(games.length - .7, pos));
    const dt = e.timeStamp - drag.at; if (dt > 0) { drag.speed = .6 * drag.speed + .4 * (pos - drag.last) / dt; drag.last = pos; drag.at = e.timeStamp; }
    place(); choose();
  };
  const end = e => {
    if (!drag) return;
    const d = drag; drag = null;
    if (d.moved) { target = Math.round(pos + (e.timeStamp - d.at < 80 ? d.speed * 160 : 0)); row.dragged = true; setTimeout(() => row.dragged = false); }
    step(0);
  };
  row.onpointerup = row.onpointercancel = end;
  row.onclick = e => {
    if (row.dragged) return;
    const i = [...row.children].indexOf(e.target.closest(".game"));
    if (i === chosen || i < 0 && !e.detail) return play(games[chosen]); // a finger first picks, then plays; A and Enter play
    if (i < 0) return;
    let by = i - chosen; const n = games.length; if (n > 2) { if (by > n / 2) by -= n; else if (by < -n / 2) by += n; }
    step(by);
  };
  row.onkeydown = e => { const by = { ArrowLeft: -1, ArrowRight: 1 }[e.key]; if (by) { e.preventDefault(); step(by); } else if (e.key === "Enter") play(games[chosen]); };
  let rolled = 0;
  row.addEventListener("wheel", e => { e.preventDefault(); const v = Math.abs(e.deltaX) > Math.abs(e.deltaY) ? e.deltaX : e.deltaY; if (Math.abs(v) > 3 && e.timeStamp - rolled > 140) { rolled = e.timeStamp; step(Math.sign(v)); } }, { passive: false });
  addEventListener("resize", place);
}
const tick = () => $("#clock").textContent = new Date().toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" });
tick(); setInterval(tick, 5000);

// "ok", "alt" (the second choice, if there is one) or "" for Voltar
const ask = (title, text, ok, alt) => new Promise(done => {
  const d = $("#ask"); $("#askTitle").textContent = title; $("#askText").textContent = text; $("#askOk").textContent = ok;
  $("#askAlt").hidden = !alt; $("#askAlt").textContent = alt || "";
  d.returnValue = ""; d.onclose = () => { if (!d.open) done(d.returnValue); }; d.showModal();
  $("#askOk").onclick = e => { e.preventDefault(); d.close("ok"); done("ok"); }; // still inside the tap: the iPhone needs one for full screen
});

// ---- the game
// The sound has its own player: the video's stays muted, so the iPhone lets it play at any time and its mute button,
// which starts pressed in full screen, silences nothing.
const video = $("#video"), sound = $("#sound"), stage = $("#stage");
let game = null, lock = null;

// The iPhone lets only a <video> fill the screen, only from a tap, and only once it has a picture. So the video always
// has one: a black "opening" card, which gives way to the game's own picture without leaving full screen.
const card = document.createElement("canvas"); card.width = 1280; card.height = 592;
const cardStream = card.captureStream ? card.captureStream(30) : null;

// the same loading animation as the phone's app: the phone goes into the controller, is held, and leaves
const paths = { grip: "M8 0h12v36H8a8 8 0 0 1-8-8V8a8 8 0 0 1 8-8z", keysL: "M4.800 10a4.200 4.200 0 1 0 8.400 0 4.200 4.200 0 1 0-8.400 0M4.500 23.500h9v3h-9zM7.500 20.500h3v9h-3z",
  keysR: "M9.100 6.600a1.900 1.900 0 1 0 3.800 0 1.900 1.900 0 1 0-3.800 0M5.500 10a1.900 1.900 0 1 0 3.800 0 1.900 1.900 0 1 0-3.800 0M12.700 10a1.900 1.900 0 1 0 3.800 0 1.900 1.900 0 1 0-3.800 0M9.100 13.400a1.900 1.900 0 1 0 3.800 0 1.900 1.900 0 1 0-3.800 0M6.800 25a4.200 4.200 0 1 0 8.400 0 4.200 4.200 0 1 0-8.400 0",
  phone: "M2 0h24a2 2 0 0 1 2 2v28a2 2 0 0 1-2 2H2a2 2 0 0 1-2-2V2a2 2 0 0 1 2-2z", glass: "M2.500 2.500h23v27h-23z", go: "M10.500 11l8 5-8 5z" };
const shape = {}; for (const k in paths) shape[k] = new Path2D(paths[k]);
const word = [...document.querySelectorAll("#wordmark path")].map(p => [new Path2D(p.getAttribute("d")), p.getAttribute("fill")]);
const still = matchMedia("(prefers-reduced-motion: reduce)");
const ease = x => { x = Math.max(0, Math.min(1, x)); return x * x * (3 - 2 * x); };
function drawPhone(g, x, y, u) { // u = size of one of the app's units
  const t = still.matches ? .6 : performance.now() / 2600 % 1, into = ease(t / .32), out = ease((t - .84) / .16), clamp = ease((t - .32) / .12) - ease((t - .74) / .10);
  const put = (dx, dy, w, h, alpha, flip, list) => { g.save(); g.globalAlpha = alpha; g.translate(x + dx * u, y + dy * u); g.scale(flip ? -2 * u : 2 * u, 2 * u); g.translate(-w / 2, -h / 2); for (const [k, c] of list) { g.fillStyle = c; g.fill(shape[k]); } g.restore(); };
  put(0, -90 * (1 - into) - 90 * out, 28, 32, Math.min(into, 1 - out), false, [["phone", "#3A3A3A"], ["glass", "#202020"], ["go", "#FF6A00"]]);
  const gap = 62 - 14 * clamp;
  put(-gap, 0, 20, 36, 1, false, [["grip", "#FF6A00"], ["keysL", "#1A1A1A"]]);
  put(gap, 0, 20, 36, 1, true, [["grip", "#FF6A00"]]); put(gap, 0, 20, 36, 1, false, [["keysR", "#1A1A1A"]]);
}
let loaderT;
function loader(on) {
  clearInterval(loaderT); if (!on) return;
  const c = $("#loader"), g = c.getContext("2d"), draw = () => { if (!document.hidden) { g.clearRect(0, 0, c.width, c.height); drawPhone(g, 300, 240, 3); } };
  draw(); loaderT = setInterval(draw, 33);
}
function drawCard(text, name) {
  const g = card.getContext("2d"); g.fillStyle = "#121316"; g.fillRect(0, 0, 1280, 592);
  drawPhone(g, 640, 215, 2);
  g.save(); g.translate(640 - 1134 * .11, 350); g.scale(.22, .22); for (const [p, c] of word) { g.fillStyle = c === "currentColor" ? "#F4F4F5" : c; g.fill(p); } g.restore();
  g.textAlign = "center"; g.fillStyle = "#F4F4F5"; g.font = "700 38px -apple-system, system-ui, sans-serif"; g.fillText(name, 640, 460, 1200);
  g.fillStyle = "#A1A1AA"; g.font = "28px -apple-system, system-ui, sans-serif"; g.fillText(text, 640, 505, 1200);
}
let cardT, cardSays = null; // what the card says while it is in the video
function showCard(text, name = game?.name || "") {
  cardSays = [text, name]; drawCard(text, name); cardTimer();
  if (video.srcObject !== cardStream) video.srcObject = cardStream;
  video.play().catch(() => {});
}
// it moves only where it is seen: behind the list once a second is enough to keep a picture in the video, and nothing in the background
function cardTimer() { clearInterval(cardT); if (cardSays && !document.hidden) cardT = setInterval(() => drawCard(...cardSays), stage.hidden ? 1000 : 33); }
const stopCard = () => { cardSays = null; clearInterval(cardT); };

// Opened from its icon, the page already has the whole screen: the game plays right in it, with this page's own menu.
// The same with a browser that lets a page fill the screen. The iPhone's browser lets only the video.
const app = navigator.standalone || matchMedia("(display-mode: standalone), (display-mode: fullscreen)").matches;
const inFull = () => !!(document.fullscreenElement || video.webkitDisplayingFullscreen);
let menu = false, fullForGame = false;
let pcSays = null; // the PC's own settings, for its owner
async function pageFull() {
  await document.documentElement.requestFullscreen({ navigationUI: "hide" });
  screen.orientation?.lock?.("landscape").catch(() => {});
}
async function goFull() {
  menu = false; sound.play().catch(() => {}); // both need a tap
  try {
    if (inFull() || app) return;
    if (!document.fullscreenEnabled && padOnScreen()) { game.inline = true; return; } // the iPhone's player would cover the controller
    if (document.fullscreenEnabled) { fullForGame = true; await pageFull(); }
    else { game.inline = false; video.webkitEnterFullscreen(); }
  } catch (e) { console.warn("tela cheia:", e); }
  finally { overlay(); }
}
function openMenu() {
  if (!game) return;
  menu = true;
  if (video.webkitDisplayingFullscreen) video.webkitExitFullscreen(); // the iPhone's player hides everything else
  overlay();
  if (!conn.welcome.guest) askPc().then(p => { pcSays = p || null; overlay(); }, () => {});
}
function overlay() {
  const seen = !game || inFull() || app || game.inline || (game.watch && kind === "computador") || (!document.fullscreenEnabled && !video.webkitSupportsFullscreen && !!game.live);
  const live = seen && !menu;
  stage.classList.toggle("live", live);
  $("#end").hidden = !game?.close; $("#overTitle").textContent = game?.name || ""; $("#overText").textContent = !game?.live ? "Abrindo no PC…" : !seen && !document.fullscreenEnabled ? "Para voltar à tela cheia, o iPhone pede um toque na tela." : "";
  if (game && !live && pads().length && !$("#over").contains(document.activeElement)) $("#full").focus();
  $("#full b").textContent = game?.watch ? "Ver em tela cheia" : seen ? "Continuar jogando" : "Continuar em tela cheia";
  $("#ovQuality span").textContent = QUAL[using(game?.g, "q")] + " · " + using(game?.g, "fps") + " FPS"; $("#ovSound span").textContent = muted() ? "Mudo" : "Ligado";
  $("#ovPad").hidden = !touch; $("#ovPad span").textContent = PADMODE[readMode()];
  const m = game?.awayMin; // from the PC: the minutes a game nobody plays stays open (-1 = never closes, sound off); 0 or none: not known yet
  $("#leave span").textContent = game?.watch ? "O jogo segue no PC" : m > 0 ? `Fecha sozinho em ${m >= 60 ? Math.floor(m / 60) + " h" : m + " min"} se ninguém jogar` // the Android app's words
    : m < 0 ? "Fica aberto, sem som no PC" : "Este fica aberto";
  $("#hud").hidden = !(game?.live && bar());
  showAway();
}
// Once a second, what this device measures: for the bar, the history and the automatic quality.
let framesAt = null;
setInterval(async () => {
  const c = conn, mine = game;
  if (!mine?.live || !c || c.closed || document.hidden) return framesAt = null;
  const now = performance.now(), all = [...(await c.pc.getStats()).values()], v = all.find(s => s.type === "inbound-rtp" && s.kind === "video"), way = all.find(s => s.type === "candidate-pair" && s.nominated && s.currentRoundTripTime != null);
  if (!v || game !== mine || !mine.live) return;
  const was = framesAt; framesAt = { now, frames: v.framesDecoded, bytes: v.bytesReceived, got: v.packetsReceived, lost: v.packetsLost };
  if (!was) return;
  const s = (now - was.now) / 1000, got = v.packetsReceived - was.got, lost = Math.max(0, v.packetsLost - was.lost);
  const fps = (v.framesDecoded - was.frames) / s, ping = way ? Math.round(way.currentRoundTripTime * 1000) : -1, kbps = (v.bytesReceived - was.bytes) * 8 / 1000 / s;
  const loss = got + lost > 0 ? lost * 100 / (got + lost) : -1;
  if (!$("#hud").hidden) $("#hud").textContent = `FPS ${Math.round(fps)}   PING ${ping >= 0 ? ping + " ms" : "—"}   ${(kbps / 1000).toFixed(0)} Mb/s`;
  if (!mine.watch) played.sample(fps, ping, loss, kbps);
  const to = mine.adapt?.step(now, loss, ping);
  if (to > 0) adaptTo(to);
}, 1000);

// The automatic quality asked for another data rate: the picture opens again with it (the game goes on on the PC).
let most = Infinity; // kbps the automatic quality allows now
function adaptTo(kbps) {
  const was = size().kbps, mbps = Math.round(kbps / 1000) + " Mbps";
  most = kbps >= size().want ? Infinity : kbps;
  note(`qualidade automática, de ${was} para ${kbps} kbps`); played.event("qualidade " + mbps);
  toast(kbps < was ? "Conexão instável: qualidade baixa para " + mbps : "Conexão melhorou: qualidade sobe para " + mbps);
  again("", true); // the last picture stays until the new one arrives: no loading card for a quality change
}

// What to ask the PC for: this game's profile over the general settings. want = without the automatic quality's limit.
function size(g = game?.g) {
  const across = Math.max(screen.width, screen.height) * devicePixelRatio, h = Math.min(Math.min(screen.width, screen.height) * devicePixelRatio, wide() ? Infinity : across * 9 / 16);
  const w = wide() ? across : h * 16 / 9; // many games only know 16:9, and get stretched on a wider screen: black at the sides instead
  const res = using(g, "res"), q = using(g, "q"), near = conn.welcome.near;
  const small = q === "auto" && !near && net?.type === "cellular"; // as the Android app on mobile data: 720p, 60 FPS, 10 Mbps at most
  let k = res === "720" || small ? 720 / h : res === "1080" || !near ? 1080 / h : 1;
  k = Math.min(k, 1, 3840 / w);
  const W = Math.round(w * k / 2) * 2, H = Math.round(h * k / 2) * 2, fps = small ? Math.min(60, +using(g, "fps")) : +using(g, "fps");
  let want = Math.round(W * H * fps * (near ? 0.13 : 0.06) / 1000 * (QF[q] || 1)); // Média and Leve: less data, as the Android app
  if (small) want = Math.min(want, 10000);
  return { w: W, h: H, fps, kbps: Math.min(most, want), want };
}

// Safari doesn't tell Wi-Fi from mobile data: there, being away from the PC's network is enough to warn.
const net = navigator.connection;
let dataOk = false; // the person said yes, until the network changes
net?.addEventListener?.("change", () => dataOk = false);
const mayCost = () => mobile && !dataOk && !conn.welcome.near && (net?.type ? net.type === "cellular" : true);

async function play(g, force, retry = 0) { // retry: the connection dropped, and this is the nth try to go back to the game
  const c = conn;
  if (!c || c.closed) return start();
  if (mayCost()) {
    const use = (size(g).kbps * 3600 / 8e6).toFixed(1).replace(".", ",");
    if (!await ask(net?.type ? "Você está nos dados móveis" : "Você está no Wi-Fi?", `Jogar gasta até ${use} GB por hora. ` + (net?.type ? "No Wi-Fi não gasta o seu plano." : "Nos dados móveis, isso sai do seu plano."), "Jogar assim mesmo")) return;
    dataOk = true;
  }
  game = { id: g.id, name: g.by ? g.by + " em " + g.name : g.name, live: false, watch: !!g.by, g, retry }; menu = false;
  stage.hidden = false; localStorage.setItem("last", g.name);
  if (game.watch && !mobile) sound.play().catch(() => {}); else goFull(); // on a computer, watching stays in its window
  showCard("Abrindo no PC…"); overlay();
  navigator.wakeLock?.request("screen").then(l => lock = l).catch(() => {});
  askGame(c, g, force);
}
async function askGame(c, g, force) {
  try {
    const { want, ...s } = size(g), mine = game;
    c.send({ t: "play", Play: { game: g.id, force: !!force, watch: !!g.by, ...s } });
    const { close, awayMin } = await c.next("playing");
    if (game === mine) { Object.assign(game, { close, awayMin, adapt: !g.by && adaptOn(g) ? new Adapt(want, s.kbps) : null }); overlay(); }
  } catch (e) {
    leave(true);
    if (e.message.startsWith("busy:")) { if (await ask("Fechar o jogo que está aberto?", `${e.message.slice(5)} está aberto no PC. O que não foi salvo nele se perde.`, "Fechar e abrir " + g.name)) play(g, true); return; }
    if (!(e instanceof Unreachable)) toast(e.message);
    return;
  }
  whenPicture(c);
  const mine = game; wait(12000).then(() => { if (mine && game === mine) note(mine.live ? "jogando" : "sem imagem"); });
}

const decoded = async c => [...(await c.pc.getReceivers().find(r => r.track.kind === "video").getStats()).values()].find(s => s.type === "inbound-rtp")?.framesDecoded || 0;
let told = false;
async function whenPicture(c) { // the game's picture takes the card's place when the first new one arrives
  for (const mine = game; game === mine && !game.live && !c.closed; await wait(50)) {
    const n = await decoded(c);
    if (game === mine && !game.held && !game.live && n > (c.before || 0) + 5) { // a few: over a bad connection the first ones may be all there is
      stopCard(); video.srcObject = c.media; video.play().catch(() => {});
      if (!game.watch && game.liveAt == null) played.begin(game.g.name, size(game.g), game.retry > 0); // from the first picture: a game not opened in the end is no session
      game.live = true; game.liveAt ??= performance.now(); overlay();
      if (!told) { told = true; toast(padOnScreen() ? "O botão do PRO2SIR, embaixo no meio, abre o menu. Os analógicos aparecem onde você encostar o dedo." : "Menu: botão Xbox, segure Select" + (touch ? " ou toque na tela." : " ou clique na tela.")); }
    }
  }
}

async function leave(quiet, back) { // back: going back to it after the connection dropped
  if (!game) return;
  note(game.live ? "saiu" : "saiu sem imagem");
  game = null; stopCard(); $("#pcAsk").hidden = true;
  if (!back) played.end();
  if (video.webkitDisplayingFullscreen) video.webkitExitFullscreen();
  if (document.fullscreenElement && fullForGame && !back) document.exitFullscreen().catch(() => {}); // entered from the list, it stays
  menu = false; fullForGame &&= !!back;
  stage.hidden = true; $("#away").hidden = true; sound.pause(); lock?.release().catch(() => {}); lock = null;
  sendPads(true);
  if (!conn || conn.closed) return;
  if (!quiet) conn.send({ t: "stop" });
  conn.before = [...(await conn.pc.getStats()).values()].find(s => s.type === "inbound-rtp" && s.kind === "video")?.framesDecoded || 0;
  showCard("");
  if (!quiet) library().catch(() => {});
}
async function endGame(name) { // closes it on the PC; leaving only stops the picture. The owner may also turn the PC off.
  const c = conn;
  if (!c.welcome.guest && !pcSays) pcSays = await askPc().catch(() => null) || null;
  const how = await ask("Fechar " + name + "?", "O jogo fecha no PC. O que não foi salvo se perde.", "Fechar", !c.welcome.guest && pcSays?.canShutdown && "Fechar e desligar o PC");
  if (!how || c.closed) return;
  leave(true); waiting(how === "alt" ? "Fechando e desligando o PC…" : "Fechando no PC…");
  const closed = await c.ask({ t: "close" }).then(() => true, e => toast(e.message || "Não deu para fechar agora."));
  if (closed && how === "alt") return turnOff(c);
  if (!c.closed) library().catch(start);
}
// asks the PC to turn itself off; the connection ends with it
async function turnOff(c) {
  waiting("Desligando o PC…");
  try { if (!await askPc({ what: "shutdown", on: true })) throw new Error("O PC não respondeu. Não foi possível confirmar que ele está desligando."); } // 15 s with no answer
  catch (e) { toast(e.message || "O PC não aceitou."); return game || library().catch(start); }
  if (game) leave(true);
  if (conn === c) conn = null;
  c.close(); help("O PC está desligando", "Para jogar de novo, alguém precisa ligar o PC.", [], start);
}
async function onHold(on) { // for a moment there is something else than the game on the PC's screen
  const mine = game, c = conn; if (!mine) return;
  mine.held = on; showAway();
  if (!on) return whenPicture(c);
  mine.live = false; showCard("Voltando ao jogo…"); overlay();
  c.before = await decoded(c);
}
function onFocus(on, asked) { // someone at the PC clicked another window: many games then ignore the controller
  if (!game) return;
  game.away = !on;
  const pad = realOn(pads()) && !padOnScreen(); // a real controller in the hands
  $("#awayTitle").textContent = (pad ? "Aperte A" : touch ? "Toque" : "Clique") + " para voltar ao jogo";
  $("#awaySub").textContent = asked && !on ? "Não deu. Clique no jogo no PC." : "Alguém está usando o PC";
  showAway();
  if (!on && !game.noted) { game.noted = true; note("jogo sem foco no PC"); }
}
const showAway = () => $("#away").hidden = !(game?.away && game.live && !game.held && stage.classList.contains("live"));
let askedAt = 0;
function askFocus() { // also from the controller's A: on the iPhone's own full screen nothing of the page shows
  if (!game?.away || performance.now() - askedAt < 1500) return; // the PC takes one a second, after the last one ended
  askedAt = performance.now(); $("#awaySub").textContent = "Voltando…"; conn?.send({ t: "focus" });
}
$("#away").onclick = askFocus;
function onEnded(msg) { if (game) { leave(); if (msg) toast(msg); } }
// As the Android app: a game that was playing comes back by itself, up to 3 tries in a row (a minute of play starts over).
function onLost() {
  if (document.hidden) { lostAway = true; return; } // out of sight it must not fight for the PC with this device's other page (the icon and the browser)
  const was = game, live = was?.liveAt ? performance.now() - was.liveAt : 0, back = was && (was.retry || live > 5000), n = live > 60000 ? 0 : was?.retry || 0;
  if (was) leave(true, back && n < 3);
  if (back && n < 3) return reconnect(was.g, n + 1);
  toast("A conexão com o PC caiu."); start();
}
async function reconnect(g, n) {
  waiting(`A conexão caiu. Reconectando… (${n} de 3)`); played.event("conexão caiu, tentativa " + n);
  await wait(2000 * n); start({ g, n });
}
function pcAsks(text) { // a window on the PC's game screen asks something: say it on top, the game goes on
  $("#pcAsk b").textContent = "O PC está perguntando: " + text; $("#pcAsk").hidden = !text || !game;
}

video.onclick = () => { sound.play().catch(() => {}); if (!padOnScreen()) openMenu(); }; // sound may need a click first
$("#over").onclick = e => { if (e.target.id === "over" && (inFull() || app || game?.watch || game?.inline)) { menu = false; overlay(); } };
$("#full").onclick = goFull; $("#leave").onclick = () => leave(); $("#end").onclick = () => endGame(game.name); $("#ovMore").onclick = () => openSettings("play");
video.addEventListener("pause", () => { if (game) video.play().catch(() => {}); }); // the iPhone's player has a pause button; a game doesn't stop
for (const e of ["webkitbeginfullscreen", "webkitendfullscreen"]) video.addEventListener(e, () => { overlay(); if (game) video.play().catch(() => {}); });
document.addEventListener("fullscreenchange", overlay);
// In the background the picture stops after a few seconds, as in the phone's app (it costs data and battery); the game
// goes on open on the PC and the picture comes back with the page.
let awayT = 0, away = false;
// The iPhone freezes a page that isn't on the screen, and the PC lets go of it after 14 s. The page would only notice
// half a minute after coming back, so it connects again at once.
let lostAway = false, beat = Date.now(); setInterval(() => beat = Date.now(), 1000);
async function wakeUp() {
  const was = game; lostAway = false; conn?.close(); conn = null;
  if (was) await leave(true, true);
  start(was && { g: was.g, n: 1 });
}
document.addEventListener("visibilitychange", () => {
  cardTimer(); clearTimeout(awayT);
  if (document.hidden) {
    if (game) awayT = setTimeout(() => { if (!game || !conn || conn.closed) return; away = true; game.live = false; conn.send({ t: "stop" }); }, 5000);
    return;
  }
  if (iosPage) iconAddr(); // an icon may have used the one in the address
  if (lostAway || Date.now() - beat > 10000 && conn && !conn.closed) { away = false; return wakeUp(); }
  if (game) {
    if (away) again("Voltando ao jogo…");
    video.play().catch(() => {}); sound.play().catch(() => {}); navigator.wakeLock?.request("screen").then(l => lock = l).catch(() => {});
  }
  away = false;
});

// ---- controllers. A timer, not requestAnimationFrame: that one stops while the iPhone's own player is on screen.
let seq = 0, lastSent = 0, exitAt = 0, nav = {};
// The home button: a tap opens this page's menu, as always; held, it goes to the PC (the Xbox Game Bar, Steam's menu).
let guideAt = 0, guideToPC = false;
// The browser may list a controller that isn't one ahead of the real one, and a game listens to the first: the first here
// is the one whose buttons are used. The list is the same array each time: this runs 250 times a second during a game.
const used = [], padsOn = [];
const real = p => used.includes(p.index) || !/uinput|finger|goodix|fpc/i.test(p.id); // some phones list their fingerprint reader as a controller
function pads() {
  const all = navigator.getGamepads?.() || [];
  let first = null; padsOn.length = 0;
  for (const p of all) if (p?.connected) { if (!first || !real(first) && real(p)) first = p; if (!used.includes(p.index) && p.buttons.some(b => b.pressed)) used.push(p.index); }
  for (const i of used) for (const p of all) if (p?.connected && p.index === i && padsOn.length < 4) padsOn.push(p);
  if (!padsOn.length && first) padsOn.push(first);
  return padsOn;
}

// The controller on the screen, for who has none (matriz-paridade.md §3). Automático: there while no real one is connected, and
// back when the screen is touched; Sempre; Desligado: only the menu's button, while no real one is connected. Settings and the
// game's menu write gbPadMode (auto|always|off), gbPadSize (s|m|l), gbPadAlpha (30-80), gbPadGuide ("1": the Xbox button)
// and call gbPadPrefsChanged(); it is read again each time the controller comes back too.
const touch = navigator.maxTouchPoints > 0, vpad = $("#vpad");
const readMode = () => { const m = localStorage.getItem("gbPadMode"); return ["auto", "always", "off"].includes(m) ? m : localStorage.getItem("vpad") === "0" ? "off" : "auto"; };
const screenPad = () => touch && readMode() !== "off";
const drawn = { index: -1, connected: true, axes: [0, 0, 0, 0], buttons: Array.from({ length: 17 }, () => ({ pressed: false, value: 0 })) };
let padMode = "auto", touchWins = false, padView = "", padShown = false, zones = null, drawnBits = 0;
function padPrefs() {
  padMode = readMode();
  const a = Math.max(30, Math.min(80, +localStorage.getItem("gbPadAlpha") || 60)) / 100, s = vpad.style; // see-through pieces, not a see-through layer
  s.setProperty("--k", { s: .85, l: 1.15 }[localStorage.getItem("gbPadSize")] || 1);
  s.setProperty("--peca", `rgba(24,26,30,${a * .97})`); s.setProperty("--traco", `rgba(255,255,255,${a * .27})`); s.setProperty("--rotulo", `rgba(255,255,255,${Math.min(1, .45 + a * .67)})`);
  s.setProperty("--anel", `rgba(255,255,255,${a * .23})`); s.setProperty("--pino", `rgba(40,43,49,${Math.min(1, a * 1.3)})`);
  $("#vpad .gd").hidden = localStorage.getItem("gbPadGuide") !== "1";
  zones = null;
}
window.gbPadPrefsChanged = padPrefs; addEventListener("storage", padPrefs); addEventListener("resize", () => zones = null); padPrefs();
const realOn = all => all.some(real); // connected is enough, but browsers only tell of a controller after its first button
const padOnScreen = (all = pads()) => !!game && !game.watch && touch && (padMode === "always" || padMode === "auto" && (touchWins || !realOn(all)));
// with a real one in use too (Sempre, or the screen touched), the screen's presses join the first real one's
const drawnOnly = [drawn], players = (all = pads()) => padOnScreen(all) && !realOn(all) ? drawnOnly : all;
video.addEventListener("pointerdown", () => { if (game && padMode === "auto") touchWins = true; }); // before its click: no menu, the controller comes back
$("#vpad [data-menu]").onclick = openMenu; // Desligado: the button alone takes touches
function padSet(v) { // "pad", "only" (the menu's button) or "" (hidden)
  if (v && !padView) padPrefs();
  padView = v; padShown = v === "pad"; vpad.hidden = !v; vpad.classList.toggle("only", v === "only");
  fingers.clear(); padUpdate(); // let go of everything
}
// Every finger lands on the one surface and is looked up here: on a piece it presses it, and buttons, cross and A/B/X/Y
// follow it (sliding from A to B, or onto RB, works; between two face buttons both); on no piece it is the left or right stick,
// centred where it landed, held until it lifts. LT/RT hold the finger too: down presses more.
const fingers = new Map(), lights = [];
for (const el of vpad.querySelectorAll("[data-n]")) lights[+el.dataset.n] = [el, "on"];
for (const el of vpad.querySelectorAll("[data-k]")) lights[+el.dataset.k] = [el, "on"];
[..."udlr"].forEach((c, i) => lights[12 + i] = [vpad.querySelector("[data-cross]"), c]); // only the arm pressed lights up
function zonesNow() { // where the pieces are, measured once each time the controller shows or the screen turns
  const o = vpad.getBoundingClientRect(), list = [], at = q => ({ x: (q.left + q.right) / 2 - o.left, y: (q.top + q.bottom) / 2 - o.top });
  for (const el of vpad.querySelectorAll("[data-n], [data-menu], [data-cross], [data-face]")) {
    if (!el.getClientRects().length) continue;
    const r = el.getBoundingClientRect(), z = { el, l: r.left - o.left, t: r.top - o.top, r: r.right - o.left, b: r.bottom - o.top, n: el.dataset.n ? +el.dataset.n : -1 };
    if (el.dataset.face != null) { z.face = [...el.children].map(b => ({ n: +b.dataset.k, ...at(b.getBoundingClientRect()) })); z.fr = el.firstElementChild.offsetWidth * 40 / 56; } // neighbours overlap a little
    list.push(z);
  }
  const sticks = [...vpad.querySelectorAll(".stick")];
  return zones = { o, list, sticks, reach: sticks[0].offsetWidth / 2 };
}
function aim(f, x, y) { // what a finger presses where it is now
  f.bits = 0; f.tn = -1;
  if (f.stick != null) { const s = V.stick(x - f.x0, y - f.y0, zones.reach); f.ax = s.x; f.ay = s.y; f.px = s.px; f.py = s.py; return; }
  const z = f.cap || zones.list[V.pick(zones.list, x, y)];
  f.z = z;
  if (!z) return;
  if (z.face) f.bits = V.face(x, y, z.face, z.fr);
  else if (z.el.dataset.cross != null) f.bits = V.cross((x - z.l) / (z.r - z.l) * 2 - 1, (y - z.t) / (z.b - z.t) * 2 - 1);
  else if (z.n === 6 || z.n === 7) { f.tn = z.n; f.v = V.trigger(f.cap ? y - f.y0 : 0, z.b - z.t); }
  else if (z.n >= 0) f.bits = 1 << z.n;
}
function padUpdate() { // the fingers into the controller the game gets, and the pieces lit
  let bits = 0, t6 = 0, t7 = 0; const on = [null, null];
  drawn.axes.fill(0);
  for (const f of fingers.values()) {
    bits |= f.bits;
    if (f.stick != null) { drawn.axes[f.stick] = f.ax; drawn.axes[f.stick + 1] = f.ay; on[f.side] = f; }
    if (f.tn === 6) t6 = Math.max(t6, f.v); else if (f.tn === 7) t7 = Math.max(t7, f.v);
  }
  bits |= (t6 > 0) << 6 | (t7 > 0) << 7;
  for (let n = 0; n < 17; n++) { const b = drawn.buttons[n]; b.pressed = !!(bits >> n & 1); b.value = n === 6 ? t6 : n === 7 ? t7 : +b.pressed; }
  if (bits & ~drawnBits) navigator.vibrate?.(8); // no such thing on the iPhone
  for (let n = 0, c = bits ^ drawnBits; n < 17; n++) if (c >> n & 1) lights[n][0].classList.toggle(lights[n][1], !!(bits >> n & 1));
  drawnBits = bits;
  zones?.sticks.forEach((r, i) => { r.classList.toggle("on", !!on[i]); if (on[i]) r.firstElementChild.style.transform = `translate(${on[i].px}px, ${on[i].py}px)`; });
}
vpad.addEventListener("pointerdown", ev => {
  if (!padShown) return;
  ev.preventDefault(); sound.play().catch(() => {});
  const zs = zones || zonesNow(), x = ev.clientX - zs.o.left, y = ev.clientY - zs.o.top, z = zs.list[V.pick(zs.list, x, y)], f = { x0: x, y0: y };
  if (!z) {
    const side = x < zs.o.width / 2 ? 0 : 1;
    for (const g of fingers.values()) if (g.side === side) return; // one finger per stick
    f.stick = side * 2; f.side = side;
    zs.sticks[side].style.transform = `translate(${x - zs.reach}px, ${y - zs.reach}px)`;
  } else if (z.n === 6 || z.n === 7) f.cap = z;
  f.menu = z?.el.dataset.menu != null;
  fingers.set(ev.pointerId, f); aim(f, x, y); padUpdate();
});
vpad.addEventListener("pointermove", ev => { const f = fingers.get(ev.pointerId), zs = f && (zones || zonesNow()); if (f) { aim(f, ev.clientX - zs.o.left, ev.clientY - zs.o.top); padUpdate(); } });
for (const t of ["pointerup", "pointercancel"]) vpad.addEventListener(t, ev => {
  const f = fingers.get(ev.pointerId); if (!f) return;
  fingers.delete(ev.pointerId); padUpdate();
  if (t === "pointerup" && f.menu && f.z?.el.dataset.menu != null) { sendPads(true); openMenu(); } // the PRO2SIR button: this page's menu, never the PC
});
const padOut = new DataView(new ArrayBuffer(2 + 15 * 4)), padLast = new Uint8Array(15 * 4);
let padLastLen = -1;
const axis = x => Math.round(Math.max(-1, Math.min(1, x || 0)) * 32767);
function sendPads(none, list = players()) {
  const n = none ? 0 : list.length, v = padOut, len = 2 + 15 * n;
  for (let i = 0; i < n; i++) {
    const raw = list[i], p = physical(raw, i), b = p.buttons, at = 2 + 15 * i, mix = i === 0 && raw !== drawn && padShown, d = drawn.buttons; let bits = mix ? drawnBits : 0;
    for (let k = 0; k < b.length && k < 17; k++) if (b[k].pressed && (k < 16 || i > 0 || guideToPC || raw === drawn)) bits |= 1 << k; // a real first one's Guide only when held; the screen's Xbox button always
    v.setUint8(at, i); v.setUint32(at + 1, bits >>> 0);
    v.setUint8(at + 5, Math.round(Math.max(b[6]?.value || 0, mix ? d[6].value : 0) * 255)); v.setUint8(at + 6, Math.round(Math.max(b[7]?.value || 0, mix ? d[7].value : 0) * 255));
    for (let k = 0; k < 4; k++) v.setInt16(at + 7 + 2 * k, axis(mix && (drawn.axes[k & 2] || drawn.axes[k | 1]) ? drawn.axes[k] : p.axes[k]));
  }
  const now = performance.now();
  let same = len === padLastLen;
  for (let k = 2; same && k < len; k++) same = v.getUint8(k) === padLast[k - 2];
  if (same && now - lastSent < 50 && !none) return; // again now and then: packets may get lost
  for (let k = 2; k < len; k++) padLast[k - 2] = v.getUint8(k);
  padLastLen = len; lastSent = now; seq = seq + 1 & 0xffff; v.setUint16(0, seq);
  if (conn?.pad.readyState === "open") conn.pad.send(new Uint8Array(v.buffer, 0, len));
}
// fast only with a game on screen; the menus are fine with 60 times a second, and the background with less
setTimeout(function padLoop() { try { padTick(); } finally { setTimeout(padLoop, document.hidden ? 250 : game && stage.classList.contains("live") ? 4 : 16); } });
function padTick() {
  const all = pads(), list = players(all), p = list[0], live = stage.classList.contains("live"), guide = p !== drawn && !!p?.buttons[16]?.pressed, now = performance.now();
  if (touchWins && all.some(q => used.includes(q.index) && q.buttons.some(b => b.pressed))) touchWins = false; // Automático: a real one in use hides the screen's
  const view = !game || !live || game.watch || !touch ? "" : padOnScreen(all) ? "pad" : padMode === "off" && !realOn(all) ? "only" : "";
  if (view !== padView) padSet(view);
  if (guide && !guideAt) guideAt = now;
  if (guide && game && live && now - guideAt > 500) guideToPC = true;
  if (!guide && guideAt) {
    const tap = !guideToPC && now - guideAt <= 500; guideAt = 0; guideToPC = false;
    if (tap && game) { if (live) { sendPads(true); nav = held(); openMenu(); } else if (inFull() || app || game.inline) { menu = false; overlay(); } return; } // opens this page's menu, and closes it
  }
  if ($("#padTest").open) {
    showPad(p, exitAt && p?.buttons[1]?.pressed ? Math.min(1, (now - exitAt) / 1000) : 0);
    if (!p?.buttons[1]?.pressed) exitAt = 0; else if (!exitAt) exitAt = now; else if (now - exitAt > 1000) { exitAt = 0; nav = held(); $("#padTest").close(); }
    return;
  }
  if (game && live) {
    if (game.away && p?.buttons[0]?.pressed) askFocus();
    sendPads(false, list); nav = held(); // what is pressed for the game means nothing to the menu until it is let go
    const out = p !== drawn && p && [4, 5, 8, 9].every(n => p.buttons[n]?.pressed), only = p !== drawn && p?.buttons.every((b, n) => b.pressed === (n === 8)); // LB + RB + Select + Start leaves; Select alone, held, opens the menu
    if (!out && !only) exitAt = 0; else if (!exitAt) exitAt = now; else if (now - exitAt > (out ? 900 : 600)) { exitAt = 0; if (out) leave(); else { sendPads(true); openMenu(); } }
    return;
  }
  if (p) navigate(p);
}
const held = () => Object.fromEntries(["a", "b", "x", "y", "start", "select", "up", "down", "left", "right", "l", "r"].map(k => [k, Infinity]));
const topDialog = () => [...document.querySelectorAll("dialog[open]")].pop();
function navigate(p) {
  const x = p.axes[0] || 0, y = p.axes[1] || 0, b = n => p.buttons[n]?.pressed;
  const on = { a: b(0), b: b(1), x: b(2), y: b(3), select: b(8), start: b(9), up: b(12) || y < -.6, down: b(13) || y > .6, left: b(14) || x < -.6, right: b(15) || x > .6, l: b(4), r: b(5) };
  const now = performance.now();
  for (const k in on) {
    if (!on[k]) { nav[k] = 0; continue; }
    const once = ["a", "b", "x", "y", "start", "select"].includes(k);
    if (nav[k] && (once || now < nav[k])) continue;
    nav[k] = now + (nav[k] ? 130 : 350);
    document.documentElement.classList.add("pad"); // after a touch the browser wouldn't show where the focus is
    if (k === "a") { const on = chosenHere(); if (!on) move(k); if (on || document.activeElement === $("#games")) document.activeElement.click(); }
    else if (k === "b") { if (topDialog()) topDialog().close(); else if (game && (inFull() || app || game.inline)) { menu = false; overlay(); } }
    else if (["x", "y", "start", "select"].includes(k)) { if (!game && !topDialog() && !$("#library").hidden) listButton(k); }
    else if ("lr".includes(k)) { if (!game && !topDialog()) step(k === "l" ? -1 : 1); }
    else move(k);
  }
}
// the same buttons as in the Android app (ux.md §3.2): Y the game's options, Start the settings, X watch, Select close the open game
function listButton(k) {
  if (k === "y") return gameOptions(games[chosen]);
  if (k === "start") return openSettings();
  if (k === "x") { const g = games.find(g => g.by); return g ? play(g) : toast("Ninguém está jogando agora."); }
  const open = games.find(g => g.close); if (open) endGame(open.name);
}
addEventListener("pointerdown", () => document.documentElement.classList.remove("pad"), true);
const scope = () => topDialog() || (game ? $("#over") : document.body);
const chosenHere = () => document.activeElement !== document.body && scope().contains(document.activeElement);
function move(dir) {
  if (document.activeElement === $("#games") && (dir === "left" || dir === "right")) return step(dir === "left" ? -1 : 1);
  const all = [...document.querySelectorAll("button, select, input, #games")].filter(e => e.getClientRects().length && scope().contains(e));
  const now = document.activeElement, from = all.includes(now) ? now.getBoundingClientRect() : null;
  if (!from) return (all.includes($("#games")) ? $("#games") : all[0])?.focus({ preventScroll: true });
  const v = dir === "up" || dir === "down", sign = dir === "up" || dir === "left" ? -1 : 1;
  const mid = r => [r.left + r.width / 2, r.top + r.height / 2], [fx, fy] = mid(from);
  let best = null, bestD = Infinity;
  for (const e of all) {
    const [ex, ey] = mid(e.getBoundingClientRect()), ahead = (v ? ey - fy : ex - fx) * sign, side = Math.abs(v ? ex - fx : ey - fy);
    if (ahead > 8 && ahead + side * 3 < bestD) { best = e; bestD = ahead + side * 3; }
  }
  best?.focus({ preventScroll: true }); best?.scrollIntoView({ block: "nearest" });
}
const padText = () => $("#padState").textContent = pads().length ? "A  Jogar     LB RB  Trocar     Y  Opções do jogo     ☰  Configurações" : mobile ? "Sem controle ligado: ele aparece na tela durante o jogo" : "Ligue um controle neste computador e aperte um botão";
const padChange = () => { padText(); if ($("#settings").open) drawSettings(); };
addEventListener("gamepadconnected", e => { if (real(e.gamepad)) touchWins = false; padChange(); }); addEventListener("gamepaddisconnected", padChange); padText();

// ---- the rest
$("#paste").onsubmit = e => {
  e.preventDefault();
  useLink($("#link").value);
};
function useLink(text) {
  if (!readLink(text)) return toast("Isto não é um link do PRO2SIR. Copie de novo e cole aqui.");
  history.replaceState(null, "", location.pathname + "#" + linkIn(text)); start();
}
$("#pasteBtn").onclick = async () => { // the iPhone shows its own Paste bubble
  try { useLink(await navigator.clipboard.readText()); }
  catch { $("#link").focus(); toast("Segure o dedo no campo e toque em Colar."); }
};
// ---- settings, as in the phone's app: the same 6 groups, a line for each setting, with what it is set to now
const RES = { full: "Máxima", 1080: "1080p", 720: "720p" }, FORMAT = () => wide() ? "Tela inteira" : "16:9, sem esticar";
const QUAL = { auto: "Automática", high: "Alta", medium: "Média", low: "Leve" }, QF = { high: 1, medium: .6, low: .35 }; // as Game.java gbApplyQuality
const QSAYS = { auto: "leve nos dados móveis", high: "a mais nítida", medium: "menos internet", low: "para conexão fraca" };
const FPS = { 30: "30 FPS", 60: "60 FPS", 90: "90 FPS", 120: "120 FPS" }; // as the Android app; the PC takes 30-120
const valid = (key, all, none) => { const v = localStorage.getItem(key); return v in all ? v : none; };
const general = { res: () => valid("quality", RES, "full"), fps: () => valid("fps", FPS, "60"), q: () => valid("gbQuality", QUAL, "auto") }; // "quality" was the resolution's name
// A game's own resolution, FPS and quality over the general ones, as the Android app's GbProfiles: "res;fps;quality", "" = general
const profKey = g => "gbProf:" + (conn ? hex(conn.fp) : "") + "|" + g.name;
const profile = g => { const [res = "", fps = "", q = ""] = (g && localStorage.getItem(profKey(g)) || "").split(";"); return { res, fps, q }; };
const hasProfile = g => { const p = profile(g); return !!(p.res + p.fps + p.q); };
const setProfile = (g, p) => { const v = [p.res, p.fps, p.q].join(";"); if (v === ";;") localStorage.removeItem(profKey(g)); else localStorage.setItem(profKey(g), v); };
const using = (g, k) => profile(g)[k] || general[k]();
const adaptOn = g => using(g, "q") === "auto" && localStorage.getItem("gbAdapt") !== "0";
const wide = () => localStorage.getItem("format") === "wide";
const muted = () => localStorage.getItem("mute") === "1", bar = () => localStorage.getItem("bar") !== "0";
const flip = (key, on) => { localStorage.setItem(key, on ? "1" : "0"); sound.muted = muted(); overlay(); };
sound.muted = muted();
// the controller on the screen reads these (gbPadMode, gbPadSize, gbPadAlpha = opacity of its pieces, in %)
const PADMODE = { auto: "Automático", always: "Sempre", off: "Desligado" }, PADSIZE = { s: "Pequeno", m: "Médio", l: "Grande" };
const PADALPHA = [["80", "Pouca"], ["60", "Média"], ["45", "Muita"], ["30", "Máxima"]];
const setPadMode = m => { localStorage.setItem("gbPadMode", m); localStorage.setItem("vpad", m === "off" ? "0" : "1"); padPrefs(); overlay(); }; // "vpad": the older name
// the real controller's own settings: dead zone and A/B, X/Y swapped (the one on the screen has its own)
let deadZone = +localStorage.getItem("gbDead") / 100 || 0, swapAB = localStorage.getItem("gbSwapAB") === "1";
const fixed = [];
function physical(p, i) { // what is sent for a real controller: the same object over and over, this runs 250 times a second
  if (typeof Gamepad === "undefined" || !(p instanceof Gamepad) || !deadZone && !swapAB) return p;
  const o = fixed[i] ??= { axes: [0, 0, 0, 0], buttons: Array.from({ length: 17 }, () => ({ pressed: false, value: 0 })) };
  for (let k = 0; k < 17; k++) { const b = p.buttons[swapAB && k < 4 ? k ^ 1 : k]; /* A↔B and X↔Y, as the Android app */ o.buttons[k].pressed = !!b?.pressed; o.buttons[k].value = b?.value || 0; }
  for (let a = 0; a < 4; a += 2) {
    const x = p.axes[a] || 0, y = p.axes[a + 1] || 0, m = Math.hypot(x, y), k = m <= deadZone ? 0 : (m - deadZone) / (1 - deadZone) / m;
    o.axes[a] = x * k; o.axes[a + 1] = y * k;
  }
  return o;
}
const pick = (title, text, options, now) => new Promise(done => {
  const d = $("#pick"); $("#pickTitle").textContent = title; $("#pickText").textContent = text;
  $("#pickList").replaceChildren(...options.map(([k, name]) => {
    const [, main, small] = /^(.+?)(?: \((.+)\))?$/.exec(name), b = el("button"); b.append(el("b", main)); if (small) b.append(el("span", small)); if (k === now) b.setAttribute("aria-current", "true"); b.onclick = () => { d.close(); done(k); }; return b;
  }));
  d.onclose = () => { if (!d.open) done(null); }; d.showModal(); // open again: the close of the one before isn't this one's
});
// a general image setting; the picture comes back with it
async function setImage(key, title, text, options, now) {
  const v = await pick(title, game ? "A imagem volta em instantes; o jogo continua aberto." : text, options, now);
  if (v == null || v === now) return;
  localStorage.setItem(key, v); most = Infinity; await again();
}
const pickRes = () => setImage("quality", "Resolução", "Menos pontos: menos travadas em conexão fraca.", [["full", "Máxima (a da sua tela)"], ["1080", "1080p"], ["720", "720p (para internet lenta)"]], general.res());
const pickFps = () => setImage("fps", "FPS", "Quadros por segundo. Mais é mais fluido e gasta mais internet.", Object.entries(FPS), general.fps());
const pickQ = () => setImage("gbQuality", "Qualidade", "Quanto de internet a imagem usa.", Object.entries(QUAL).map(([k, v]) => [k, `${v} (${QSAYS[k]})`]), general.q());
async function menuQuality() { // in the game: the quality in use, this game's own if it has one
  const g = game?.g, now = using(g, "q");
  const q = await pick("Qualidade", "A imagem volta em instantes; o jogo continua aberto.", [...Object.entries(QUAL).map(([k, v]) => [k, `${v} (${QSAYS[k]})`]), ["more", "Resolução e FPS…"]], now);
  if (q === "more") return openSettings("image");
  if (!q || q === now) return;
  const where = hasProfile(g) ? await pick("Mudar onde?", g.name + " tem perfil próprio.", [["one", "Só neste jogo"], ["all", "Em todos"]]) : "all";
  if (!where) return;
  if (where === "one") setProfile(g, { ...profile(g), q });
  else { localStorage.setItem("gbQuality", q); if (profile(g).q) setProfile(g, { ...profile(g), q: "" }); }
  most = Infinity; again();
}
async function again(say = "Ajustando a imagem…", quiet) { // the picture, asked for once more as it is chosen now
  if (!quiet) overlay();
  if (game) { const c = conn; game.live = false; c.before = await decoded(c); if (!quiet) showCard(say); askGame(c, game.g); }
}
const pickFormat = () => { localStorage.setItem("format", wide() ? "" : "wide"); return again(); };
const padSize = () => valid("gbPadSize", PADSIZE, "m"), padAlpha = () => (PADALPHA.find(([k]) => k === localStorage.getItem("gbPadAlpha")) || PADALPHA[1]);
async function pickPadSize() { const v = await pick("Tamanho do controle na tela", "", Object.entries(PADSIZE), padSize()); if (v) { localStorage.setItem("gbPadSize", v); padPrefs(); } }
async function pickPadAlpha() { const v = await pick("Transparência do controle na tela", "", PADALPHA, padAlpha()[0]); if (v) { localStorage.setItem("gbPadAlpha", v); padPrefs(); } }
async function pickPadMode() { // in the game's menu its size and transparency too, as Configurações › Controles e toque
  const m = await pick("Controle na tela", "Automático: some quando você liga um controle e volta se você tocar na tela.", [...Object.entries(PADMODE),
    ["size", `Tamanho (${PADSIZE[padSize()]})`], ["alpha", `Transparência (${padAlpha()[1]})`]], readMode());
  if (m === "size") return pickPadSize();
  if (m === "alpha") return pickPadAlpha();
  if (m) setPadMode(m);
}
$("#ovQuality").onclick = menuQuality; $("#ovSound").onclick = () => flip("mute", !muted()); $("#ovPad").onclick = pickPadMode;

const iosPage = navigator.standalone === false; // the iPhone's browser: only the icon on the Home Screen gives the page the whole screen
$("#fullMenu").hidden = app || !(document.fullscreenEnabled || iosPage);
$("#fullMenu").onclick = () => iosPage && !document.fullscreenEnabled ? toHome() : document.fullscreenElement ? document.exitFullscreen() : pageFull().catch(() => toast("O navegador não deixou agora."));
// The Home Screen icon has storage of its own on the iPhone, so it needs a link of its own: it goes in the address the icon keeps.
async function toHome(title = "Tela cheia desde o menu") {
  if (!conn || conn.closed) return toast("Primeiro conecte ao PC.");
  try {
    const { url } = await conn.ask({ t: "icon" }), mine = url.slice(url.indexOf("#"));
    history.replaceState(null, "", "?icone" + mine);
    $("#askAlt").onclick = () => navigator.clipboard.writeText(location.href).then(() => toast("Link copiado. Agora cole no ícone."), () => toast("Não deu para copiar.")); // an icon made another way asks for it
    await ask(title, "O iPhone só dá a tela toda para quem abre pelo ícone:\n1. Toque em Compartilhar (o quadrado com a seta).\n2. Toque em “Adicionar à Tela de Início”.\n3. Abra pelo ícone. Se ele pedir um link, volte aqui e toque em “Copiar link”.", "Entendi", "Copiar link");
    $("#askAlt").onclick = null;
  } catch (e) { toast(e.message || "Não deu certo agora."); }
}

const addr = what => new URLSearchParams(location.search).has(what);
// On the iPhone's browser the address always holds an unused link for the Home Screen icon (the PC keeps giving the same until one uses it)
async function iconAddr() {
  if (!conn || conn.closed) return;
  try { const { url } = await conn.ask({ t: "icon" }); history.replaceState(null, "", "?icone" + url.slice(url.indexOf("#"))); } catch {}
}
// ---- the icon in two steps: the first link only puts it on the Home Screen, the second is pasted in it and connects it
const ios = kind === "iPhone" || kind === "iPad";
function stepOne() {
  help("Coloque o ícone no " + kind, iosNotSafari ? "Passo 1 de 2. Faça no Safari: toque em “Copiar link”, abra o Safari e cole." : "Passo 1 de 2. É uma vez só.", [
    ["share", "Compartilhar", "Não achou? Toque antes em •••"],
    ["add", "Adicionar à Tela de Início", "Fica mais para baixo na lista"],
    ["ok", "Adicionar", "Se aparecer “Abrir como app web”, deixe ligado"],
    ["pad", "Abra o ícone PRO2SIR", "E faça o passo 2, que está na tela do PC"]], null, "steps");
  $("#copy").hidden = !iosNotSafari;
}
function stepTwo() {
  help("Conecte o ícone ao PC", "Passo 2 de 2. Este link vale uma vez só.", [
    ["copy", "Copiar link", "No botão laranja, aqui embaixo"],
    ["pad", "Abra o ícone PRO2SIR", "Ele está na Tela de Início"],
    ["ok", "Colar link", "O ícone conecta e mostra os jogos"]], () => { history.replaceState(null, "", location.pathname + location.hash); start(); }, "steps");
  $("#copy").hidden = false; $("#retry").textContent = "Jogar aqui, sem o ícone";
}
const pasteHere = why => help("Cole o link do PC", why || "É o link do passo 2, na tela do PC. Para jogar no PC de outra pessoa, peça o link para ela.", [], null, "paste");

const askPc = (o = {}) => Promise.race([conn.ask({ t: "pc", ...o }), wait(o.what ? 15000 : 2500)]);
async function changePc(what, draw) {
  const was = pcSays; pcSays = { ...was, [what]: !was[what] }; draw();
  const now = await askPc({ what, on: pcSays[what] }).catch(e => { toast(e.message || "O PC não aceitou."); });
  pcSays = now || was; draw();
}

// Play history kept on this device only, as the Android app's GbHistory: newest first, at most 50 sessions; the one being
// played is saved every 30 s, so a page closed in the middle keeps it.
const played = {
  cur: null,
  all() { try { return JSON.parse(localStorage.getItem("gbHistory")) || []; } catch { return []; } },
  begin(name, s, resume) {
    if (resume && this.cur?.game === name) return this.event("reconexão");
    this.end();
    const now = Date.now();
    this.cur = { id: now, game: name, start: now, res: s.w + "x" + s.h, fps: s.fps, kbps: s.kbps, net: conn.welcome.near ? "na rede do PC" : "fora de casa", events: [], sum: [0, 0, 0, 0, 0, 0], worstLoss: -1 };
    this.save();
  },
  sample(fps, ping, loss, kbps) { // -1: no data
    const c = this.cur; if (!c) return;
    [fps, ping, kbps].forEach((v, i) => { if (v >= 0) { c.sum[2 * i] += v; c.sum[2 * i + 1]++; } });
    if (loss >= 0) c.worstLoss = Math.max(c.worstLoss, loss);
    if (Date.now() - c.saved >= 30000) this.save();
  },
  event(what) { const c = this.cur; if (c) c.events.push({ t: Math.round((Date.now() - c.start) / 1000), what }); },
  end() { if (this.cur) this.save(); this.cur = null; },
  save() {
    const c = this.cur, avg = i => c.sum[2 * i + 1] ? c.sum[2 * i] / c.sum[2 * i + 1] : -1;
    c.saved = Date.now(); Object.assign(c, { secs: Math.round((c.saved - c.start) / 1000), avgFps: avg(0), avgPing: avg(1), avgKbps: avg(2) });
    try { localStorage.setItem("gbHistory", JSON.stringify([c, ...this.all().filter(e => e.id !== c.id)].slice(0, 50))); } catch {}
  },
  remove(id) { localStorage.setItem("gbHistory", JSON.stringify(id ? this.all().filter(e => e.id !== id) : [])); },
};
const duration = secs => secs >= 3600 ? `${Math.floor(secs / 3600)} h ${Math.floor(secs % 3600 / 60)} min` : Math.max(1, Math.floor(secs / 60)) + " min";
async function showHistory() {
  const all = played.all();
  if (!all.length) return ask("Histórico de jogo", `Nenhuma sessão ainda. Cada jogo que você abrir aparece aqui, só neste ${thing}.`, "Entendi");
  const day = new Intl.DateTimeFormat("pt-BR", { day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit" }), total = all.reduce((n, e) => n + (e.secs || 0), 0);
  const k = await pick("Histórico de jogo", `${all.length} sessões · ${duration(total)} jogando`, [...all.slice(0, 11).map(e => [String(e.id), `${e.game.replace(/[()]/g, "")} (${day.format(e.start)} · ${duration(e.secs || 0)})`]), ["clear", "Apagar tudo"]]);
  if (k === "clear") { if (await ask("Apagar o histórico?", `Todas as sessões guardadas neste ${thing} somem.`, "Apagar tudo")) played.remove(); return; }
  const e = all.find(e => String(e.id) === k); if (!e) return;
  const num = (v, unit = "") => v < 0 ? "sem dados" : Math.round(v) + unit;
  const text = `${duration(e.secs || 0)} · ${e.res} · ${e.fps} FPS · ${e.net}\nFPS médio: ${num(e.avgFps)}    Ping médio: ${num(e.avgPing, " ms")}    Pior perda: ${e.worstLoss < 0 ? "sem dados" : e.worstLoss.toFixed(1).replace(".", ",") + "%"}\n`
    + `Dados recebidos: ${num(e.avgKbps / 1000, " Mbps")} (média)    Taxa pedida: ${Math.round(e.kbps / 1000)} Mbps` + e.events.map(x => `\n${duration(x.t)}: ${x.what}`).join("");
  if (await ask(e.game, text, "Apagar esta sessão")) played.remove(e.id);
}

// games hidden on this device only, for each PC
const hiddenKey = () => "gbHidden:" + (conn ? hex(conn.fp) : "");
const hiddenHere = () => { try { return JSON.parse(localStorage.getItem(hiddenKey())) || []; } catch { return []; } };
const setHidden = list => localStorage.setItem(hiddenKey(), JSON.stringify(list));
async function showHidden() {
  const name = await pick("Jogos ocultos", `Só neste ${thing}. Toque em um para mostrar de novo.`, hiddenHere().map(n => [n, n.replace(/[()]/g, "")]));
  if (name == null) return;
  setHidden(hiddenHere().filter(n => n !== name));
  if (!$("#library").hidden) library().catch(() => {});
}

// Y on a game (or Opções): what can be done with it here
async function gameOptions(g) {
  if (!g || topDialog()) return;
  const k = await pick(g.name, "", [["play", g.by ? "Assistir" : g.open ? "Continuar" : "Jogar"], ["profile", `Perfil deste jogo (${hasProfile(g) ? "usa o próprio" : "usa as Configurações"})`],
    ["hide", `Ocultar neste ${thing} (volta em Configurações › Sobre)`], g.close && ["end", "Fechar o jogo no PC"]].filter(Boolean));
  if (k === "play") play(g);
  else if (k === "profile") editProfile(g);
  else if (k === "hide") { setHidden([...hiddenHere(), g.name]); library().catch(() => {}); }
  else if (k === "end") endGame(g.name);
}
async function editProfile(g) {
  for (;;) {
    const p = profile(g), name = (all, v) => all[v] || "Geral", fields = { res: ["Resolução", RES], fps: ["FPS", FPS], q: ["Qualidade", QUAL] };
    const k = await pick("Perfil de " + g.name, "Vale só para este jogo. “Geral” usa as Configurações.", [...Object.entries(fields).map(([f, [t, all]]) => [f, `${t} (${name(all, p[f])})`]),
      ["done", "Pronto"], hasProfile(g) && ["clear", "Apagar o perfil"]].filter(Boolean));
    if (k === "clear") return setProfile(g, { res: "", fps: "", q: "" });
    if (!fields[k]) return;
    const [t, all] = fields[k], v = await pick(t, "Para " + g.name, [["", "Igual às configurações"], ...Object.entries(all)], p[k]);
    if (v != null) setProfile(g, { ...p, [k]: v });
  }
}

async function forgetPC() {
  const c = conn;
  if (!await ask("Esquecer este PC?", `Este ${thing} deixa de abrir ${c.welcome.pc}, e o PC tira ele da lista de aparelhos. Para voltar, peça um link novo.`, "Esquecer")) return;
  if (game) leave(true);
  conn = null; // the PC removes this device and hangs up: that is no dropped connection
  c.send({ t: "forget" }); await wait(500); c.close(); await forget({ id: hex(c.fp) }); caches.delete("pics").catch(() => {}); history.replaceState(null, "", location.pathname); $("#settings").close(); start();
}
async function shutdownPC() {
  if (!await ask("Desligar o PC?", (game ? "O jogo aberto fecha sem salvar. " : "") + "Para jogar de novo, alguém precisa ligar o PC.", "Desligar")) return;
  $("#settings").close(); turnOff(conn);
}
const svgIcon = name => {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg"), use = document.createElementNS("http://www.w3.org/2000/svg", "use");
  use.setAttribute("href", "#i-" + name); svg.setAttribute("aria-hidden", "true"); svg.append(use); return svg;
};
// one line: on = a switch; otherwise its value and an arrow
function row(icon, name, run, { sub, value, on, danger } = {}) {
  const b = el("button"), what = el("span");
  what.className = "what"; what.append(el("b", name)); if (sub) what.append(el("span", sub));
  b.append(svgIcon(icon), what);
  if (on != null) { b.setAttribute("role", "switch"); b.setAttribute("aria-checked", !!on); b.append(Object.assign(el("span"), { className: "sw" })); }
  else { if (value) b.append(Object.assign(el("span", value), { className: "value" })); b.append(svgIcon("next")); }
  if (danger) b.className = "danger";
  b.onclick = async () => { await run(); if ($("#settings").open) drawSettings(); };
  return b;
}
const testPad = () => { $("#padTest").showModal(); $("#padTest").focus(); return new Promise(ok => $("#padTest").addEventListener("close", ok, { once: true })); }; // the lines are drawn again (and get the focus back) only after it
const padSays = () => pads().length ? idOf(pads()[0]).name : "Nenhum controle";
const GROUPS = {
  image: ["image", "Imagem e internet", () => `${RES[general.res()]} · ${general.fps()} FPS · ${QUAL[general.q()]}`, () => [
    row("image", "Qualidade", pickQ, { value: QUAL[general.q()], sub: game && hasProfile(game.g) ? "Este jogo usa o próprio perfil" : "Quanto de internet a imagem usa" }),
    row("image", "Resolução", pickRes, { value: RES[general.res()] }),
    row("image", "FPS", pickFps, { value: FPS[general.fps()] }),
    row("image", "Ajuste automático", () => {
      localStorage.setItem("gbAdapt", localStorage.getItem("gbAdapt") === "0" ? "1" : "0");
      if (game) { const s = size(game.g); game.adapt = !game.watch && adaptOn(game.g) ? new Adapt(s.want, s.kbps) : null; } // on again: adjusts from now, not from the next game
    }, { on: localStorage.getItem("gbAdapt") !== "0", sub: "Na Automática, baixa e volta a subir com a internet" }),
    row("full", "Formato", pickFormat, { value: FORMAT() })]],
  sound: ["sound", "Som", () => muted() ? "Mudo" : "Ligado", () => [row("sound", "Mudo", () => flip("mute", !muted()), { on: muted(), sub: "Só neste " + thing + "; o jogo segue com som" })]],
  pad: ["pad", "Controles e toque", () => touch ? "Controle na tela " + PADMODE[readMode()].toLowerCase() : pads().length ? "Controle conectado" : "Sem controle", () => [
    touch && row("pad", "Controle na tela", pickPadMode, { value: PADMODE[readMode()] }),
    touch && row("pad", "Tamanho", pickPadSize, { value: PADSIZE[padSize()] }),
    touch && row("pad", "Transparência", pickPadAlpha, { value: padAlpha()[1] }),
    touch && row("pad", "Botão Xbox na tela", () => { localStorage.setItem("gbPadGuide", localStorage.getItem("gbPadGuide") === "1" ? "0" : "1"); padPrefs(); }, { on: localStorage.getItem("gbPadGuide") === "1", sub: "Acima do botão PRO2SIR, vai para o PC (Xbox Game Bar, menu do Steam)" }),
    row("pad", "Testar controle", testPad, { value: padSays() }),
    row("pad", "Zona morta", async () => { const v = await pick("Zona morta", "Quanto o analógico do controle mexe antes de contar. Aumente se o jogo anda sozinho.", [["0", "Nenhuma"], ["5", "5%"], ["7", "7%"], ["10", "10%"], ["15", "15%"], ["20", "20%"]], String(Math.round(deadZone * 100))); if (v != null) { localStorage.setItem("gbDead", v); deadZone = +v / 100; } }, { value: deadZone ? Math.round(deadZone * 100) + "%" : "Nenhuma", sub: "Do controle ligado ao " + thing }),
    row("pad", "Inverter A/B e X/Y", () => { swapAB = !swapAB; localStorage.setItem("gbSwapAB", swapAB ? "1" : "0"); }, { on: swapAB, sub: "Para controles com A e B (e X e Y) trocados de lugar" }),
    row("list", "Botões", () => ask("Botões", "Nos jogos: A joga · Y opções do jogo · ☰ Configurações · X assiste quem está jogando · View fecha o jogo aberto · LB e RB trocam de jogo.\nJogando: botão Xbox abre o menu (segure para o do PC) · segure View para o menu · LB + RB + View + ☰ volta aos jogos." + (touch ? "\nNo controle na tela: o botão PRO2SIR, embaixo no meio, abre o menu; os analógicos aparecem onde você encostar o dedo." : "") + "\nNos menus: A escolhe · B volta.", "Entendi"))]],
  play: ["bar", "Durante o jogo", () => bar() ? "Barra ligada" : "Barra desligada", () => [
    row("bar", "Barra no jogo", () => flip("bar", !bar()), { on: bar(), sub: "FPS, ping e internet em cima da imagem" }),
    row("list", "Histórico de jogo", showHistory, { value: played.all().length + " sessões" })]],
  pc: ["monitor", "Este PC", () => conn ? conn.welcome.pc + " · conectado" : "", () => [
    pcSays && row("monitor", "Manter monitor ligado", () => changePc("keep", drawSettings), { on: pcSays.keep, sub: "O monitor do PC fica ligado durante o jogo" }),
    pcSays && row("light", "Luzes do PC", () => changePc("night", drawSettings), { on: pcSays.night, sub: "Apagam durante o jogo" }),
    !$("#fullMenu").hidden && (iosPage && !document.fullscreenEnabled ? row("full", "Tela cheia pelo ícone", toHome, { sub: "Abrir pelo ícone da tela inicial" })
      : row("full", "Tela cheia", () => $("#fullMenu").click(), { on: !!document.fullscreenElement })),
    pcSays?.canShutdown && row("power", "Desligar o PC", shutdownPC, { sub: "Pede ao PC para desligar" }),
    conn && row("close", "Esquecer este PC", forgetPC, { danger: true })]],
  about: ["pc", "Sobre", () => conn?.welcome.v ? "PC na versão " + conn.welcome.v : "", () => [
    row("pc", "Esta página", () => ask("Esta página", `PRO2SIR no navegador, de ${new Date(document.lastModified).toLocaleDateString("pt-BR")}. Ela se atualiza sozinha.`, "Entendi"), { value: new Date(document.lastModified).toLocaleDateString("pt-BR") }),
    conn && row("monitor", "PRO2SIR no PC", () => ask("PRO2SIR no PC", `${conn.welcome.v ? "Versão " + conn.welcome.v : "Uma versão antiga"}.${pcOld() ? " Atualize o PRO2SIR no PC para tudo funcionar." : ""}`, "Entendi"), { value: pcOld() ? "Desatualizado" : conn.welcome.v }),
    hiddenHere().length > 0 && row("list", "Jogos ocultos", showHidden, { value: String(hiddenHere().length) })]],
};
let group = "image";
function drawSettings() {
  const where = [$("#groups"), $("#rows")].find(x => x.contains(document.activeElement)), at = where ? [...where.children].indexOf(document.activeElement) : -1;
  $("#groups").replaceChildren(row("pad", "Testar controle", testPad, { sub: padSays() }), ...Object.entries(GROUPS).map(([k, [icon, name, says]]) => {
    const b = row(icon, name, () => { group = k; }, { sub: says() });
    if (k === group) b.setAttribute("aria-current", "true");
    return b;
  }));
  const [, name, says, rows] = GROUPS[group];
  $("#groupName").textContent = name; $("#groupSays").textContent = group === "pc" ? says() : "";
  $("#rows").replaceChildren(...rows().filter(Boolean));
  if (where) (where.children[at] || where.lastElementChild)?.focus({ preventScroll: true });
}
function openSettings(g = "image") {
  group = g; drawSettings(); if (!$("#settings").open) $("#settings").showModal();
  $("#settings .side").scrollTop = 0; $("#groups [aria-current]").focus({ preventScroll: true }); // the tester, the first line, stays in sight
  if (conn && !conn.welcome.guest) askPc().then(p => { pcSays = p || null; if ($("#settings").open) drawSettings(); }, () => {});
}
$("#gear").onclick = () => openSettings();
document.addEventListener("fullscreenchange", () => { if ($("#settings").open) drawSettings(); });
document.querySelectorAll("[data-close]").forEach(b => b.onclick = () => b.closest("dialog").close());
const BRANDS = { "054c": "Sony", "045e": "Microsoft", 3537: "GameSir", "2dc8": "8BitDo", "057e": "Nintendo", "046d": "Logitech", 1532: "Razer", "0b05": "ASUS" }; // as GbPadsActivity.java
// a browser's "Name (… Vendor: 054c Product: 0ce6)" or "054c-0ce6-Name"
const idOf = p => {
  const [, vid = "", pid = ""] = /(?:vendor:\s*|^)([0-9a-f]{4})(?:\s*product:\s*|-)([0-9a-f]{4})/i.exec(p?.id || "") || [];
  return { name: p?.id.replace(/\s*\(.*/, "").replace(/^[0-9a-f]{4}-[0-9a-f]{4}-/i, "").trim() || "Controle", vid: vid.toLowerCase(), pid: pid.toLowerCase() };
};
const modelKey = i => "gbPadModel:" + (i.vid ? i.vid + ":" + i.pid : i.name); // the picture the person chose for it
const padModel = (p, i = idOf(p)) => { const own = localStorage.getItem(modelKey(i)); return !p ? "tele" : own in NAMES ? own : modelOf(i.name, i.vid); };
$("#padModel").onclick = e => { // by touch: a controller's buttons do nothing in the tester
  const p = pads()[0], all = Object.keys(NAMES); e.currentTarget.blur();
  if (p) localStorage.setItem(modelKey(idOf(p)), all[(all.indexOf(padModel(p)) + 1) % all.length]);
};
let padPicture = null; // made the first time the tester opens
function showPad(p, hold = 0) { // hold: how much of the second with B held has gone by
  const i = idOf(p), model = padModel(p, i), names = NAMES[model];
  (padPicture ??= new PadView($("#padPic"))).use(model); padPicture.show(p);
  const say = (id, t) => { if ($(id).textContent !== t) $(id).textContent = t; };
  const keys = p ? p.buttons.flatMap((b, n) => b.pressed ? [names[n] || "Extra " + (n + 1)] : []) : [], sig = keys.join(); // no button goes unseen
  say("#padName", p ? i.name : "Nenhum controle");
  say("#padId", p ? [BRANDS[i.vid], i.vid && i.vid + ":" + i.pid, p.buttons.length + " botões", p.axes.length + " eixos"].filter(Boolean).join(" · ") : "");
  say("#padSay", p ? `Segure ${names[1]} por 1 segundo para sair` : "Ligue por USB ou Bluetooth e aperte um botão.");
  $("#padModel").hidden = !p; $("#padExtra").hidden = !(p && model === "tele" && (i.vid === "3537" || /gamesir/i.test(i.name)) && !/\b(x[3-5]|g8)/i.test(i.name));
  $("#padTest [data-close]").hidden = !!p; $("#padHold").hidden = !p; $("#padHold").style.backgroundSize = hold * 100 + "% 100%";
  for (const a of [0, 2]) {
    const x = p?.axes[a] || 0, y = p?.axes[a + 1] || 0, d = $("#xy" + a), n = v => (Math.abs(v) < .005 ? 0 : v).toFixed(2).replace(".", ",");
    d.setAttribute("cx", x * 50); d.setAttribute("cy", y * 50); say("#xyv" + a, p ? `X ${n(x)}\nY ${n(y)}` : "");
  }
  if ($("#padKeys").dataset.on !== sig) { $("#padKeys").dataset.on = sig; $("#padKeys").replaceChildren(...keys.map(k => el("b", k))); }
}
$("#padTest").addEventListener("cancel", e => { if (pads().length) e.preventDefault(); }); // with a controller, only holding B leaves
addEventListener("hashchange", () => location.reload()); // a page left open may be an old one
if ("serviceWorker" in navigator) navigator.serviceWorker.register("sw.js").catch(() => {});
navigator.storage?.persist?.();
showCard("PRO2SIR");
start();
