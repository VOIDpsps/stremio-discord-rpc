// Runs inside Stremio's WebView (stremio-web) through Runtime.evaluate.
// Returns a small plain object; every field is optional on purpose so the
// Go side can fall back to Cinemeta when the core API is unavailable.
(async () => {
  const dec = (s) => { try { return decodeURIComponent(s); } catch (_) { return s; } };
  const str = (v) => (v === undefined || v === null ? '' : String(v));
  const out = { route: '', type: '', id: '', videoId: '', core: false };
  // When this page (= the Stremio window) was opened, in Unix ms.
  out.openedAt = Math.round((performance && performance.timeOrigin) || 0);

  const hash = (location.hash || '').replace(/^#\/?/, '').split('?')[0];
  const segs = hash.split('/').map(dec);
  out.route = segs[0] || 'board';
  out.hook = !!(window.__srpc && typeof window.__stremioRPC === 'function');
  if (window.__srpc && window.__srpc.lastError) out.hookError = String(window.__srpc.lastError);
  if (out.route === 'player') {
    // /player/:stream/:streamTransportUrl/:metaTransportUrl/:type/:id/:videoId
    out.type = str(segs[4]); out.id = str(segs[5]); out.videoId = str(segs[6]);
  } else if (out.route === 'detail') {
    // /detail/:type/:id/:videoId?
    out.type = str(segs[1]); out.id = str(segs[2]); out.videoId = str(segs[3]);
  }
  if (out.route !== 'player') return out;

  // stremio-web exposes its core globally; newer builds use window.core and
  // core.getState(), older ones window.services.core.transport.getState().
  const core = window.core || (window.services && window.services.core);
  const api = core && (core.transport && typeof core.transport.getState === 'function' ? core.transport : core);
  if (!api || typeof api.getState !== 'function') return out;

  let p;
  try { p = await api.getState('player'); } catch (e) { out.error = str(e && e.message || e); return out; }
  if (!p || typeof p !== 'object') return out;
  out.core = true;

  const sel = p.selected || {};
  const metaPath = sel.metaRequest && sel.metaRequest.path;
  const streamPath = sel.streamRequest && sel.streamRequest.path;
  if (metaPath) { out.type = str(metaPath.type) || out.type; out.id = str(metaPath.id) || out.id; }
  if (streamPath && streamPath.id) out.videoId = str(streamPath.id);

  const li = p.libraryItem || null;
  const st = (li && li.state) || {};
  out.time = Number(st.timeOffset) || 0;      // ms
  out.duration = Number(st.duration) || 0;    // ms
  if (!out.videoId && st.video_id) out.videoId = str(st.video_id);
  if (typeof p.paused === 'boolean') out.paused = p.paused;
  else if (window.__srpc && typeof window.__srpc.paused === 'boolean') out.paused = window.__srpc.paused;
  out.title = str(p.title);

  const mi = p.metaItem;
  const meta = mi && (mi.type === 'Ready' ? mi.content : (mi.type ? null : mi));
  if (meta) {
    out.name = str(meta.name);
    out.poster = str(meta.poster);
    out.year = str(meta.releaseInfo || meta.year || '');
    out.runtime = str(meta.runtime); // fallback when the core reports no duration
    const vids = Array.isArray(meta.videos) ? meta.videos : [];
    const v = vids.find((x) => x && x.id === out.videoId);
    if (v) {
      out.episodeName = str(v.title || v.name);
      out.thumbnail = str(v.thumbnail);
      if (v.season !== undefined) out.season = Number(v.season) || 0;
      if (v.episode !== undefined) out.episode = Number(v.episode) || 0;
      // Episodes in the same season, for "Ep. 5 de 12".
      const se = Number(v.season);
      out.seasonEpisodes = vids.filter((x) => x && Number(x.season) === se && Number(x.episode) > 0).length;
    }
    out.background = str(meta.background);
  } else if (li) {
    out.name = str(li.name);
    out.poster = str(li.poster);
  }
  const si = p.seriesInfo;
  if (si) {
    if (!out.season) out.season = Number(si.season) || 0;
    if (!out.episode) out.episode = Number(si.episode) || 0;
  }
  return out;
})()
