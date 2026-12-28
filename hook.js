// Installed in Stremio's page (on every load and re-checked on each poll).
// Watches the player once per second *inside the page* and calls the
// __stremioRPC binding only when something visible changes: route, video,
// play/pause or a seek (> 5 s jump). That turns polling into instant updates.
(() => {
  const VERSION = 5;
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

  window.addEventListener('hashchange', () => {
    S.lastTime = null; S.paused = null; S.sig = '';
    ping('route');
  });

  let busy = false;
  S.timer = setInterval(async () => {
    if (busy) return;
    if (route() !== 'player') { S.paused = null; S.lastTime = null; return; }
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
      S.lastError = '';
    } catch (e) {
      S.lastError = String((e && e.message) || e).slice(0, 200); // surfaced by collect.js
    } finally {
      busy = false;
    }
  }, 1000);
})();
