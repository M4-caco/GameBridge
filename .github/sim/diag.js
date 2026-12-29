let ticks = 0, frames = 0, pauses = 0;
setInterval(() => ticks++, 4); (function f() { frames++; requestAnimationFrame(f); })();
video.addEventListener("pause", () => pauses++);
localStorage.setItem("vpad", "VPAD"); localStorage.setItem("format", "FORMAT"); const dark = document.createElement("canvas"); dark.width = 32; dark.height = 16;
const say = o => fetch("diag", { method: "POST", body: JSON.stringify(o) }).catch(() => {});
for (const t of ["touchstart", "touchend", "touchcancel", "click"]) addEventListener(t, e => say({ ev: t, on: e.target.id || e.target.className || e.target.tagName, x: Math.round(e.changedTouches?.[0]?.clientX ?? e.clientX), y: Math.round(e.changedTouches?.[0]?.clientY ?? e.clientY) }), true);
addEventListener("error", e => say({ error: e.message })); addEventListener("unhandledrejection", e => say({ reject: String(e.reason) }));
for (const k of ["warn", "error"]) { const o = console[k]; console[k] = (...a) => { o(...a); say({ [k]: a.map(String).join(" ") }); }; }
setInterval(async () => {
  const st = conn && !conn.closed ? [...(await conn.pc.getStats()).values()] : [], v = st.find(s => s.type === "inbound-rtp" && s.kind === "video") || {}, pair = st.find(s => s.type === "candidate-pair" && s.nominated) || {};
  let light = -1; try { const g = dark.getContext("2d", { willReadFrequently: true }); g.drawImage(video, 0, 0, 32, 16); light = Math.round(g.getImageData(0, 0, 32, 16).data.reduce((a, b) => a + b, 0) / 2048 - 64); } catch (e) { light = String(e); }
  const vp = document.querySelector("#vpad");
  say({ light, vpad: vp ? !vp.hidden : null, cls: document.querySelector("#stage").className, shown: !document.querySelector("#stage").hidden, inline: game?.inline, card: video.srcObject === cardStream, tr: (video.srcObject?.getVideoTracks?.() || []).map(t => t.readyState + t.muted).join(), rs: video.readyState, ct: video.currentTime, ticks, raf: frames, pauses, paused: video.paused, muted: video.muted, full: video.webkitDisplayingFullscreen, can: video.webkitSupportsFullscreen, fsEnabled: !!document.fullscreenEnabled, vw: video.videoWidth, vh: video.videoHeight,
    dec: v.framesDecoded, rec: v.framesReceived, lost: v.packetsLost, nack: v.nackCount, pli: v.pliCount, fps: v.framesPerSecond, dt: v.totalDecodeTime, drop: v.framesDropped, jb: v.jitterBufferDelay / v.jitterBufferEmittedCount, rtt: pair.currentRoundTripTime, live: game?.live, snd: !sound.paused, sndt: sound.currentTime, energy: (st.find(s => s.type === "inbound-rtp" && s.kind === "audio") || {}).totalAudioEnergy, in: [innerWidth, innerHeight], scr: [screen.width, screen.height, devicePixelRatio], sa: navigator.standalone, hash: location.hash.length, vis: document.visibilityState,
    lock: !!lock, target: conn?.pc.getReceivers?.().map(r => r.jitterBufferTarget), sec: isSecureContext });
  ticks = 0; frames = 0;
}, 1000);
