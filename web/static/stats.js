// The admin stats page (web/stats.html). It reads /stats?format=json every 5 seconds (statspage.go) and draws it.
// Player names come from players, so they only ever go in as text (never as HTML).
(() => {
  const $ = (id) => document.getElementById(id);
  const REFRESH_MS = 5000;
  const THEMES = [['woogles', 'Woogles'], ['woogles-dark', 'Woogles Dark'], ['balsa', 'Balsa'], ['forest', 'Forest'], ['pastel', 'Pastel'], ['midnight', 'Midnight']];
  const VALUES = { A: 1, B: 3, C: 3, D: 2, E: 1, F: 4, G: 2, H: 4, I: 1, J: 8, K: 5, L: 1, M: 3, N: 1, O: 1, P: 3, Q: 10, R: 1, S: 1, T: 1, U: 1, V: 4, W: 4, X: 8, Y: 4, Z: 10 };
  const SERIES = [['games', 'Games in progress', '--c1'], ['players', 'Players connected', '--c2'], ['tvs', 'TVs connected', '--c3']];

  // ---- small helpers ----
  function el(tag, props, ...kids) {
    const n = document.createElement(tag);
    for (const [k, v] of Object.entries(props || {})) {
      if (v == null || v === false) continue;
      if (k === 'class') n.className = v;
      else if (k === 'text') n.textContent = v;
      else if (k.startsWith('data-') || k.startsWith('aria-')) n.setAttribute(k, v);
      else n[k] = v;
    }
    for (const c of kids.flat()) if (c != null && c !== false) n.append(c instanceof Node ? c : String(c));
    return n;
  }
  function tile(ch, cls) {
    const c = (ch || '?').toUpperCase();
    return el('span', { class: 'stile' + (cls ? ' ' + cls : ''), 'aria-hidden': 'true' }, c, VALUES[c] ? el('sub', {}, VALUES[c]) : null);
  }
  const fmt = (n) => (n ?? 0).toLocaleString();
  function ago(sec) {
    sec = Math.max(0, Math.round(sec));
    if (sec < 60) return sec + ' s';
    const m = Math.floor(sec / 60); if (m < 60) return m + ' min';
    const h = Math.floor(m / 60); if (h < 48) return h + ' h ' + (m % 60) + ' min';
    return Math.floor(h / 24) + ' d ' + (h % 24) + ' h';
  }
  function clockText(ms) {
    const neg = ms < 0, s = Math.floor(Math.abs(ms) / 1000);
    return (neg ? '−' : '') + Math.floor(s / 60) + ':' + String(s % 60).padStart(2, '0');
  }
  const css = (v) => getComputedStyle(document.documentElement).getPropertyValue(v).trim();

  // ---- theme ----
  let themeChosen = null;
  try { themeChosen = localStorage.getItem('wt_stats_theme'); } catch {}
  if (themeChosen) document.documentElement.dataset.theme = themeChosen;
  for (const [id, name] of THEMES) $('theme').append(el('option', { value: id, text: name }));
  $('theme').value = document.documentElement.dataset.theme;
  $('theme').onchange = () => {
    themeChosen = $('theme').value;
    document.documentElement.dataset.theme = themeChosen;
    try { localStorage.setItem('wt_stats_theme', themeChosen); } catch {}
    if (data) drawChart();
  };

  // ---- refresh ----
  let data = null, fetchedAt = 0, paused = false, timer = 0, failing = false;
  async function load() {
    clearTimeout(timer);
    try {
      const r = await fetch('/stats?format=json', { cache: 'no-store', headers: { Accept: 'application/json' } });
      if (!r.ok) throw new Error('HTTP ' + r.status);
      data = await r.json();
      fetchedAt = Date.now();
      failing = false;
      $('error').classList.add('hidden');
      if (!themeChosen && data.defaultTheme && data.defaultTheme !== document.documentElement.dataset.theme) {
        document.documentElement.dataset.theme = data.defaultTheme;
        $('theme').value = data.defaultTheme;
      }
      render();
    } catch (e) {
      failing = true;
      $('error').textContent = "Can't reach the server (" + e.message + "). Showing the last numbers; retrying…";
      $('error').classList.remove('hidden');
    }
    liveBadge();
    if (!paused) timer = setTimeout(load, REFRESH_MS);
  }
  function liveBadge() {
    const b = $('live');
    b.classList.toggle('on', !paused && !failing);
    b.classList.toggle('bad', failing);
    $('liveText').textContent = failing ? 'Offline' : paused ? 'Paused' : data ? 'Live · updated ' + ago((Date.now() - fetchedAt) / 1000) + ' ago' : 'Connecting…';
  }
  $('pause').onclick = () => {
    paused = !paused;
    $('pause').textContent = paused ? 'Resume' : 'Pause';
    if (paused) clearTimeout(timer); else load();
    liveBadge();
  };
  document.addEventListener('visibilitychange', () => { if (!document.hidden && !paused) load(); });

  // ---- render ----
  const isLive = (r) => r.tvs + r.players + r.spectators > 0 || ((r.phase === 'playing' || r.phase === 'paused') && r.idleSec < 900);
  function render() {
    renderKpis();
    const rooms = data.rooms || [];
    renderGames(rooms.filter(isLive));
    renderRooms(rooms.filter((r) => !isLive(r)));
    drawChart();
    renderTotals();
    renderServer();
  }

  function renderKpis() {
    const n = data.now;
    const k = (letter, label, val, sub, extra) => el('div', { class: 'card kpi' },
      el('div', { class: 'lbl' }, tile(letter), label), el('div', { class: 'val' }, fmt(val), extra || null), el('div', { class: 'sub', text: sub }));
    $('kpis').replaceChildren(
      k('G', 'Games now', n.playing, `${n.vsBot} vs computer · ${n.vsPerson} two-player${n.paused ? ` · ${n.paused} paused` : ''}`),
      k('P', 'Players', n.players, `phones in a seat, in ${n.withPlayers} room${n.withPlayers === 1 ? '' : 's'}${n.linked ? ` · ${n.linked} linked to woogles.io` : ''}`),
      k('T', 'TVs', n.tvs, `in ${n.withTV} room${n.withTV === 1 ? '' : 's'} · peak ${fmt(data.lifetime.counters.peakClients)} connections`),
      k('W', 'Watching', n.spectators, 'phones following a game, not seated'),
      k('R', 'Rooms', n.rooms, `${n.active15m} active in 15 min · ${n.active24h} in 24 h`, el('small', {}, ' / ' + n.roomLimit)),
    );
  }

  function seatRow(r, i) {
    const s = r.seats[i];
    if (!s) return el('div', { class: 'seat empty' }, tile('?', 'blank'), el('div', { text: 'Empty seat' }));
    const inGame = r.phase !== 'lobby';
    const sm = s.bot ? (s.level || 'Computer') : (s.connected ? 'connected' : 'phone not connected');
    let clock = null;
    if (inGame && s.clockMs != null) {
      const running = (r.phase === 'playing') && r.turn === i;
      clock = el('span', { class: 'clock' + (running ? '' : ' stop'), 'data-ms': s.clockMs, 'data-run': running ? '1' : '' }, clockText(s.clockMs));
      paintClock(clock, s.clockMs);
    }
    const won = r.phase === 'over' && r.winner === i;
    return el('div', { class: 'seat' + (r.turn === i ? ' turn' : '') },
      tile(s.bot ? 'B' : (s.name || '?')[0]),
      el('div', { class: 'who' },
        el('div', { class: 'nm' }, el('span', { class: 'dot' + (s.connected ? '' : ' off'), title: s.connected ? 'connected' : 'not connected' }), el('span', { text: s.name }),
          s.linked ? el('span', { class: 'linked', title: 'linked to a woogles.io account', text: '✓' }) : null, won ? el('span', { class: 'win', text: '★ won' }) : null),
        el('div', { class: 'sm', text: sm + (inGame && r.phase !== 'over' ? ` · ${s.tiles} tiles` : '') })),
      inGame ? el('span', { class: 'score', text: s.score }) : el('span'),
      clock || el('span'));
  }
  function paintClock(node, ms) {
    node.textContent = clockText(ms);
    node.classList.toggle('out', ms < 0);
    node.classList.toggle('low', ms >= 0 && ms < 120000);
  }
  function phaseTag(r) {
    const t = { lobby: 'In lobby', playing: 'Playing', paused: 'Paused', over: 'Game over' }[r.phase] || r.phase;
    return el('span', { class: 'tag ' + r.phase, text: t });
  }
  function lastMove(r) {
    const m = r.lastMove;
    if (!m) return null;
    const who = r.seats[m.seat]?.name || 'Player';
    if (m.type === 'pass') return el('span', {}, 'Last: ', el('b', { text: who }), ' passed');
    if (m.type === 'exchange') return el('span', {}, 'Last: ', el('b', { text: who }), ' exchanged');
    return el('span', {}, 'Last: ', el('b', { text: who }), ' ', el('span', { class: 'word', text: (m.words || []).join(', ') }), ` for ${m.score}`, m.bingo ? el('span', { class: 'bingo', text: ' · bingo!' }) : null);
  }
  function renderGames(live) {
    $('liveHint').textContent = live.length ? `${live.length} room${live.length === 1 ? '' : 's'} with someone connected` : '';
    if (!live.length) {
      $('games').replaceChildren(el('div', { class: 'card emptyState' },
        el('div', { class: 'row' }, ...'QUIET'.split('').map((c) => tile(c))), "Nobody's playing right now."));
      return;
    }
    $('games').replaceChildren(...live.map((r) => {
      const devices = [];
      devices.push(el('span', {}, el('b', { text: r.tvs }), r.tvs === 1 ? ' TV' : ' TVs'));
      devices.push(el('span', {}, el('b', { text: r.players }), r.players === 1 ? ' phone' : ' phones'));
      if (r.spectators) devices.push(el('span', {}, el('b', { text: r.spectators }), ' watching'));
      const foot = [];
      if (r.phase !== 'lobby') {
        foot.push(el('span', {}, 'Bag ', el('b', { text: r.bag })), el('span', {}, 'Move ', el('b', { text: r.moves })));
        const lm = lastMove(r); if (lm) foot.push(lm);
      }
      if (r.phase === 'over' && r.endReason) foot.push(el('span', { text: r.endReason === 'time' ? 'Ended on time' : r.endReason === 'resign' ? 'Resigned' : '' }));
      return el('article', { class: 'card game' + (r.tvs + r.players + r.spectators ? '' : ' idle') },
        el('div', { class: 'gHead' }, el('span', { class: 'code', text: r.code }), phaseTag(r),
          r.reviewing ? el('span', { class: 'tag review', text: 'Reviewing' }) : null,
          el('span', { class: 'meta', text: `${r.lexicon} · ${r.timeMin} min · game ${Math.max(1, r.gameNo)}` })),
        seatRow(r, 0), seatRow(r, 1),
        el('div', { class: 'gFoot' }, ...foot),
        el('div', { class: 'gFoot' }, ...devices, el('span', { text: r.idleSec < 5 ? 'active now' : 'last action ' + ago(r.idleSec) + ' ago' }),
          r.music ? el('span', { text: '♪ ' + r.music }) : null));
    }));
  }
  // The running clocks count down between refreshes.
  setInterval(() => {
    if (data) liveBadge();
    const gone = Date.now() - fetchedAt;
    for (const c of document.querySelectorAll('.clock[data-run="1"]')) paintClock(c, Number(c.dataset.ms) - gone);
  }, 1000);

  let showAll = false;
  function renderRooms(rest) {
    const total = data.now.rooms;
    $('roomsHint').textContent = `${rest.length} with nobody connected · ${total} rooms in all · ${data.now.roomsOnDisk} saved on disk`;
    const head = el('thead', {}, el('tr', {}, ...['Room', 'State', 'Players', 'Score', 'Lexicon', 'Game', 'Last used'].map((h, i) => el('th', { class: i === 3 || i === 5 ? 'num' : '', text: h }))));
    const list = showAll ? rest : rest.slice(0, 15);
    const body = el('tbody', {}, list.length ? list.map((r) => {
      const names = r.seats.map((s) => s ? s.name + (s.bot ? ' (bot)' : '') : '—').join(' vs ');
      const score = r.phase === 'lobby' ? '—' : r.seats.map((s) => s ? s.score : 0).join(' – ');
      return el('tr', {}, el('td', {}, el('span', { class: 'code', text: r.code })), el('td', {}, phaseTag(r)),
        el('td', { text: names }), el('td', { class: 'num', text: score }), el('td', { text: r.lexicon }),
        el('td', { class: 'num', text: r.gameNo || '—' }), el('td', { text: ago(r.idleSec) + ' ago' }));
    }) : el('tr', {}, el('td', { class: 'none', colSpan: 7, text: 'No other rooms.' })));
    $('rooms').replaceChildren(head, body);
    const more = $('moreRooms');
    more.classList.toggle('hidden', rest.length <= 15);
    more.textContent = showAll ? 'Show fewer' : `Show all ${rest.length}`;
  }
  $('moreRooms').onclick = () => { showAll = !showAll; renderRooms(data.rooms.filter((r) => !isLive(r))); };

  // ---- chart ----
  let rangeH = 24;
  try { rangeH = Number(localStorage.getItem('wt_stats_range')) || 24; } catch {}
  for (const b of $('range').children) {
    b.classList.toggle('on', Number(b.dataset.h) === rangeH);
    b.onclick = () => {
      rangeH = Number(b.dataset.h);
      try { localStorage.setItem('wt_stats_range', rangeH); } catch {}
      for (const x of $('range').children) x.classList.toggle('on', x === b);
      drawChart();
    };
  }
  const NS = 'http://www.w3.org/2000/svg';
  const svgEl = (tag, attrs) => { const n = document.createElementNS(NS, tag); for (const [k, v] of Object.entries(attrs)) n.setAttribute(k, v); return n; };
  // Four whole-number steps up the axis (people and games come in ones).
  function niceMax(v) { const raw = Math.max(1, Math.ceil(v / 4)), p = 10 ** Math.floor(Math.log10(raw)), f = raw / p; return (f <= 1 ? 1 : f <= 2 ? 2 : f <= 5 ? 5 : 10) * p * 4; }
  function drawChart() {
    const h = data.history || { points: [], everySec: 300 };
    const end = Date.now(), start = end - rangeH * 3600e3;
    const pts = (h.points || []).filter((p) => p.t * 1000 >= start);
    const cur = { games: data.now.playing, players: data.now.players, tvs: data.now.tvs };
    $('legend').replaceChildren(...SERIES.map(([k, name, c]) => el('span', {}, el('i', { style: `background:var(${c})` }), name, el('b', { text: cur[k] }))));
    const box = $('chart');
    renderHistTable(pts);
    if (!pts.length) {
      box.replaceChildren(el('div', { class: 'chartEmpty', text: 'Collecting activity: the first sample arrives within 5 minutes of a start, then one every 5 minutes.' }));
      return;
    }
    const W = Math.max(300, box.clientWidth), H = box.clientHeight, L = 34, R = 10, T = 8, B = 24, iw = W - L - R, ih = H - T - B;
    const max = niceMax(Math.max(1, ...pts.map((p) => Math.max(p.games, p.players, p.tvs))));
    const x = (ms) => L + (ms - start) / (end - start) * iw, y = (v) => T + ih - v / max * ih;
    const svg = svgEl('svg', { viewBox: `0 0 ${W} ${H}`, role: 'img', 'aria-label': `Line chart of games, players and TVs over the last ${rangeH === 24 ? '24 hours' : '7 days'}` });
    for (let i = 0; i <= 4; i++) {
      const v = max * i / 4, yy = y(v);
      svg.append(svgEl('line', { class: 'grid', x1: L, x2: W - R, y1: yy, y2: yy }));
      const t = svgEl('text', { x: L - 8, y: yy + 4, 'text-anchor': 'end' }); t.textContent = v; svg.append(t);
    }
    const ticks = W < 560 ? 3 : rangeH === 24 ? 6 : 7;
    for (let i = 0; i <= ticks; i++) {
      const ms = start + (end - start) * i / ticks, d = new Date(ms);
      const t = svgEl('text', { x: x(ms), y: H - 6, 'text-anchor': i === 0 ? 'start' : i === ticks ? 'end' : 'middle' });
      t.textContent = i === ticks ? 'now' : rangeH === 24 ? d.toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' }) : d.toLocaleDateString([], { weekday: 'short', day: 'numeric' });
      svg.append(t);
    }
    const gap = (h.everySec || 300) * 2.5 * 1000;
    for (const [k, , c] of SERIES) {
      let d = '', prev = null;
      const lone = [];
      pts.forEach((p, i) => {
        const ms = p.t * 1000, cmd = prev == null || ms - prev > gap ? 'M' : 'L';
        const next = pts[i + 1];
        if (cmd === 'M' && (!next || next.t * 1000 - ms > gap)) lone.push(p);
        d += `${cmd}${x(ms).toFixed(1)},${y(p[k]).toFixed(1)} `;
        prev = ms;
      });
      svg.append(svgEl('path', { d, fill: 'none', stroke: css(c), 'stroke-width': 2, 'stroke-linejoin': 'round', 'stroke-linecap': 'round' }));
      for (const p of lone) svg.append(svgEl('circle', { cx: x(p.t * 1000), cy: y(p[k]), r: 3, fill: css(c) }));
    }
    const hair = svgEl('line', { class: 'hair', y1: T, y2: T + ih, x1: 0, x2: 0, visibility: 'hidden' });
    const dots = SERIES.map(([, , c]) => svgEl('circle', { r: 4, fill: css(c), stroke: css('--card'), 'stroke-width': 2, cx: 0, cy: 0, visibility: 'hidden' }));
    svg.append(hair, ...dots);
    box.replaceChildren(svg);
    const tip = $('tip');
    box.onpointermove = (e) => {
      const rect = box.getBoundingClientRect(), ms = start + (e.clientX - rect.left - L) / iw * (end - start);
      let best = null, dist = Infinity;
      for (const p of pts) { const dd = Math.abs(p.t * 1000 - ms); if (dd < dist) { dist = dd; best = p; } }
      if (!best || dist > gap) { box.onpointerleave(); return; }
      const xx = x(best.t * 1000);
      hair.setAttribute('x1', xx); hair.setAttribute('x2', xx); hair.setAttribute('visibility', 'visible');
      SERIES.forEach(([k], i) => { dots[i].setAttribute('cx', xx); dots[i].setAttribute('cy', y(best[k])); dots[i].setAttribute('visibility', 'visible'); });
      tip.replaceChildren(el('div', { class: 't', text: new Date(best.t * 1000).toLocaleString([], { weekday: 'short', hour: 'numeric', minute: '2-digit' }) }),
        ...SERIES.map(([k, name, c]) => el('div', { class: 'r' }, el('i', { style: `background:var(${c})` }), el('b', { text: best[k] }), name)));
      tip.classList.remove('hidden');
      const tw = tip.offsetWidth;
      tip.style.left = Math.min(innerWidth - tw - 8, e.clientX + 14) + 'px';
      tip.style.top = Math.max(8, e.clientY - 80) + 'px';
    };
    box.onpointerleave = () => {
      tip.classList.add('hidden');
      for (const n of [hair, ...dots]) n.setAttribute('visibility', 'hidden');
    };
  }
  function renderHistTable(pts) {
    // 24 hours: every sample; 7 days: the busiest sample of each hour.
    let rows = pts;
    if (rangeH > 24) {
      const by = new Map();
      for (const p of pts) {
        const hk = Math.floor(p.t / 3600), o = by.get(hk);
        by.set(hk, o ? { t: hk * 3600, games: Math.max(o.games, p.games), players: Math.max(o.players, p.players), tvs: Math.max(o.tvs, p.tvs) } : { ...p, t: hk * 3600 });
      }
      rows = [...by.values()];
    }
    rows = rows.slice().reverse();
    $('histTable').replaceChildren(
      el('thead', {}, el('tr', {}, el('th', { text: rangeH > 24 ? 'Hour (busiest sample)' : 'Time' }), ...SERIES.map(([, n]) => el('th', { class: 'num', text: n })))),
      el('tbody', {}, rows.length ? rows.map((p) => el('tr', {}, el('td', { text: new Date(p.t * 1000).toLocaleString([], { weekday: 'short', month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' }) }),
        ...SERIES.map(([k]) => el('td', { class: 'num', text: p[k] })))) : el('tr', {}, el('td', { class: 'none', colSpan: 4, text: 'No samples yet.' }))));
  }
  let resizeT = 0;
  addEventListener('resize', () => { clearTimeout(resizeT); resizeT = setTimeout(() => data && drawChart(), 150); });

  // ---- totals ----
  const GROUPS = [
    ['G', 'Games', [['gamesStarted', 'Started'], ['gamesVsBot', 'Against the computer'], ['gamesFinished', 'Played to the end'], ['gamesResigned', 'Resigned'], ['gamesTimedOut', 'Lost on time'], ['gamesAbandoned', 'Ended early'], ['roomsCreated', 'Rooms created']]],
    ['P', 'Play', [['moves', 'Moves'], ['botMoves', 'Computer moves'], ['bingos', 'Bingos'], ['reviews', 'Game reviews'], ['reviewMoves', 'Moves analysed'], ['gcgDownloads', 'Game files downloaded']]],
    ['C', 'Connections', [['connections', 'Connections opened'], ['peakClients', 'Most at once', true], ['peakRooms', 'Most rooms at once', true]]],
    ['V', 'Announcer voice', [['ttsRequests', 'Speech requests'], ['ttsCacheHits', 'From the cache'], ['ttsBusy', 'Too busy'], ['ttsErrors', 'Errors']]],
    ['D', 'Dictionary', [['defLookups', 'Definitions looked up'], ['defCacheHits', 'From the cache'], ['defFailures', 'Failed']]],
    ['W', 'Woogles.io accounts', [['wgLinkStarts', 'Links started'], ['wgLinks', 'Links completed'], ['wgCodeMissing', 'Code not in Player bio yet'], ['gamesRecorded', 'Games added to records']]],
    ['O', 'Woogles.io lookups', [['wgFetches', 'Requests to woogles.io'], ['wgFailures', 'Failed'], ['wgBusy', 'Held back by our limit'], ['wgAvatars', 'Avatars served'], ['wgAvatarFails', 'Avatars failed']]],
    ['L', 'Rate limits hit', [['limitNewRoom', 'New rooms'], ['limitCodeQuery', 'Code lookups'], ['limitTTS', 'Speech'], ['limitDefine', 'Definitions'], ['limitReview', 'Review queue full'], ['limitWoogles', 'Woogles.io links'], ['limitMessages', 'Messages dropped']]],
  ];
  function renderTotals() {
    const life = data.lifetime.counters, run = data.sinceRestart;
    const since = new Date(data.lifetime.since);
    $('sinceHint').textContent = `since ${since.toLocaleDateString([], { year: 'numeric', month: 'short', day: 'numeric' })} · green: since the last restart, ${ago(data.server.uptimeSec)} ago`;
    if (run.connections == null) run.connections = data.now.connSinceRun;
    $('totals').replaceChildren(...GROUPS.map(([letter, title, rows]) => el('div', { class: 'card group' },
      el('h3', {}, tile(letter), title),
      ...rows.map(([k, label, peak]) => el('div', { class: 'fact' }, el('span', { text: label }),
        el('b', {}, fmt(life[k]), peak ? null : el('small', { class: run[k] ? '' : 'zero', text: '+' + fmt(run[k] || 0) })))))));
  }

  function renderServer() {
    const s = data.server, f = data.features, n = data.now;
    const fact = (label, val) => el('div', { class: 'fact' }, el('span', { text: label }), el('b', {}, val));
    const ver = /^[0-9a-f]{7,}/.test(s.version)
      ? el('a', { href: 'https://github.com/jgbrwn/woogles-tv/commit/' + s.version.slice(0, 12), target: '_blank', rel: 'noopener', text: s.version, class: 'mono' })
      : el('span', { class: 'mono', text: s.version });
    $('server').replaceChildren(
      fact('Version', ver), fact('Up for', ago(s.uptimeSec)), fact('Started', new Date(s.started).toLocaleString()),
      fact('Go', s.go), fact('Memory from the OS', s.memoryMB + ' MB'), fact('Heap in use', s.heapMB + ' MB'),
      fact('Goroutines', fmt(s.goroutines)), fact('Connections now', fmt(n.clients)), fact('Connections since start', fmt(n.connSinceRun)),
      fact('Rooms saved on disk', fmt(n.roomsOnDisk)), fact('Woogles-TV records', fmt(n.records)), fact('Woogles.io profiles in memory', fmt(n.profiles)));
    const yn = (v) => el('span', { class: v ? 'yes' : 'no', text: v ? 'on' : 'off' });
    const voice = f.serverVoice ? el('span', { class: 'yes', text: `on · ${f.serverVoice.voices} voices · ${f.serverVoice.cacheMB} MB cached` }) : yn(false);
    $('features').replaceChildren(
      fact('Server voice', voice), fact('Definitions', yn(f.definitions)), fact('Game review', el('span', { class: f.analysis && f.analysis !== 'off' ? 'yes' : 'no', text: String(f.analysis || 'off') })),
      fact('Background music', f.musicStations ? el('span', { class: 'yes', text: f.musicStations + ' stations' }) : yn(false)),
      fact('Chromecast', yn(f.cast)), fact('Woogles.io accounts', yn(f.woogles)), fact('Default theme', (THEMES.find((t) => t[0] === data.defaultTheme) || [0, data.defaultTheme])[1]));
  }

  load();
})();
