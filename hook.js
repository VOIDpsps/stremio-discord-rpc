// Installed in Stremio's page (on every load and re-checked on each poll).
// Watches the player once per second *inside the page* and calls the
// __stremioRPC binding only when something visible changes: route, video,
// play/pause or a seek (> 5 s jump). That turns polling into instant updates.
(() => {
  const VERSION = 7;
  // Replaced by the app with config.trusted_hosts. The hook does nothing on
  // pages that are not Stremio's UI (it is registered for every document).
  const TRUSTED = /*TRUSTED*/[];
  const trustedOrigin = () => {
    const proto = location.protocol, host = location.hostname.toLowerCase(), hp = location.host.toLowerCase();
    return TRUSTED.some((t) => {
      t = String(t).toLowerCase().trim();
      if (!t) return false;
      if (t.includes(':')) return (proto === 'http:' || proto === 'https:') && hp === t;
      return proto === 'https:' && (host === t || host.endsWith('.' + t));
    });
  };
  if (!trustedOrigin()) return;
  const prev = window.__srpc;
  if (prev && prev.v === VERSION) return;
  if (prev && prev.timer) clearInterval(prev.timer);
  if (prev && prev.setSkip) prev.setSkip(null);

  const S = (window.__srpc = { v: VERSION, timer: 0, paused: null, sig: '', lastTime: null, lastMoveAt: 0, seeks: 0 });
  const PAUSE_AFTER_MS = 2500;

  const ping = (why) => {
    try { if (typeof window.__stremioRPC === 'function') window.__stremioRPC(String(why)); } catch (_) {}
  };
  const api = () => {
    const c = window.core || (window.services && window.services.core);
    if (!c) return null;
    if (c.transport && typeof c.transport.getState === 'function') return c.transport;
    return typeof c.getState === 'function' ? c : null;
  };
  const route = () => (location.hash || '').replace(/^#\/?/, '').split(/[/?]/)[0] || 'board';

  // ---- "Skip intro" button -------------------------------------------------
  // The app sends the segments of the current video; the button shows for
  // the first seconds inside one of them. Only in Stremio's desktop shell,
  // whose player takes the same seek message Stremio itself sends.
  const SKIP_SHOW_MS = 15000;
  const shell = () => {
    const w = window.chrome && window.chrome.webview;
    return w && typeof w.postMessage === 'function' ? w : null;
  };
  let skip = null, skipRaw = '', skipSeg = null, skipSince = 0, skipBtn = null;
  // While a resumed video is still loading, the core already reports the
  // saved position, but the player drops any seek. The button waits for the
  // clock to really run, and a seek that did not land is sent again.
  let runVid = '', runLast = null, running = false, seek = null;
  const sendSeek = () => {
    const w = shell();
    if (w) w.postMessage(JSON.stringify({ id: 0, type: 6, args: ['mpv-set-prop', ['time-pos', seek.target / 1000]] }));
    seek.at = Date.now(); seek.tries++;
  };
  const trackClock = (vid, t, now) => {
    if (vid !== runVid) { runVid = vid; runLast = null; running = false; seek = null; }
    const step = runLast === null ? 0 : t - runLast;
    runLast = t;
    const ran = step > 0 && step < 5000;
    if (ran) running = true;
    if (!seek) return;
    if (t >= seek.target - 1500 || t < seek.from - 1500) seek = null; // arrived, or the user went back
    else if (ran && now - seek.at >= 2500) { if (seek.tries < 4) sendSeek(); else seek = null; }
  };
  const resetClock = () => { runVid = ''; runLast = null; running = false; seek = null; };
  const hideSkip = () => { if (skipBtn) { skipBtn.remove(); skipBtn = null; } };
  S.setSkip = (data) => {
    const raw = JSON.stringify(data);
    if (raw === skipRaw) return;
    skipRaw = raw; skip = data; skipSeg = null;
    hideSkip();
  };
  const showSkip = (label, targetMs) => {
    if (skipBtn) return;
    const b = document.createElement('button');
    b.textContent = label;
    b.style.cssText = 'position:fixed;right:3rem;bottom:9rem;z-index:2147483000;padding:0 1.75rem;height:3.5rem;' +
      'border:0;border-radius:1.75rem;font:600 1.1rem PlusJakartaSans,Segoe UI,sans-serif;color:#fff;' +
      'background:rgba(15,13,32,.85);box-shadow:0 .5rem 1.5rem rgba(0,0,0,.4);cursor:pointer';
    // The player pauses on clicks and presses that reach it.
    for (const ev of ['mousedown', 'mouseup', 'pointerdown', 'pointerup', 'dblclick']) {
      b.addEventListener(ev, (e) => e.stopPropagation());
    }
    b.addEventListener('click', (e) => {
      e.stopPropagation();
      seek = { target: targetMs, from: runLast || 0, at: 0, tries: 0 };
      sendSeek();
      skipSince = -Infinity; // used: stay hidden until this segment is left
      hideSkip();
    });
    (document.fullscreenElement || document.body).appendChild(b);
    skipBtn = b;
  };
  const updateSkip = (p, vid, t, duration, now) => {
    trackClock(vid, t, now);
    const own = p.introOutro; // Stremio's own data: its button has priority
    if (!skip || skip.video !== vid || !running || !shell() || (own && (own.intro || own.outro))) { hideSkip(); return; }
    const end = (s) => s.end || duration;
    const seg = skip.segs.find((s) => t >= s.start && t < end(s) - 2000) || null;
    if (seg !== skipSeg) { skipSeg = seg; skipSince = now; hideSkip(); }
    if (seg && now - skipSince < SKIP_SHOW_MS) showSkip(skip.labels[seg.type], end(seg));
    else hideSkip();
  };

  window.addEventListener('hashchange', () => {
    hideSkip(); resetClock();
    S.lastTime = null; S.paused = null; S.sig = '';
    ping('route');
  });

  let busy = false;
  S.timer = setInterval(async () => {
    if (busy) return;
    if (route() !== 'player') { S.paused = null; S.lastTime = null; hideSkip(); resetClock(); return; }
    const a = api();
    if (!a) return;
    busy = true;
    try {
      const p = await a.getState('player');
      if (!p) return;
      const st = (p.libraryItem && p.libraryItem.state) || {};
      const sr = p.selected && p.selected.streamRequest;
      const vid = (sr && sr.path && sr.path.id) || st.video_id || '';
      const t = Number(st.timeOffset) || 0;
      const now = Date.now();
      // Seek detection runs whatever the source of the paused flag: a jump
      // far from where the clock should be (only judged while playing).
      if (S.lastTime !== null && t !== S.lastTime && S.paused === false) {
        const expected = S.lastTime + (now - S.lastMoveAt);
        if (Math.abs(t - expected) > 5000) S.seeks++;
      }
      if (S.lastTime === null || t !== S.lastTime) { S.lastTime = t; S.lastMoveAt = now; }
      const paused = typeof p.paused === 'boolean'
        ? p.paused                                  // newer cores say it directly
        : now - S.lastMoveAt >= PAUSE_AFTER_MS;     // otherwise: the clock stopped
      S.paused = paused;
      const sig = vid + '|' + paused + '|' + S.seeks;
      if (sig !== S.sig) { S.sig = sig; ping('player'); }
      updateSkip(p, vid, t, Number(st.duration) || 0, now);
      S.lastError = '';
    } catch (e) {
      S.lastError = String((e && e.message) || e).slice(0, 200); // surfaced by collect.js
    } finally {
      busy = false;
    }
  }, 1000);
})();
