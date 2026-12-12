// Shared helpers for TV + phone clients.
export const VALUES = {A:1,B:3,C:3,D:2,E:1,F:4,G:2,H:4,I:1,J:8,K:5,L:1,M:3,N:1,O:1,P:3,Q:10,R:1,S:1,T:1,U:1,V:4,W:4,X:8,Y:4,Z:10,'?':0};
export const BONUS = {'=':['tw','TRIPLE WORD','3W'], '-':['dw','DOUBLE WORD','2W'], '"':['tl','TRIPLE LETTER','3L'], "'":['dl','DOUBLE LETTER','2L']};
export const COLS = 'ABCDEFGHIJKLMNO';
// How long the computer pauses before moving (the room's botSpeed setting; the server's botPaces).
export const BOT_SPEEDS = ['quick', 'normal', 'relaxed'];
export const BOT_SPEED_NAMES = { quick: 'Quick', normal: 'Normal', relaxed: 'Relaxed' };
export const BOT_SPEED_HELP = { quick: 'Moves after about a second.', normal: 'Pauses a few seconds, like a person would.', relaxed: 'Takes its time: about five to seven seconds.' };
export const nextBotSpeed = (v) => BOT_SPEEDS[(BOT_SPEEDS.indexOf(v || 'normal') + 1) % BOT_SPEEDS.length];
export const THEME_NAMES = { 'woogles': 'Woogles', 'woogles-dark': 'Woogles Dark', 'balsa': 'Balsa', 'forest': 'Forest', 'pastel': 'Pastel', 'midnight': 'Midnight' };

// Computer opponents' faces: one robot per strength, drawn in the avatar's ink with features cut in the player colour.
// SVG rather than an emoji, so they look the same on every TV and phone. Our own drawings (AGPL, like the rest).
const EYES = (r) => `<circle class="k" cx="9" cy="12.8" r="${r}"/><circle class="k" cx="15" cy="12.8" r="${r}"/>`;
const BOX = '<rect x="4.5" y="7.5" width="15" height="12.5" rx="3.5"/>';
const BOT_FACES = {
  // BeginnerBot: a round head with a sprout, big eyes and a smile
  beginner: '<circle cx="12" cy="14" r="7.5"/><path class="s" d="M12 6.8V4.4"/><path d="M12 4.8c0-2 1.5-3.1 3.8-3.1 0 2.1-1.5 3.1-3.8 3.1z"/>'
    + '<circle class="k" cx="9.2" cy="13.5" r="1.8"/><circle class="k" cx="14.8" cy="13.5" r="1.8"/><path class="ks" d="M9.6 17.1a3.2 3.2 0 0 0 4.8 0"/>',
  // BasicBot: a square head, one antenna, ears, a straight mouth
  basic: BOX + '<path class="s" d="M12 7.5V4.8"/><circle cx="12" cy="3.6" r="1.6"/><rect x="2.3" y="11.5" width="2.4" height="4.6" rx="1.1"/>'
    + '<rect x="19.3" y="11.5" width="2.4" height="4.6" rx="1.1"/>' + EYES(1.5) + '<path class="ks" d="M9.6 16.9h4.8"/>',
  // BetterBot: two antennae, square eyes and a grin
  better: BOX + '<path class="s" d="M8.6 7.6 7.1 4.6M15.4 7.6l1.5-3"/><circle cx="6.7" cy="3.7" r="1.4"/><circle cx="17.3" cy="3.7" r="1.4"/>'
    + '<rect class="k" x="7.4" y="11.1" width="3.2" height="3.2" rx="1"/><rect class="k" x="13.4" y="11.1" width="3.2" height="3.2" rx="1"/>'
    + '<rect class="k" x="8.3" y="16" width="7.4" height="2.1" rx="1.05"/>',
  // STEEBot: a domed helmet with a crest and a visor
  stee: '<path d="M4.5 12.5a7.5 7.5 0 0 1 15 0v5a2.5 2.5 0 0 1-2.5 2.5H7a2.5 2.5 0 0 1-2.5-2.5z"/><rect x="10.7" y="2.3" width="2.6" height="4" rx="1.3"/>'
    + '<rect class="k" x="6.2" y="10.6" width="11.6" height="4.2" rx="2.1"/><circle cx="9.4" cy="12.7" r="1.05"/><circle cx="14.6" cy="12.7" r="1.05"/>'
    + '<path class="ks" d="M10 17.6h4"/>',
  // HastyBot: a lightning-bolt antenna, speed lines and narrowed eyes
  hasty: '<rect x="6.5" y="7.5" width="14" height="12.5" rx="3.5"/><path d="M15.2 1.4 11.6 5.9h2.5l-1.6 2.9 4.3-4.9h-2.5z"/>'
    + '<path class="s" d="M1.6 11.2h3M2.6 14h2.6M1.6 16.8h3"/><rect class="k" x="9.3" y="11.9" width="3.4" height="1.9" rx=".95"/>'
    + '<rect class="k" x="14.5" y="11.9" width="3.4" height="1.9" rx=".95"/><path class="ks" d="M11.2 16.9h5"/>',
};
export const botFace = (level) => `<svg class="botFace" viewBox="0 0 24 24" aria-hidden="true">${BOT_FACES[level] || BOT_FACES.basic}</svg>`;
// An avatar's contents: a bot's face, or the player's initial.
export const avatarInner = (seat, name) => seat?.wg?.av ? `<img class="wgAv" src="${esc(seat.wg.av)}" alt="${esc([...(name || '?')][0] || '?')}">` : seat?.bot ? botFace(seat.level) : esc([...(name || '?')][0] || '?');

// ---- woogles.io accounts (woogles.go) ----
// A woogles.io avatar that doesn't load gives way to the player's initial (its alt text).
document.addEventListener('error', (e) => { const t = e.target; if (t?.classList?.contains('wgAv')) t.replaceWith(t.alt || '?'); }, true);
// A country's flag emoji from its two-letter code.
export const flagOf = (cc) => /^[a-z]{2}$/i.test(cc || '') ? String.fromCodePoint(...[...cc.toUpperCase()].map((c) => 0x1f1a5 + c.charCodeAt(0))) : '';
// A linked player's badge: flag, title and woogles.io rating ("✓" marks a linked account).
export function wgTag(wg, { kind = false } = {}) {
  if (!wg) return '';
  const r = wg.r ? `${wg.r}${kind && wg.rk && wg.rk !== 'regular' ? ` <small>${esc(wg.rk)}</small>` : ''}` : '';
  return `<span class="wgTag" title="woogles.io: ${esc(wg.u)}">${flagOf(wg.cc)}${wg.title ? `<b>${esc(wg.title)}</b>` : ''}${r ? `<span class="wgR">${r}</span>` : ''}<span class="wgOk">✓</span></span>`;
}
// The chance the first player beats the second from their woogles.io ratings (Glicko), or null.
export function expectedWin(a, b) {
  if (!a?.r || !b?.r) return null;
  const q = Math.LN10 / 400, rd = Math.sqrt((a.rd || 0) ** 2 + (b.rd || 0) ** 2);
  const g = 1 / Math.sqrt(1 + 3 * q * q * rd * rd / (Math.PI * Math.PI));
  return 1 / (1 + 10 ** (-g * (a.r - b.r) / 400));
}
export const wooglesProfileURL = (u) => `https://woogles.io/profile/${encodeURIComponent(u)}`;

export const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));

export function applyTheme(t) {
  if (t && document.documentElement.dataset.theme !== t) {
    document.documentElement.dataset.theme = t;
    try { localStorage.setItem('wt_theme', t); } catch {}
    const meta = document.querySelector('meta[name=theme-color]');
    if (meta) meta.content = getComputedStyle(document.documentElement).getPropertyValue('--bg').trim();
  }
}
// apply last-used theme immediately to avoid a flash
try { const t = localStorage.getItem('wt_theme'); if (t && !document.documentElement.dataset.home) document.documentElement.dataset.theme = t; } catch {}

export function el(tag, cls, text) {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text != null) e.textContent = text;
  return e;
}

export function tileEl(letter, opts = {}) {
  const blank = opts.blank || (letter >= 'a' && letter <= 'z');
  const t = el('div', 'tile' + (blank ? ' blank' : '') + (opts.cls ? ' ' + opts.cls : ''));
  const L = letter === '?' ? '' : letter.toUpperCase();
  t.append(el('span', 'tl-letter', L));
  const v = blank || letter === '?' ? '' : VALUES[L];
  if (v !== '' && v != null) t.append(el('span', 'tl-val', String(v)));
  return t;
}

// Build a 15x15 board into `root`. Returns cell elements [r][c].
export function buildBoard(root, bonuses, { labels = true } = {}) {
  root.innerHTML = '';
  root.classList.add('board');
  const cells = [];
  for (let r = 0; r < 15; r++) {
    cells.push([]);
    for (let c = 0; c < 15; c++) {
      const b = bonuses ? bonuses[r][c] : ' ';
      const cell = el('div', 'cell');
      cell.dataset.r = r; cell.dataset.c = c;
      if (BONUS[b]) {
        cell.classList.add(BONUS[b][0]);
        if (labels) cell.append(el('span', 'blabel', BONUS[b][2]));
      }
      if (r === 7 && c === 7) { cell.className = 'cell star'; cell.innerHTML = '<span class="blabel">★</span>'; }
      root.append(cell);
      cells[r].push(cell);
    }
  }
  return cells;
}

// Coordinate labels around a board (A-O across the top, 1-15 down the side).
export function buildCoords(top, side) {
  top.innerHTML = COLS.split('').map((c) => `<span>${c}</span>`).join('');
  side.innerHTML = Array.from({ length: 15 }, (_, i) => `<span>${i + 1}</span>`).join('');
}

// Put tiles from board strings into cells. `fresh` = Set of "r,c" to animate.
export function paintBoard(cells, board, { fresh = new Set(), last = new Set(), order = null } = {}) {
  for (let r = 0; r < 15; r++) for (let c = 0; c < 15; c++) {
    const cell = cells[r][c];
    const ch = board ? board[r][c] : '.';
    const existing = cell.querySelector('.tile:not(.pending)');
    const cur = existing ? existing.dataset.ch : '.';
    if (cur !== ch) {
      existing?.remove();
      if (ch !== '.') {
        const t = tileEl(ch);
        t.dataset.ch = ch;
        const k = r + ',' + c;
        if (fresh.has(k)) { t.classList.add('drop'); t.style.animationDelay = ((order ? order.indexOf(k) : 0) * 110) + 'ms'; }
        cell.append(t);
      }
    }
    const t = cell.querySelector('.tile:not(.pending)');
    if (t) t.classList.toggle('last', last.has(r + ',' + c));
    cell.classList.toggle('filled', ch !== '.');
  }
}

export function diffBoards(a, b) {
  const s = new Set();
  if (!b) return s;
  for (let r = 0; r < 15; r++) for (let c = 0; c < 15; c++) {
    if ((a ? a[r][c] : '.') !== b[r][c]) s.add(r + ',' + c);
  }
  return s;
}

// Squares covered by the last tile-placement move in the log, in reading order.
export function lastPlaySquares(log) {
  const s = [];
  if (!log) return s;
  for (let i = log.length - 1; i >= 0; i--) {
    const m = log[i];
    if (m.type === 'play') {
      [...m.tiles].forEach((ch, k) => {
        if (ch === '.') return;
        const r = m.vert ? m.row + k : m.row, c = m.vert ? m.col : m.col + k;
        s.push(r + ',' + c);
      });
      return s;
    }
    if (m.type === 'pass' || m.type === 'exchange') return s;
  }
  return s;
}

export function describeMove(m, names) {
  const who = names[m.player] || '?';
  switch (m.type) {
    case 'play': return { who, text: (m.words && m.words.length ? m.words[0] : m.tiles.replace(/\./g, '·')).toUpperCase(), detail: m.pos, score: m.score, bingo: m.bingo };
    case 'exchange': return { who, text: `Exchanged ${m.count}`, score: 0, quiet: true };
    case 'pass': return { who, text: 'Passed', score: 0, quiet: true };
    case 'endrack': return { who, text: `2× rack ${m.rack}`, score: m.score, quiet: true };
    case 'penalty': return { who, text: `Rack ${m.rack}`, score: m.score, quiet: true };
    case 'time': return { who, text: 'Time penalty', score: m.score, quiet: true };
    case 'adjust': return { who, text: 'Win on time', score: m.score, quiet: true };
    default: return { who, text: m.type, score: m.score, quiet: true };
  }
}

export function fmtClock(ms) {
  const neg = ms < 0; let s = Math.abs(ms) / 1000;
  s = neg ? Math.ceil(s) : Math.floor(s);
  const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), sec = s % 60;
  const body = h ? `${h}:${String(m).padStart(2, '0')}:${String(sec).padStart(2, '0')}` : `${m}:${String(sec).padStart(2, '0')}`;
  return (neg ? '−' : '') + body;
}

// Live clock helper: keeps server snapshot + local receive time.
export function clockNow(clock, recvAt, seat) {
  if (!clock) return null;
  let ms = clock.remaining[seat];
  if (clock.running === seat && !clock.paused) ms -= performance.now() - recvAt;
  return ms;
}
export function paintTimer(node, clock, recvAt, seat) {
  if (!clock) { node.classList.add('hidden'); return; }
  node.classList.remove('hidden');
  const ms = clockNow(clock, recvAt, seat);
  node.textContent = fmtClock(ms);
  node.classList.toggle('out', ms < 0);
  node.classList.toggle('low', ms >= 0 && ms < Math.min(120000, clock.initialMs / 10));
  node.classList.toggle('idle', clock.running !== seat);
  node.classList.toggle('paused', clock.paused && clock.running === seat);
}

// Reconnecting websocket.
export function connect(params, onMsg, onStatus) {
  let ws, timer, delay = 500, closed = false, fails = 0;
  const api = { send(obj) { if (ws && ws.readyState === 1) ws.send(JSON.stringify(obj)); }, close() { closed = true; ws?.close(); }, params };
  function open() {
    const proto = location.protocol === 'https:' ? 'wss' : 'ws';
    const qs = new URLSearchParams(api.params).toString();
    ws = new WebSocket(`${proto}://${location.host}/ws?${qs}`);
    let opened = false;
    ws.onopen = () => { opened = true; fails = 0; delay = 500; onStatus?.(true); };
    ws.onmessage = (e) => { try { onMsg(JSON.parse(e.data)); } catch (err) { console.error(err); } };
    ws.onclose = () => {
      if (!opened) fails++;
      onStatus?.(false, fails);
      if (!closed) { clearTimeout(timer); timer = setTimeout(open, delay); delay = Math.min(delay * 2, 5000); }
    };
  }
  open();
  document.addEventListener('visibilitychange', () => { if (!closed && !document.hidden && ws.readyState > 1) { clearTimeout(timer); open(); } });
  return api;
}

// What the server says about itself: { ready: true }, { ready: false, step, label, detail } while it starts up
// (startup.go), or { ready: false } when it doesn't answer at all.
export async function serverStatus() {
  try {
    const r = await fetch('/api/ready', { cache: 'no-store' });
    if (r.ok || r.status === 503) return await r.json();
    return { ready: r.status < 500 }; // an older server without /api/ready: up if it answered at all
  } catch { return { ready: false }; }
}

// The "Reconnecting…" badge. While the server starts up, it says what the server is doing, with a spinner.
// Returns a function to call with the socket's state; it resolves to the server's status when offline.
export function connBadge(node) {
  let gen = 0;
  return async (ok) => {
    const g = ++gen;
    node.classList.toggle('hidden', ok);
    if (ok) return { ready: true };
    const st = await serverStatus();
    if (g !== gen) return st;
    node.innerHTML = '';
    node.append(el('span', 'spin'), st.step ? `Woogles-TV is starting · ${st.label}…` : 'Reconnecting…');
    return st;
  };
}

// The theme, music and computer speed a screen last chose. Each room it creates starts with them, so they stick from
// one new game to the next (RoomLook in room.go). Kept per device: 'wt_tv_look' on the TV, 'wt_ph_look' on a phone.
const LOOK_KEYS = ['theme', 'music', 'musicVol', 'station', 'botSpeed'];
export function loadLook(key) { try { return JSON.parse(localStorage.getItem(key) || '{}') || {}; } catch { return {}; } }
export const newRoomRequest = (key) => ({ method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(loadLook(key)) });
// Call with each room state. A setting is remembered when it changes within a room (from this screen or another one in
// the room), not when a different room is shown with its own settings.
export function lookTracker(key) {
  let code = null, last = null;
  return (st) => {
    const set = st && st.settings;
    if (!set) return;
    if (st.code !== code) { code = st.code; last = { ...set }; return; }
    const look = loadLook(key);
    let changed = false;
    for (const k of LOOK_KEYS) if (set[k] !== undefined && set[k] !== last[k]) { look[k] = set[k]; changed = true; }
    last = { ...set };
    if (changed) try { localStorage.setItem(key, JSON.stringify(look)); } catch {}
  };
}

export function toast(text, cls = '', ms = 2600) {
  let box = document.getElementById('toasts');
  if (!box) { box = el('div'); box.id = 'toasts'; document.body.append(box); }
  const t = el('div', 'toast ' + cls, text);
  box.append(t);
  while (box.children.length > 3) box.firstChild.remove();
  setTimeout(() => t.classList.add('out'), ms);
  setTimeout(() => t.remove(), ms + 400);
}

export function countUp(node, to, ms = 900) {
  const from = parseInt(node.textContent) || 0;
  if (from === to) { node.textContent = to; return; }
  const t0 = performance.now();
  const step = (t) => {
    const p = Math.min(1, (t - t0) / ms);
    node.textContent = Math.round(from + (to - from) * (1 - Math.pow(1 - p, 3)));
    if (p < 1) requestAnimationFrame(step);
  };
  requestAnimationFrame(step);
}

// ---- tiny synthesized sound effects (no audio files) ----
// Volume is a per-device setting: off / low / med / high, stored in localStorage (wt_sound). Everything goes through
// one master gain node so the level applies to all sounds (and the announcer reads it too).
export const SOUND_LEVELS = ['off', 'low', 'med', 'high'];
export const SOUND_NAMES = { off: 'Off', low: 'Low', med: 'Medium', high: 'High' };
const GAIN = { off: 0, low: 0.3, med: 0.6, high: 1 };
let actx = null, master = null;
export const sfx = {
  level: 'high', key: 'wt_sound',
  get enabled() { return this.level !== 'off'; },
  get gain() { return GAIN[this.level] ?? 1; },
  load(def = 'high', key = 'wt_sound') {
    this.key = key;
    const v = localStorage.getItem(key);
    this.level = v === 'on' ? 'high' : SOUND_LEVELS.includes(v) ? v : def; // 'on' = setting from older versions
    return this.level;
  },
  set(level) { this.level = level; localStorage.setItem(this.key, level); if (master) master.gain.value = this.gain; },
  cycle() { this.set(SOUND_LEVELS[(SOUND_LEVELS.indexOf(this.level) + 1) % SOUND_LEVELS.length]); return this.level; },
  ctx() {
    if (!actx) {
      try { actx = new (window.AudioContext || window.webkitAudioContext)(); } catch { return null; }
      master = actx.createGain(); master.gain.value = this.gain; master.connect(actx.destination);
    }
    if (actx.state === 'suspended') actx.resume().catch(() => {});
    return actx;
  },
  ready() { return actx && actx.state === 'running'; },
  // The master volume node, for other audio (the announcer's server voice) to play through.
  out() { return this.ctx() ? master : null; },
  tone(freq, dur = 0.12, { type = 'sine', vol = 0.18, at = 0, slide = 0 } = {}) {
    if (!this.enabled) return;
    const c = this.ctx(); if (!c) return;
    const t = c.currentTime + at, o = c.createOscillator(), g = c.createGain();
    o.type = type; o.frequency.setValueAtTime(freq, t);
    if (slide) o.frequency.exponentialRampToValueAtTime(freq * slide, t + dur);
    g.gain.setValueAtTime(0.0001, t); g.gain.exponentialRampToValueAtTime(vol, t + 0.01); g.gain.exponentialRampToValueAtTime(0.0001, t + dur);
    o.connect(g).connect(master); o.start(t); o.stop(t + dur + 0.02);
  },
  clack(at = 0) { // wooden tile click: short filtered noise burst
    if (!this.enabled) return;
    const c = this.ctx(); if (!c) return;
    const t = c.currentTime + at, len = Math.floor(c.sampleRate * 0.05), buf = c.createBuffer(1, len, c.sampleRate), d = buf.getChannelData(0);
    for (let i = 0; i < len; i++) d[i] = (Math.random() * 2 - 1) * Math.pow(1 - i / len, 4);
    const src = c.createBufferSource(), f = c.createBiquadFilter(), g = c.createGain();
    src.buffer = buf; f.type = 'bandpass'; f.frequency.value = 1800 + Math.random() * 600; f.Q.value = 1.2; g.gain.value = 0.7;
    src.connect(f).connect(g).connect(master); src.start(t);
  },
  play(n) { for (let i = 0; i < n; i++) this.clack(i * 0.11); },
  bingo() { [523, 659, 784, 1047, 1319].forEach((f, i) => this.tone(f, 0.25, { type: 'triangle', vol: 0.16, at: 0.5 + i * 0.09 })); },
  turn() { this.tone(880, 0.09, { vol: 0.12 }); this.tone(1175, 0.14, { vol: 0.12, at: 0.09 }); },
  bad() { this.tone(220, 0.22, { type: 'square', vol: 0.06, slide: 0.7 }); },
  pass() { this.tone(392, 0.15, { type: 'triangle', vol: 0.1, slide: 0.8 }); },
  over() { [784, 659, 523, 659, 784, 1047].forEach((f, i) => this.tone(f, 0.3, { type: 'triangle', vol: 0.14, at: i * 0.14 })); },
  tick() { this.tone(1400, 0.04, { type: 'square', vol: 0.04 }); },
  // clock alerts
  warn() { [0, 0.22].forEach((at) => { this.tone(988, 0.16, { type: 'triangle', vol: 0.16, at }); this.tone(1319, 0.2, { type: 'triangle', vol: 0.1, at: at + 0.08 }); }); },
  count(n) { this.tone(n <= 3 ? 1568 : 1175, 0.07, { type: 'square', vol: n <= 3 ? 0.07 : 0.045 }); },
  overtime() { [880, 698, 554].forEach((f, i) => this.tone(f, 0.28, { type: 'sawtooth', vol: 0.07, at: i * 0.2, slide: 0.97 })); },
  penalty() { this.tone(196, 0.3, { type: 'square', vol: 0.06, slide: 0.6 }); this.tone(147, 0.35, { type: 'triangle', vol: 0.14, at: 0.05, slide: 0.7 }); },
};

// Watches a game clock and reports thresholds as they are crossed *while watching*: no alerts on page load,
// reconnect or for time that passed while the tab was hidden. Call the returned function every ~250 ms.
// Alerts: '5min', '1min', 'count' (n = 10..1 seconds left), 'overtime', 'overmin' (n = minutes over), 'lastmin'
// (9 minutes over: one more minute and the game is lost on time).
export function clockAlerts(onAlert) {
  let last = null; // {key, ms}
  return (clock, recvAt, gameNo) => {
    if (!clock || clock.paused || clock.running < 0) { last = null; return; }
    const seat = clock.running, ms = clockNow(clock, recvAt, seat), key = `${gameNo}:${seat}`;
    const prev = last && last.key === key ? last.ms : null;
    last = { key, ms };
    if (prev === null || ms > prev || prev - ms > 4000) return;
    const crossed = (t) => prev > t && ms <= t;
    if (clock.initialMs > 10 * 60000 && crossed(5 * 60000)) onAlert(seat, '5min');
    if (clock.initialMs > 2 * 60000 && crossed(60000)) onAlert(seat, '1min');
    for (let n = 10; n >= 1; n--) if (crossed(n * 1000)) onAlert(seat, 'count', n);
    if (crossed(0)) onAlert(seat, 'overtime');
    for (let m = 1; m <= 9; m++) if (crossed(-m * 60000)) onAlert(seat, m === 9 ? 'lastmin' : 'overmin', m);
  };
}

// ---- keep the screen on (Screen Wake Lock API) ----
// keepAwake(true) holds a wake lock while the page is visible; the browser drops it when the page is hidden, so it
// is taken again on return, and retried on the next tap if the browser refused it. Unsupported browsers: no-op.
let wakeWanted = false, wakeLock = null, wakePending = false;
export function keepAwake(on) {
  wakeWanted = on;
  if (!('wakeLock' in navigator)) return;
  if (!on) { if (wakeLock) wakeLock.release().catch(() => {}); wakeLock = null; return; }
  if (wakeLock || wakePending || document.hidden) return;
  wakePending = true;
  navigator.wakeLock.request('screen').then((l) => {
    if (!wakeWanted) { l.release().catch(() => {}); return; }
    wakeLock = l;
    l.addEventListener('release', () => { if (wakeLock === l) wakeLock = null; });
  }).catch(() => {}).finally(() => { wakePending = false; });
}
document.addEventListener('visibilitychange', () => { if (!document.hidden && wakeWanted) keepAwake(true); });
document.addEventListener('pointerdown', () => { if (wakeWanted && !wakeLock) keepAwake(true); });
