// The way in from another network (host/rendezvous.go has the PC's side and the why): the page and the PC swap addresses
// through public message relays, sealed with a key that only the link or this phone's pairing gives.
// The same relays are in the PC and in this page's CSP.
const relays = ["wss://relay.primal.net", "wss://nos.lol", "wss://nostr.mom", "wss://relay.ditto.pub", "wss://relay.snort.social"];
export const stun = [{ urls: ["stun:stun.l.google.com:19302", "stun:stun.cloudflare.com:3478"] }];
const kind = 21997;

const utf8 = s => new TextEncoder().encode(s);
const hex = b => [...b].map(x => x.toString(16).padStart(2, "0")).join("");
const join = (...parts) => new Uint8Array(parts.flatMap(p => [...p]));
const sha256 = async b => new Uint8Array(await crypto.subtle.digest("SHA-256", b));
const random = n => crypto.getRandomValues(new Uint8Array(n));

async function sealer(knock) {
  const derive = async (key, what) => new Uint8Array(await crypto.subtle.sign("HMAC", await crypto.subtle.importKey("raw", key, { name: "HMAC", hash: "SHA-256" }, false, ["sign"]), utf8(what)));
  const k = await derive(utf8(knock), "away"), topic = hex(await derive(k, "topic"));
  const key = await crypto.subtle.importKey("raw", await derive(k, "key"), "AES-GCM", false, ["encrypt", "decrypt"]);
  const how = (iv, t) => ({ name: "AES-GCM", iv, additionalData: utf8(t) });
  return {
    out: topic + "a", in: topic + "b",
    async seal(o) { const iv = random(12); return btoa(String.fromCharCode(...iv, ...new Uint8Array(await crypto.subtle.encrypt(how(iv, this.out), key, utf8(JSON.stringify(o)))))); },
    async open(text) { const b = Uint8Array.from(atob(text), c => c.charCodeAt(0)); return JSON.parse(new TextDecoder().decode(await crypto.subtle.decrypt(how(b.slice(0, 12), this.in), key, b.slice(12)))); },
  };
}

// meet sends our half (a promise: the relays connect while it is made) and gives back the PC's. Failing that, why: "blocked" (the PC is there but gave no answer in time),
// "silent" (nobody there) or "norelay" (no relay within reach).
export async function meet(knock, ours) {
  const s = await sealer(knock), id = hex(random(16)), socks = [];
  const pack = async () => JSON.stringify(["EVENT", await event(s.out, await s.seal({ id, at: Date.now(), sdp: await ours }))]); // signed once for all the relays
  let offer = pack(); offer.catch(() => {});
  let reached = false, there = false, found;
  const answer = new Promise(ok => found = ok);
  const send = async ws => { const o = await offer; if (ws.readyState === 1) ws.send(o); };
  for (const url of relays) {
    try {
      const ws = new WebSocket(url); socks.push(ws);
      ws.onopen = () => { reached = true; ws.send(JSON.stringify(["REQ", "p", { kinds: [kind], "#x": [s.in], since: Math.floor(Date.now() / 1000) - 60 }])); send(ws).catch(() => {}); };
      ws.onmessage = async e => {
        try {
          const m = JSON.parse(e.data);
          if (m[0] !== "EVENT") return;
          const a = await s.open(m[2].content);
          if (a.id !== id) return;
          there = true; if (a.sdp) found(a.sdp);
        } catch { } // not from the PC
      };
    } catch { }
  }
  try { await ours; } catch (e) { socks.forEach(ws => ws.close()); throw e; }
  const again = setTimeout(() => { offer = pack(); socks.forEach(send); }, 3500); // the PC takes up to 3 s to hear a new link
  const late = async () => { await new Promise(r => setTimeout(r, 8000)); if (there) await new Promise(r => setTimeout(r, 3000)); };
  const got = await Promise.race([answer, late()]);
  clearTimeout(again); socks.forEach(ws => ws.close());
  return got ? { sdp: got } : { why: there ? "blocked" : reached ? "silent" : "norelay" };
}

// ---- Nostr's envelope (NIP-01, BIP 340), signed with a throwaway key: relays ask for it, we trust nothing in it
const P = 2n ** 256n - 2n ** 32n - 977n, N = 0xfffffffffffffffffffffffffffffffebaaedce6af48a03bbfd25e8cd0364141n;
const G = [0x79be667ef9dcbbac55a06295ce870b07029bfcdb2dce28d959f2815b16f81798n, 0x483ada7726a3c4655da4fbfc0e1108a8fd17b448a68554199c47d08ffb10d4b8n];
const mod = (a, m) => (a %= m) < 0n ? a + m : a;
const big = b => BigInt("0x" + hex(b));
const bytes = n => Uint8Array.from(n.toString(16).padStart(64, "0").match(/../g), x => parseInt(x, 16));
function invert(a) { let r = P, s = mod(a, P), x = 0n, y = 1n; while (s) { const q = r / s; [r, s] = [s, r - q * s]; [x, y] = [y, x - q * y]; } return mod(x, P); }
function add(a, b) {
  if (!a) return b;
  const l = mod(a[0] === b[0] ? 3n * a[0] * a[0] * invert(2n * a[1]) : (b[1] - a[1]) * invert(b[0] - a[0]), P); // same x: only ever a doubling here
  const x = mod(l * l - a[0] - b[0], P);
  return [x, mod(l * (a[0] - x) - a[1], P)];
}
function even(k) { // k·G, with k turned so that y is even
  let p = null;
  for (const bit of k.toString(2)) { if (p) p = add(p, p); if (bit === "1") p = add(p, G); }
  return [p[1] & 1n ? N - k : k, bytes(p[0])];
}
const tagged = async (tag, ...parts) => { const t = await sha256(utf8(tag)); return sha256(join(t, t, ...parts)); };
export async function schnorr(secret, msg, aux) {
  const [d, pub] = even(big(secret)), t = await tagged("BIP0340/aux", aux), db = bytes(d);
  const [k, r] = even(mod(big(await tagged("BIP0340/nonce", t.map((x, i) => x ^ db[i]), pub, msg)), N));
  return { pub, sig: join(r, bytes(mod(k + big(await tagged("BIP0340/challenge", r, pub, msg)) * d, N))) };
}
const secret = random(32);
async function event(topic, content) {
  const e = { pubkey: hex(even(big(secret))[1]), created_at: Math.floor(Date.now() / 1000), kind, tags: [["x", topic]], content };
  const id = await sha256(utf8(JSON.stringify([0, e.pubkey, e.created_at, kind, e.tags, content])));
  return { ...e, id: hex(id), sig: hex((await schnorr(secret, id, random(32))).sig) };
}
