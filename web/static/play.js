import { tally, paintStep, bestDiffers, stepHTML, progressText, timelineHTML, VERDICTS } from './review.js';
import { buildBoard, paintBoard, lastPlaySquares, tileEl, el, esc, connect, connBadge, lookTracker, toast, describeMove, applyTheme, paintTimer, sfx, THEME_NAMES, clockAlerts, SOUND_LEVELS, SOUND_NAMES, keepAwake, avatarInner, wgTag, flagOf, wooglesProfileURL, BOT_SPEEDS, BOT_SPEED_NAMES, BOT_SPEED_HELP, nextBotSpeed } from './common.js';
import { appConfig, makeAnnouncer, announcerReady, definitionSpeech, speechMemory, describeForSpeech, gameOverSpeech, clockSpeech, holdBot, ANN_MODES, ANN_MODE_NAMES, SPELL_MODES, SPELL_NAMES, RATES, RATE_NAMES } from './announcer.js';
sfx.load('high', 'wt_ph_sound');
// A seated phone can use the server voice with its seat token (spectators use the phone's own speech).
const ann = makeAnnouncer('wt_ph_', 'off', () => { const t = localStorage.getItem(tokKey); return t && s && s.you >= 0 ? { code, token: t } : null; });
let speechCtx = {};
// While a TV in this game is announcing, the phone leaves the talking to it, unless "Announce on this phone too" is on.
const withTV = () => localStorage.getItem('wt_ph_withtv') === '1';
const tvTalks = () => !!(s && s.tvVoice) && !withTV();
import { confetti } from './confetti.js';
import { castAvailable, castRoom, castSession, NS } from './cast.js';
import { musicReady, musicStations, musicSettings, MUSIC_MODES, MUSIC_MODE_NAMES, MUSIC_VOLS, MUSIC_VOL_NAMES } from './music.js';
musicReady.then(() => { if (s) render(s); });

const $ = (s) => document.querySelector(s);
const code = location.pathname.split('/').pop().toUpperCase();
const tokKey = 'wt_tok_' + code, keyKey = 'wt_key_' + code;
// The join key arrives in the URL fragment (never sent to the server in HTTP requests or logs). Keep it, then hide it.
const frag = new URLSearchParams(location.hash.slice(1));
if (frag.get('t')) localStorage.setItem(tokKey, frag.get('t')); // seat token (e.g. links printed by -demo)
if (frag.get('k')) { localStorage.setItem(keyKey, frag.get('k')); }
if (frag.get('k') || frag.get('t')) history.replaceState(null, '', location.pathname);
let recvAt = 0;
if ('serviceWorker' in navigator) navigator.serviceWorker.register('/sw.js').catch(() => {});
let s = null;                 // latest server state
let cells = null, gameNo = -1, logLen = -1;
let rack = [];                // [{id, ch}] in display order; ch is 'A'..'Z' or '?'
let pending = new Map();      // "r,c" -> {id, l, blank}
let selected = null;          // rack tile id
let cursor = null;            // {r, c, vert}
let anchor = null;            // where (and which way) the first tile of this move went; Recall returns the cursor here
let swapMode = false, swapSet = new Set();
let nextId = 1, lastPreview = null, wasMyTurn = false;

document.querySelectorAll('.code').forEach((n) => (n.textContent = code));
$('#name').value = localStorage.getItem('wt_name') || '';
$('#name').addEventListener('input', () => localStorage.setItem('wt_name', $('#name').value));

let ws = { send() {}, params: {} };
const conn = connBadge($('#conn'));
if (!localStorage.getItem(keyKey) && !localStorage.getItem(tokKey)) {
  show('noauth'); $('#noauthLink').href = '/?code=' + encodeURIComponent(code);
} else {
  ws = connect({ room: code, role: 'player', key: localStorage.getItem(keyKey) || '', token: localStorage.getItem(tokKey) || '' }, onMsg, (ok, fails) => {
    // Four failed tries with nothing shown yet means this phone isn't let in, unless the server is just starting up
    // or not answering (a restart), when the badge says so and the socket keeps trying.
    conn(ok).then((st) => {
      if (!ok && fails >= 4 && !s && st.ready) { $('#conn').classList.add('hidden'); show('noauth'); $('#noauthLink').href = '/?code=' + encodeURIComponent(code); }
    });
  });
}

function onMsg(m) {
  if (m.t === 'state') render(m);
  else if (m.t === 'joined') { localStorage.setItem(tokKey, m.token); ws.params.token = m.token; }
  else if (m.t === 'error') { toast(m.msg, 'bad'); navigator.vibrate?.(80); }
  else if (m.t === 'preview') showPreview(m.preview);
  else if (m.t === 'notice') toast(m.msg, 'good');
  else if (m.t === 'define') onDefinition(m);
  else if (m.t === 'event' && s) {
    const nm = s.seats?.[m.seat]?.name || 'The TV';
    if (m.kind === 'pause' && m.seat !== s.you) toast(`${nm} paused the clock`);
    if (m.kind === 'resume' && m.seat !== s.you) toast(`${nm} resumed the clock`, 'good');
    if (m.kind === 'resign' && m.seat !== s.you) toast(`${nm} resigned`);
  }
}

const myTurn = () => s && s.phase === 'playing' && s.you >= 0 && s.turn === s.you;
const names = () => s.seats.map((x, i) => x.name || `Player ${i + 1}`);

function show(id) { for (const x of ['lobby', 'game', 'noauth']) $('#' + x).classList.toggle('hidden', x !== id); }

let overDismissed = -1, wantSeat = false;
const watching = () => s && s.you < 0;
// Tiles can be placed (and previewed) by a seated player during the game, on their turn or while waiting to plan the
// next move. Only Play / Pass / Swap need it to be your turn.
const canPlace = () => !!s && s.phase === 'playing' && s.you >= 0;
const meSeat = () => (s.you >= 0 ? s.you : 0);
const trackLook = lookTracker('wt_ph_look');
function render(st) {
  trackLook(st);
  queueMicrotask(paintTvNote);
  const prev = s; s = st; recvAt = performance.now();
  countLocalGame(s);
  applyTheme(s.settings.theme);
  renderReview();
  const watch = s.you < 0 && s.phase !== 'lobby' && !wantSeat;
  document.body.classList.toggle('watching', watch);
  if (s.you >= 0) wantSeat = false;
  if (!watch && (s.you < 0 || s.phase === 'lobby')) { if (scoreOpen) toggleScorecard(false); renderLobby(); show('lobby'); $('#over').classList.add('hidden'); if (s.phase === 'lobby') { gameNo = -1; } return; }
  if (s.phase === 'over') renderOver(prev); else $('#over').classList.add('hidden');
  keepAwake(s.phase !== 'over'); // no dimming or screen-off mid-game; normal again once it's over
  // game board (also kept updated beneath the over screen)
  if (!cells || s.gameNo !== gameNo) {
    cells = buildBoard($('#board'), s.bonuses);
    gameNo = s.gameNo; logLen = -1; pending.clear(); rack = []; cursor = null; anchor = null;
    cells.flat().forEach((c) => c.addEventListener('click', () => onCellTap(+c.dataset.r, +c.dataset.c)));
  }
  const newLog = (s.log || []).length;
  if (newLog !== logLen) {
    // A new move: clear tentative tiles if *we* moved (or on first load). If the opponent moved, keep the plan the
    // waiting player was making; tiles on squares that just got filled are dropped below, and it's re-scored.
    const theirs = logLen >= 0 && newLog > logLen && (s.log || []).slice(logLen).every((m) => m.player !== s.you);
    if (!theirs) { pending.clear(); cursor = null; anchor = null; }
    else if (cursor && s.board[cursor.r][cursor.c] !== '.') cursor = null;
    selected = null; swapMode = false; swapSet.clear(); lastPreview = null; logLen = newLog;
    if (theirs && pending.size) setTimeout(sendPreview, 50);
    else if (!pending.size) showPreview(null); // don't leave the last move's points showing
  }
  // drop pending tiles on squares that became occupied
  for (const [k] of pending) { const [r, c] = k.split(',').map(Number); if (s.board[r][c] !== '.') pending.delete(k); }
  reconcileRack(s.rack || '');
  paintBoard(cells, s.board, { last: new Set(lastPlaySquares(s.log)) });
  renderHeader();
  renderScorecard();
  renderRack();
  renderPending();
  $('#backBtn').disabled = $('#recallBtn').disabled = !pending.size;
  show('game');
  if (s.you >= 0 && !localStorage.getItem('wt_tip_rack')) { localStorage.setItem('wt_tip_rack', '1'); setTimeout(() => toast('Tip: drag tiles along your rack to rearrange them'), 1200); }
  const mine = myTurn();
  if (prev && prev.gameNo === s.gameNo && prev.log && s.log.length > prev.log.length) {
    const b = s.log.slice(prev.log.length).find((m) => m.type === 'play' && m.bingo);
    if (b) celebrateBingo(b, names()[b.player], b.player === s.you);
    if (ann.on('moves') && !tvTalks()) {
      const lines = describeForSpeech(s.log.slice(prev.log.length), s, names(), ann, speechCtx);
      ann.later(() => lines.forEach((l) => ann.say(l)), b ? 1300 : 400);
      if (lines.length && s.phase === 'playing') holdBot((m) => ws.send(m), ann, s);
    }
  }
  if (!prev || prev.gameNo !== s.gameNo || !prev.log) speechCtx = speechMemory(s);
  if (mine && !wasMyTurn && prev) { navigator.vibrate?.([60, 60, 60]); sfx.turn(); }
  wasMyTurn = mine;
}

const TIME_LABEL = (m) => !m ? 'Off' : m < 60 ? `${m}m` : m % 60 ? `${Math.floor(m / 60)}h${m % 60}` : `${m / 60}h`;
function renderLobby() {
  const seated = s.you >= 0;
  $('#seatedBox').classList.toggle('hidden', !seated);
  $('#tvBox').classList.toggle('hidden', !seated);
  $('#leaveBtn').classList.toggle('hidden', !seated);
  $('#joinBox').classList.toggle('hidden', seated);
  localStorage.setItem('wt_last', JSON.stringify({ code, at: Date.now() }));
  if (!seated) {
    $('#watchBtn').classList.toggle('hidden', s.phase === 'lobby');
    const box = $('#seatBtns'); box.innerHTML = '';
    s.seats.forEach((seat, i) => {
      const b = el('button', 'seatBtn' + (seat.taken ? '' : ' open'));
      const av = `<span class="avatar p${i}">${seat.taken ? avatarInner(seat, seat.name) : i + 1}</span>`;
      if (!seat.taken) b.innerHTML = `${av}<span>Join as Player ${i + 1}<small>Seat open</small></span>`;
      else if (!seat.connected) b.innerHTML = `${av}<span>Take over ${esc(seat.name)}'s seat<small>Their phone disconnected</small></span>`;
      else { b.innerHTML = `${av}<span>${esc(seat.name)} ${wgTag(seat.wg)}<small>${seat.bot ? 'Computer' : 'Playing'}</small></span>`; b.disabled = true; }
      b.onclick = () => { sfx.ctx(); ws.send({ t: 'join', seat: i, name: $('#name').value.trim() || (seat.taken ? seat.name : ''), woogles: wgLink()?.token || '' }); };
      box.append(b);
    });
    return;
  }
  const me = s.seats[s.you], other = s.seats[1 - s.you];
  const av = (seat, i) => `<span class="avatar p${i}">${avatarInner(seat, seat.name)}</span>`;
  $('#matchup').innerHTML = `<div class="m">${av(me, s.you)}<span>${esc(me.name)} (you)${me.wg ? `<br>${wgTag(me.wg, { kind: true })}` : ''}</span></div><span class="vs">VS</span>` +
    (other.taken ? `<div class="m">${av(other, 1 - s.you)}<span>${esc(other.name)}${other.wg ? `<br>${wgTag(other.wg, { kind: true })}` : ''}</span></div>` : `<div class="m"><span class="avatar" style="background:var(--line)">?</span><span class="muted">Waiting…</span></div>`);
  const st = s.settings;
  seg($('#lexSeg'), s.lexicons.map((l) => [l, l]), st.lexicon, (v) => ws.send({ t: 'settings', lexicon: v }));
  $('#lexHelp').textContent = st.lexicon === 'CSW24' ? 'Collins Scrabble Words — international' : 'NASPA Word List — North America';
  seg($('#timeSeg'), s.timeOptions.map((t) => [t, TIME_LABEL(t)]), st.timeMin, (v) => ws.send({ t: 'settings', timeMin: +v }));
  $('#timeHelp').textContent = st.timeMin ? `${st.timeMin} minutes each. Overtime costs 10 points per minute; more than 10 minutes over loses.` : 'No clock — take as long as you like.';
  renderThemes($('#themeRow'));
  const hasMusic = musicStations().length > 0;
  $('#musicField').classList.toggle('hidden', !hasMusic);
  if (hasMusic) { const ms = musicSettings(st); $('#musicBtn').textContent = `🎵 ${MUSIC_MODE_NAMES[ms.mode]}${ms.mode !== 'off' ? ' · ' + musicStations()[ms.station].name : ''}`; }
  const showBots = !other.taken || other.bot;
  $('#botField').classList.toggle('hidden', !showBots);
  if (showBots) {
    seg($('#botSeg'), s.bots.map((b) => [b.id, b.name.replace('Bot', '')]), st.bot, (v) => ws.send({ t: 'settings', bot: v }));
    const lv = s.bots.find((b) => b.id === st.bot);
    $('#botHelp').textContent = lv ? `${lv.name}: ${lv.desc}` : '';
  }
  $('#botSpeedField').classList.toggle('hidden', !other.bot);
  if (other.bot) {
    const sp = st.botSpeed || 'normal';
    seg($('#botSpeedSeg'), BOT_SPEEDS.map((v) => [v, BOT_SPEED_NAMES[v]]), sp, (v) => ws.send({ t: 'settings', botSpeed: v }));
    $('#botSpeedHelp').textContent = BOT_SPEED_HELP[sp] + ' It also waits for the announcer.';
  }
  renderTV();
  $('#startBtn').disabled = !other.taken;
  $('#startBtn').textContent = other.taken ? 'Start game' : 'Waiting for an opponent…';
  $('#botBtn').textContent = other.bot ? 'Remove computer' : '🤖 Play vs computer';
  $('#botBtn').classList.toggle('hidden', other.taken && !other.bot);
}
function seg(box, opts, cur, onPick) {
  const key = opts.map((o) => o[0]).join('|');
  if (box.dataset.k !== key) {
    box.dataset.k = key; box.innerHTML = '';
    for (const [v, label] of opts) { const b = el('button', '', label); b.dataset.v = v; b.onclick = () => onPick(v); box.append(b); }
  }
  [...box.children].forEach((b) => b.classList.toggle('on', b.dataset.v === String(cur)));
}
const SW = (t) => { const d = document.createElement('div'); d.dataset.theme = t; document.body.append(d); const cs = getComputedStyle(d);
  const v = ['--b-empty', '--b-tw', '--b-dl', '--t-bg'].map((k) => cs.getPropertyValue(k)); d.remove(); return v; };
function renderThemes(box) {
  if (box.children.length !== s.themes.length) {
    box.innerHTML = '';
    for (const t of s.themes) {
      const b = el('button'); b.dataset.t = t;
      b.innerHTML = `<span class="swatch">${SW(t).map((c) => `<i style="background:${c}"></i>`).join('')}</span>${THEME_NAMES[t] || t}`;
      b.onclick = () => { applyTheme(t); ws.send({ t: 'settings', theme: t }); };
      box.append(b);
    }
  }
  [...box.children].forEach((b) => b.classList.toggle('on', b.dataset.t === s.settings.theme));
}
// ---- casting (Chrome on Android -> Chromecast / Google TV) ----
const tvKey = localStorage.getItem('wt_tvkey_' + code);
let canCast = false;
if (tvKey) castAvailable().then((ok) => {
  canCast = ok; $('#castBtn').classList.toggle('hidden', !ok);
  if (ok && castSession()) castSession().sendMessage(NS, { t: 'room', code, tvKey }).catch(() => {});
});
async function doCast() {
  try { toast(`Casting to ${await castRoom(code, tvKey)}`, 'good'); } catch (e) { toast(e?.message || 'Casting was cancelled', 'bad'); }
}
$('#castBtn').onclick = doCast;

// ---- TV linking (phone-first games) & invites ----
function renderTV() {
  const on = s.tvs > 0;
  $('#tvState').innerHTML = on ? '<span class="dot on"></span> <b>On the TV</b> — the board is showing' : '<b>📺 Show this game on a TV</b>';
  $('#linkForm').classList.toggle('hidden', on);
  $('#linkHelp').classList.toggle('hidden', on);
}
$('#tvCode').addEventListener('input', (e) => { e.target.value = e.target.value.toUpperCase().replace(/[^A-Z]/g, ''); });
$('#linkForm').addEventListener('submit', (e) => {
  e.preventDefault();
  const c = $('#tvCode').value.trim();
  if (c.length !== 6) { toast('Type the 6-letter code from the TV screen', 'bad'); return; }
  ws.send({ t: 'linktv', code: c });
});
$('#inviteBtn').onclick = () => {
  const url = s.joinUrl;
  openModal(`<h3>Invite the other player</h3><p class="muted" style="margin:0">Have them scan this with their phone camera</p>
    <img class="inviteQR" src="/qr?d=${encodeURIComponent(url)}" alt="QR code">
    <p class="muted" style="margin:0">or go to <b>${esc(location.host)}</b> and enter <b class="code">${esc(code)}</b></p>
    ${navigator.share ? '<button class="btn primary" id="shareBtn">Share link…</button>' : '<button class="btn primary" id="copyBtn">Copy link</button>'}`);
  $('#shareBtn')?.addEventListener('click', () => navigator.share({ title: 'Woogles-TV', text: 'Join my Woogles-TV game', url }).catch(() => {}));
  $('#copyBtn')?.addEventListener('click', () => navigator.clipboard?.writeText(url).then(() => toast('Link copied', 'good')));
};
$('#seatChip').onclick = () => { wantSeat = true; render(s); };
$('#watchBtn').onclick = () => { wantSeat = false; render(s); };
$('#botBtn').onclick = () => ws.send({ t: s.seats[1 - s.you].bot ? 'removebot' : 'addbot' });
$('#startBtn').onclick = () => { sfx.ctx(); ws.send({ t: 'start' }); };
$('#leaveBtn').onclick = () => { ws.send({ t: 'leave' }); localStorage.removeItem(tokKey); ws.params.token = ''; };

function renderHeader() {
  const n = names(), me = meSeat(), op = 1 - me, W = watching();
  // you are always on the left (spectators: player 1 on the left)
  [[me, '#pc0'], [op, '#pc1']].forEach(([seat, id]) => {
    const card = $(id), x = s.seats[seat];
    card.className = `pc p${seat}` + (s.phase === 'playing' && s.turn === seat ? ' turn' : '');
    const av = avatarInner(x, n[seat]);
    if (card.dataset.av !== av) { card.dataset.av = av; card.querySelector('.avatar').innerHTML = av; }
    card.querySelector('.n').textContent = seat === me && !W ? 'You' : n[seat];
    card.querySelector('.v').textContent = x.score;
  });
  tickClocks();
  $('#seatChip').classList.toggle('hidden', !(W && s.phase === 'playing' && s.seats.some((x) => !x.connected)));
  const tm = $('#turnMsg');
  const paused = s.clock?.paused;
  tm.textContent = (W ? '👀 ' : '') + (s.phase !== 'playing' ? 'Game over' : paused ? '⏸ Clock paused' : myTurn() ? 'Your turn' : `${n[W ? s.turn : op]}'s turn…`);
  tm.classList.toggle('mine', myTurn());
  const last = (s.log || []).filter((m) => ['play', 'pass', 'exchange'].includes(m.type)).at(-1);
  const d = last && describeMove(last, n);
  $('#bagMsg').textContent = (d ? `${last.player === me && !W ? 'You' : n[last.player]}: ${d.text}${d.score ? ' ' + d.score : ''} · ` : '') + `${s.bag} in bag`;
  for (const id of ['#playBtn', '#passBtn', '#swapBtn']) $(id).disabled = !myTurn() || paused;
  $('#swapBtn').disabled = !myTurn() || paused || s.bag < 7;
}
function tickClocks() {
  if (!s || !s.seats || s.phase === 'lobby') return;
  paintTimer($('#pc0 .timer'), s.clock, recvAt, meSeat());
  paintTimer($('#pc1 .timer'), s.clock, recvAt, 1 - meSeat());
}
const alertsTick = clockAlerts((seat, kind, n) => {
  if (watching() || seat !== s.you) return; // phones only warn about their own clock
  if (kind === 'count') { sfx.count(n); if (n <= 3) navigator.vibrate?.(30); return; }
  if (kind === '5min' || kind === '1min') { sfx.warn(); navigator.vibrate?.([80, 60, 80]); }
  else if (kind === 'overtime' || kind === 'lastmin') { sfx.overtime(); navigator.vibrate?.([200, 80, 200]); }
  else if (kind === 'overmin') { sfx.penalty(); navigator.vibrate?.(150); }
  const msg = { '5min': '5 minutes left', '1min': '1 minute left', overtime: 'Overtime: −10 points per minute or part of one', overmin: `Overtime minute ${n + 1}: −${10 * (n + 1)}`, lastmin: '1 minute until you lose on time!' }[kind];
  if (msg) toast(msg, kind === '5min' || kind === '1min' ? '' : 'bad');
  if (ann.on('all') && !tvTalks()) ann.later(() => ann.say(clockSpeech(kind, n, '', true)), 500);
});
setInterval(() => { tickClocks(); if (s && s.phase === 'playing') alertsTick(s.clock, recvAt, s.gameNo); }, 250);

function reconcileRack(str) {
  const want = [...str];
  const keep = [];
  const pool = [...want];
  for (const t of rack) { const i = pool.indexOf(t.ch); if (i >= 0) { keep.push(t); pool.splice(i, 1); } }
  for (const ch of pool) keep.push({ id: nextId++, ch });
  rack = keep;
  const ids = new Set(rack.map((t) => t.id));
  for (const [k, p] of pending) if (!ids.has(p.id)) pending.delete(k);
}

function usedIds() { return new Set([...pending.values()].map((p) => p.id)); }

function renderRack() {
  const box = $('#rack'); box.innerHTML = '';
  const used = usedIds();
  for (let i = 0; i < 7; i++) {
    const slot = el('div', 'rslot'); slot.dataset.idx = i;
    const t = rack[i];
    if (t) {
      const tile = tileEl(t.ch); slot.append(tile); slot.dataset.id = t.id;
      if (used.has(t.id)) slot.classList.add('used');
      if (selected === t.id) slot.classList.add('sel');
      if (swapSet.has(t.id)) slot.classList.add('swap');
      attachDrag(tile, { from: 'rack', id: t.id });
    }
    box.append(slot);
  }
  $('#swapGo').textContent = `Swap ${swapSet.size}`;
}

function renderPending() {
  document.querySelectorAll('#board .tile.pending, #board .cursor').forEach((n) => n.remove());
  for (const [k, p] of pending) {
    const [r, c] = k.split(',').map(Number);
    const t = tileEl(p.l, { blank: p.blank, cls: 'pending' });
    attachDrag(t, { from: 'board', key: k });
    cells[r][c].append(t);
  }
  if (cursor && canPlace()) {
    const cur = el('div', 'cursor', cursor.vert ? '↓' : '→');
    cells[cursor.r][cursor.c].append(cur);
  }
}

function onTilesChanged() {
  renderRack(); renderPending();
  $('#backBtn').disabled = $('#recallBtn').disabled = !pending.size;
  clearTimeout(onTilesChanged.t);
  onTilesChanged.t = setTimeout(sendPreview, 120);
}
function tilesPayload() { return [...pending].map(([k, p]) => { const [r, c] = k.split(',').map(Number); return { r, c, l: p.l, blank: p.blank }; }); }
function sendPreview() { if (canPlace() && pending.size) ws.send({ t: 'preview', tiles: tilesPayload() }); else showPreview(null); }
function showPreview(p) {
  const n = $('#preview');
  if (!p || !p.tiles || !p.tiles.length || !pending.size) { n.textContent = myTurn() ? 'Tap a square, then tiles' : canPlace() ? 'Plan ahead: tap a square, then tiles' : 'Drag tiles to rearrange'; n.className = 'err'; return; }
  if (p.score != null) { n.innerHTML = `<b>${p.score}</b> points`; n.className = 'score'; }
  else {
    // "Must border a tile" / "must cover the center star" is normal while a word is still being laid out away from
    // the board, so it only shows once every rack tile is down (Play still explains it).
    const notYet = /border|connect|center star/i.test(p.err || '') && pending.size < rack.length;
    n.textContent = notYet ? '' : p.err || ''; n.className = 'err';
  }
}

async function place(r, c, id) {
  const t = rack.find((x) => x.id === id);
  if (!t || s.board[r][c] !== '.' || pending.has(r + ',' + c)) return false;
  let l = t.ch, blank = false;
  if (t.ch === '?') { l = await pickLetter(); if (!l) return false; blank = true; }
  if (!pending.size) anchor = { r, c, vert: cursor?.vert ?? false };
  pending.set(r + ',' + c, { id, l, blank });
  return true;
}

function advanceCursor() {
  if (!cursor) return;
  let { r, c } = cursor;
  do { if (cursor.vert) r++; else c++; } while (r < 15 && c < 15 && (s.board[r][c] !== '.' || pending.has(r + ',' + c)));
  cursor = r < 15 && c < 15 ? { r, c, vert: cursor.vert } : null;
}

async function onCellTap(r, c) {
  if (!canPlace() || swapMode || dragJustEnded) return;
  const k = r + ',' + c;
  if (pending.has(k)) { pending.delete(k); cursor = { r, c, vert: cursor?.vert ?? false }; onTilesChanged(); return; }
  if (s.board[r][c] !== '.') return;
  if (selected != null) {
    if (await place(r, c, selected)) { selected = null; cursor = { r, c, vert: cursor?.vert ?? false }; advanceCursor(); onTilesChanged(); }
    return;
  }
  if (cursor && cursor.r === r && cursor.c === c) cursor.vert = !cursor.vert;
  else cursor = { r, c, vert: cursor?.vert ?? false };
  renderPending();
}

async function onRackTap(id) {
  if (swapMode) { swapSet.has(id) ? swapSet.delete(id) : swapSet.add(id); renderRack(); return; }
  if (usedIds().has(id)) return;
  if (cursor && canPlace()) {
    if (await place(cursor.r, cursor.c, id)) { advanceCursor(); onTilesChanged(); }
    return;
  }
  if (selected === id) selected = null;
  else if (selected != null) { swapRack(selected, id); selected = null; }
  else selected = id;
  renderRack();
}
function swapRack(a, b) {
  const i = rack.findIndex((t) => t.id === a), j = rack.findIndex((t) => t.id === b);
  if (i >= 0 && j >= 0) [rack[i], rack[j]] = [rack[j], rack[i]];
}

// ---- rearranging the rack: drag a tile along the rack, the others slide aside ----
function overRack(x, y) {
  const b = $('#rack').getBoundingClientRect();
  return y > b.top - 24 && y < b.bottom + 40 && x > b.left - 20 && x < b.right + 20;
}
// Which rack slot the finger is over. Uses each slot's *resting* position (offsetLeft ignores the preview's
// translateX), otherwise sliding tiles move the targets under the finger and the preview flickers back and forth.
// A little hysteresis keeps the current target until the finger is clearly past the midpoint of a neighbour.
function rackIndexAt(x, prev) {
  const rackEl = $('#rack'), slots = [...rackEl.querySelectorAll('.rslot')];
  if (!slots.length) return 0;
  const cs = getComputedStyle(rackEl), base = rackEl.getBoundingClientRect().left + rackEl.clientLeft + parseFloat(cs.paddingLeft) - slots[0].offsetLeft;
  const centers = slots.map((sl) => base + sl.offsetLeft + sl.offsetWidth / 2);
  let best = 0, bd = Infinity;
  centers.forEach((c, i) => { const d = Math.abs(x - c); if (d < bd) { bd = d; best = i; } });
  if (prev != null && prev !== best && prev < centers.length) {
    const w = centers.length > 1 ? centers[1] - centers[0] : 50;
    if (Math.abs(x - centers[prev]) < w * 0.5 + w * 0.18) best = prev;
  }
  return Math.min(best, Math.max(0, rack.length - 1));
}
function previewRackOrder(d) {
  const slots = [...document.querySelectorAll('#rack .rslot')];
  const id = d.src.from === 'rack' ? d.src.id : pending.get(d.src.key)?.id;
  const si = rack.findIndex((t) => t.id === id), ti = d.rackIdx;
  if (ti == null || si < 0 || slots.length < 2) { clearRackPreview(); return; }
  const w = slots[1].offsetLeft - slots[0].offsetLeft; // resting spacing (ignores in-flight transforms)
  slots.forEach((sl, i) => {
    let dx = 0;
    if (i === si) dx = (ti - si) * w;
    else if (si < ti && i > si && i <= ti) dx = -w;
    else if (ti < si && i >= ti && i < si) dx = w;
    const tf = dx ? `translateX(${dx}px)` : '';
    if (sl.style.transform !== tf) sl.style.transform = tf; // don't restart the slide animation needlessly
    sl.classList.toggle('gap', i === si);
  });
}
function clearRackPreview() {
  document.querySelectorAll('#rack .rslot').forEach((sl) => { sl.style.transform = ''; sl.classList.remove('gap'); });
}
function moveInRack(id, to) {
  const i = rack.findIndex((t) => t.id === id);
  if (i < 0 || to == null || i === to) return;
  const [t] = rack.splice(i, 1);
  rack.splice(to, 0, t);
}

// ---- drag & drop (pointer events) ----
let drag = null, dragJustEnded = false;
function attachDrag(tile, src) {
  tile.addEventListener('pointerdown', (e) => {
    e.preventDefault();
    drag = { src, x0: e.clientX, y0: e.clientY, moved: false, ghost: null, tile };
    tile.setPointerCapture(e.pointerId);
  });
  tile.addEventListener('pointermove', (e) => {
    if (!drag || drag.tile !== tile) return;
    if (!drag.moved && Math.hypot(e.clientX - drag.x0, e.clientY - drag.y0) < 8) return;
    if (!drag.moved) {
      drag.moved = true;
      drag.ghost = el('div', 'dragging'); drag.ghost.append(tile.cloneNode(true)); document.body.append(drag.ghost);
      tile.style.opacity = '.3';
    }
    drag.ghost.style.left = e.clientX + 'px'; drag.ghost.style.top = e.clientY + 'px';
    document.querySelectorAll('.drop-target').forEach((n) => n.classList.remove('drop-target'));
    drag.rackIdx = overRack(e.clientX, e.clientY) ? rackIndexAt(e.clientX, drag.rackIdx) : null;
    previewRackOrder(drag);
    const cell = drag.rackIdx == null && cellAt(e.clientX, e.clientY - 40);
    if (cell) cell.classList.add('drop-target');
  });
  const end = async (e) => {
    if (!drag || drag.tile !== tile) return;
    const d = drag; drag = null;
    document.querySelectorAll('.drop-target').forEach((n) => n.classList.remove('drop-target'));
    d.ghost?.remove(); tile.style.opacity = '';
    if (!d.moved) { // tap
      if (d.src.from === 'rack') onRackTap(d.src.id);
      else { const [r, c] = d.src.key.split(',').map(Number); onCellTap(r, c); }
      return;
    }
    dragJustEnded = true; setTimeout(() => (dragJustEnded = false), 50);
    clearRackPreview();
    if (e.type === 'pointercancel') return;
    if (d.rackIdx != null) { // dropped on the rack: move the tile to that spot (back from the board too)
      const id = d.src.from === 'rack' ? d.src.id : pending.get(d.src.key)?.id;
      if (d.src.from === 'board') pending.delete(d.src.key);
      moveInRack(id, d.rackIdx); selected = null; onTilesChanged(); return;
    }
    const cell = cellAt(e.clientX, e.clientY - 40);
    const slot = document.elementsFromPoint(e.clientX, e.clientY).find((n) => n.classList?.contains('rslot'));
    const id = d.src.from === 'rack' ? d.src.id : pending.get(d.src.key)?.id;
    if (cell && canPlace() && !swapMode) {
      const r = +cell.dataset.r, c = +cell.dataset.c;
      if (s.board[r][c] === '.' && !pending.has(r + ',' + c)) {
        if (d.src.from === 'board') { const p = pending.get(d.src.key); pending.delete(d.src.key); pending.set(r + ',' + c, p); }
        else await place(r, c, id);
        selected = null; onTilesChanged(); return;
      }
    }
    if (d.src.from === 'board') pending.delete(d.src.key);
    if (slot && slot.dataset.id && +slot.dataset.id !== id) swapRack(id, +slot.dataset.id);
    onTilesChanged();
  };
  tile.addEventListener('pointerup', end);
  tile.addEventListener('pointercancel', end);
}
function cellAt(x, y) {
  return document.elementsFromPoint(x, y).find((n) => n.classList?.contains('cell') && n.closest('#board'));
}

// ---- actions ----
$('#shuffleBtn').onclick = () => {
  for (let i = rack.length - 1; i > 0; i--) { const j = Math.floor(Math.random() * (i + 1)); [rack[i], rack[j]] = [rack[j], rack[i]]; }
  renderRack();
};
$('#recallBtn').onclick = () => {
  if (pending.size && anchor) cursor = { ...anchor };
  pending.clear(); selected = null; anchor = null; onTilesChanged();
};
// Backspace: take back the last tile placed; the cursor steps back onto its square (same direction).
function backspace() {
  if (!canPlace() || swapMode || !pending.size) return;
  const k = [...pending.keys()].at(-1);
  pending.delete(k);
  const [r, c] = k.split(',').map(Number);
  cursor = { r, c, vert: cursor?.vert ?? anchor?.vert ?? false };
  if (!pending.size) anchor = null;
  selected = null; onTilesChanged();
}
$('#backBtn').onclick = backspace;
document.addEventListener('keydown', (e) => {
  if (e.key === 'Backspace' && !e.target.closest?.('input, textarea')) { e.preventDefault(); backspace(); }
});
$('#playBtn').onclick = () => {
  if (!pending.size) { toast('Place some tiles first', 'bad'); return; }
  ws.send({ t: 'play', tiles: tilesPayload() });
};
$('#passBtn').onclick = () => { if (confirm('Pass your turn?')) ws.send({ t: 'pass' }); };
document.addEventListener('pointerdown', () => sfx.ctx(), { once: true });
$('#swapBtn').onclick = () => { pending.clear(); swapMode = true; swapSet.clear(); selected = null; $('#actions').classList.add('hidden'); $('#swapBar').classList.remove('hidden'); onTilesChanged(); };
const endSwap = () => { swapMode = false; swapSet.clear(); $('#actions').classList.remove('hidden'); $('#swapBar').classList.add('hidden'); renderRack(); };
$('#swapCancel').onclick = endSwap;
$('#swapGo').onclick = () => {
  if (!swapSet.size) return;
  const letters = rack.filter((t) => swapSet.has(t.id)).map((t) => t.ch).join('');
  ws.send({ t: 'exchange', letters }); endSwap();
};
$('#zoomBtn').onclick = () => document.body.classList.toggle('zoomed', $('#boardScroll').classList.toggle('zoom'));
// ---- modal / blank picker ----
let modalResolve = null, modalArmed = false;
function openModal(html) { $('#mbody').innerHTML = html; $('#modal').classList.remove('hidden'); modalArmed = false; }
// A tap that opens the sheet (e.g. a blank tile on the rack, handled on finger-up) is followed by the browser's own
// click at the same spot, which would land on whatever button the sheet now shows there and pick it (a blank
// played as "Z" without asking). So the sheet ignores clicks until a press has started inside it. Keyboard clicks
// (detail 0) have no press and always count.
$('#modal').addEventListener('pointerdown', () => { modalArmed = true; }, true);
$('#modal').addEventListener('click', (e) => { if (!modalArmed && e.detail !== 0) { e.stopPropagation(); e.preventDefault(); } }, true);
function closeModal(v) { $('#modal').classList.add('hidden'); modalResolve?.(v); modalResolve = null; }
$('#mclose').onclick = () => closeModal(null);
function pickLetter() {
  openModal(`<h3>Blank tile — pick a letter</h3><div class="letters">${'ABCDEFGHIJKLMNOPQRSTUVWXYZ'.split('').map((l) => `<button data-l="${l}">${l}</button>`).join('')}</div>`);
  $('#mbody').querySelectorAll('button').forEach((b) => (b.onclick = () => closeModal(b.dataset.l)));
  return new Promise((res) => (modalResolve = res));
}

// ---- game over ----
function renderOver(prev) {
  if (overDismissed === s.gameNo || !$('#review').classList.contains('hidden')) { $('#over').classList.add('hidden'); return; } // the review is on top
  $('#over').classList.remove('hidden');
  if (prev && prev.phase === 'playing') {
    sfx.over(); navigator.vibrate?.([100, 50, 100]);
    if (ann.on('moves') && !tvTalks()) ann.later(() => ann.say(gameOverSpeech(s, names())), 1200);
  }
  const n = names();
  const W = watching(), me = meSeat();
  const won = !W && s.winner === s.you;
  $('#ovIcon').textContent = s.winner === -1 ? '🤝' : won || W ? '🏆' : '👏';
  $('#ovTitle').textContent = s.winner === -1 ? "It's a tie!" : won ? 'You win!' : `${n[s.winner]} wins`;
  const loser = s.winner >= 0 ? (W ? n[1 - s.winner] : s.winner === s.you ? n[1 - s.you] : 'You') : '';
  $('#rematchBtn').classList.toggle('hidden', W);
  $('#lobbyBtn').classList.toggle('hidden', W);
  $('#rvBtn').classList.toggle('hidden', !s.review?.you);
  $('#ovReason').textContent = s.endReason === 'time' ? `${loser} went over 10 minutes of overtime` : s.endReason === 'resign' ? `${loser} resigned` : '';
  $('#ovScores').innerHTML = [me, 1 - me].map((i) => `<div class="${s.winner === i ? 'win' : ''}">${esc(i === s.you ? 'You' : n[i])}<b>${s.seats[i].score}</b></div>`).join('');
}
$('#rematchBtn').onclick = () => ws.send({ t: 'start' });
$('#lobbyBtn').onclick = () => ws.send({ t: 'end' });
$('#ovHomeBtn').onclick = goHome; // the finished game stays under Your games → Finished
$('#ovBoardBtn').onclick = () => { overDismissed = s.gameNo; $('#over').classList.add('hidden'); toast('Tap ☰ for rematch', '', 2000); };

function celebrateBingo(m, who, mine) {
  const box = $('#bingo');
  const word = (m.words?.[0] || '').toUpperCase();
  box.innerHTML = `<div class="bcard"><div class="btitle">BINGO!</div><div class="bword">${[...word].map((ch) => tileEl(ch).outerHTML).join('')}</div>
    <div class="bscore">+${m.score}</div><div class="bwho">${mine ? 'You played all 7 tiles!' : esc(who) + ' played all 7 tiles'}</div></div>` + confetti(40);
  box.classList.remove('hidden'); sfx.bingo(); navigator.vibrate?.([80, 40, 80, 40, 160]);
  clearTimeout(celebrateBingo.t); celebrateBingo.t = setTimeout(() => box.classList.add('hidden'), 3400);
}
$('#bingo').onclick = () => $('#bingo').classList.add('hidden');

// ---- menu ----
$('#menuBtn').onclick = () => {
  if (watching()) {
    const free = s.seats.some((x) => !x.connected);
    openModal(`<h3>Watching</h3><p class="muted" style="margin:0">You can see the board and scores; players' tiles stay private.</p><div class="menuList">
      ${free ? '<button class="btn primary" data-a="seat">🪑 Take an empty seat</button>' : ''}
      <button class="btn" data-a="theme">🎨 Theme: ${THEME_NAMES[s.settings.theme]}</button>
      <button class="btn" data-a="sound">${soundIcon()} Sound &amp; voice</button>
      <button class="btn" data-a="record">📈 Your Woogles-TV record</button>
      <button class="btn" data-a="home">🏠 Home</button></div>`);
    $('#mbody').querySelectorAll('[data-a]').forEach((b) => b.onclick = () => {
      const a = b.dataset.a; closeModal(null);
      if (a === 'seat') { wantSeat = true; render(s); }
      else if (a === 'sound') soundSheet();
      else if (a === 'record') recordSheet();
      else if (a === 'home') goHome();
      else if (a === 'theme') { const th = s.themes; const nx = th[(th.indexOf(s.settings.theme) + 1) % th.length]; applyTheme(nx); }
    });
    return;
  }
  const playing = s.phase === 'playing', timed = !!s.clock;
  openModal(`<h3>Menu</h3><div class="menuList">
    <button class="btn" data-a="home">🏠 Home <small class="muted">· the game keeps going</small></button>
    <button class="btn" data-a="unseen">🔤 Unseen tiles</button>
    ${playing && timed ? `<button class="btn" data-a="pause">${s.clock.paused ? '▶ Resume clock' : '⏸ Pause clock'}</button>` : ''}
    <button class="btn" data-a="tv">📺 ${s.tvs ? 'Show on another TV' : 'Show on a TV'}</button>
    ${canCast ? '<button class="btn" data-a="cast">📡 Cast board to TV</button>' : ''}
    <button class="btn" data-a="invite">📨 Invite / room QR</button>
    <button class="btn" data-a="theme">🎨 Theme: ${THEME_NAMES[s.settings.theme]}</button>
    <button class="btn" data-a="sound">${soundIcon()} Sound &amp; voice</button>
    <button class="btn" data-a="record">📈 Your Woogles-TV record</button>
    ${wgOn ? `<button class="btn" data-a="woogles">🔗 Woogles.io account${wgLink() ? ': ' + esc(wgLink().u) : ''}</button>` : ''}
    ${s.seats.some((x) => x.bot) ? `<button class="btn" data-a="botspeed">🤖 Computer speed: ${BOT_SPEED_NAMES[s.settings.botSpeed || 'normal']}</button>` : ''}
    ${musicStations().length ? `<button class="btn" data-a="music">🎵 Music on TV: ${MUSIC_MODE_NAMES[musicSettings(s.settings).mode]}</button>` : ''}
    ${s.phase === 'over' ? '<button class="btn primary" data-a="results">🏆 Results / rematch</button>' : ''}
    ${s.review?.you ? '<button class="btn" data-a="review">📊 Analysis &amp; game file</button>' : ''}
    ${playing ? '<button class="btn danger" data-a="resign">🏳 Resign</button>' : ''}
    <button class="btn danger" data-a="end">✖ End game for everyone</button></div>`);
  $('#mbody').querySelectorAll('[data-a]').forEach((b) => b.onclick = () => {
    const a = b.dataset.a; closeModal(null);
    if (a === 'unseen') showUnseen();
    else if (a === 'cast') doCast();
    else if (a === 'invite') $('#inviteBtn').click();
    else if (a === 'tv') linkPrompt();
    else if (a === 'sound') soundSheet();
    else if (a === 'woogles') wooglesSheet();
    else if (a === 'record') recordSheet();
    else if (a === 'music') musicSheet();
    else if (a === 'botspeed') { const nx = nextBotSpeed(s.settings.botSpeed); ws.send({ t: 'settings', botSpeed: nx }); toast(`Computer speed: ${BOT_SPEED_NAMES[nx]}`); }
    else if (a === 'pause') ws.send({ t: s.clock.paused ? 'resume' : 'pause' });
    else if (a === 'theme') { const th = s.themes; const nx = th[(th.indexOf(s.settings.theme) + 1) % th.length]; applyTheme(nx); ws.send({ t: 'settings', theme: nx }); }
    else if (a === 'results') { overDismissed = -1; renderOver(); }
    else if (a === 'review') openReview();
    else if (a === 'resign' && confirm('Resign this game?')) ws.send({ t: 'resign' });
    else if (a === 'end' && confirm('End this game and go back to the lobby?')) ws.send({ t: 'end' });
  });
};
// Leave the game without ending it: it stays under "Your games" on the home page and on any TV showing it.
function goHome() {
  if (s && s.phase === 'playing' && s.clock && !s.clock.paused && s.clock.running === s.you && s.you >= 0 &&
      !confirm("It's your turn and your clock is running. It keeps running while you're away (you can pause it from ☰). Leave anyway?")) return;
  location.href = '/';
}
$('#homeBtn').onclick = goHome;
const soundIcon = () => (sfx.level === 'off' ? '🔇' : sfx.level === 'low' ? '🔈' : '🔊');
// Sound & voice settings (this phone only)
// The line under "Announce on this phone too", kept current while the sheet is open.
function tvNote() {
  if (!s?.tvVoice) return 'If a TV in this game is announcing, this phone stays quiet (moves, clock and definitions) unless this is on.';
  return withTV() ? 'The TV is announcing this game too, so you\'ll hear both.' : 'The TV is announcing this game, so this phone stays quiet.';
}
function paintTvNote() { const n = document.querySelector('#sTvNote'); if (n) n.textContent = tvNote(); }
function soundSheet() {
  const seg = (id, opts, names, cur) => `<div class="seg" id="${id}">${opts.map((o) => `<button data-v="${o}" class="${String(o) === String(cur) ? 'on' : ''}">${names[o]}</button>`).join('')}</div>`;
  const can = ann.available(), server = ann.hasServer(), dvoices = ann.hasDevice() ? ann.deviceVoices() : [];
  const sv = ann.serverVoice();
  const opts = (list, cur, def) => `${def ? `<option value="">${esc(def)}</option>` : ''}${list.map((v) => `<option value="${esc(v.id)}" ${v.id === cur ? 'selected' : ''}>${esc(v.name)}${v.lang ? ' · ' + esc(v.lang) : ''}</option>`).join('')}`;
  openModal(`<h3>Sound &amp; voice</h3><p class="muted" style="margin:0">Settings for this phone. The TV has its own (hold OK on the remote).</p>
    <div class="field">Volume ${seg('sVol', SOUND_LEVELS, SOUND_NAMES, sfx.level)}</div>
    ${can ? `<div class="field">Announcer ${seg('sAnn', ANN_MODES, ANN_MODE_NAMES, ann.mode)}<small class="muted">Reads out each move, the score and clock warnings. Handy when there's no TV.</small></div>
    <div class="annOpts">
      <div class="field"><label class="chk"><input type="checkbox" id="sWithTV" ${withTV() ? 'checked' : ''}> Announce on this phone too</label><small class="muted" id="sTvNote">${tvNote()}</small></div>
      <div class="field">Spell out words ${seg('sSpell', SPELL_MODES, SPELL_NAMES, ann.spell)}</div>
      <div class="field">Speaking speed ${seg('sRate', RATES, RATE_NAMES, ann.rate)}</div>
      ${server ? `<div class="field">Voice <select id="sVoice">${opts(ann.serverVoices(), sv && sv.id)}</select></div>` : ''}
      ${dvoices.length > 1 ? `<div class="field">${server ? 'Backup voice' : 'Voice'} <select id="sBackup">${opts(dvoices, ann.backup, 'Default')}</select>${server ? '<small class="muted">This phone\'s own voice, used if the server voice can\'t be reached. <a href="#" id="sTestB" style="color:inherit">Test it</a></small>' : ''}</div>` : ''}
      <button class="btn" id="sTest">▶ Test the announcer</button>
    </div>` : '<small class="muted">Spoken announcements aren\'t supported by this browser.</small>'}`);
  const body = $('#mbody');
  const sync = () => { body.querySelector('.annOpts')?.classList.toggle('hidden', ann.mode === 'off' || !sfx.enabled); };
  const wire = (id, fn) => body.querySelector('#' + id)?.querySelectorAll('button').forEach((b) => b.onclick = () => {
    b.parentNode.querySelectorAll('button').forEach((x) => x.classList.toggle('on', x === b)); fn(b.dataset.v); sync();
  });
  const test = () => { ann.stop(); ann.say(`Stee Bot plays, zoea. Z, O, E, A, for 34 points.`, { force: true }); };
  wire('sVol', (v) => { sfx.ctx(); sfx.set(v); sfx.turn(); });
  wire('sAnn', (v) => { ann.set('mode', v); ann.stop(); if (v !== 'off') ann.say(v === 'all' ? 'Announcing moves, scores and the clock.' : 'Announcing moves.'); });
  wire('sSpell', (v) => ann.set('spell', v));
  wire('sRate', (v) => ann.set('rate', +v));
  const vs = body.querySelector('#sVoice'); if (vs) vs.onchange = () => { ann.stop(); ann.set('voice', vs.value); };
  const wt = body.querySelector('#sWithTV'); if (wt) wt.onchange = () => { localStorage.setItem('wt_ph_withtv', wt.checked ? '1' : '0'); if (!wt.checked && s?.tvVoice) ann.stop(); paintTvNote(); };
  const bs = body.querySelector('#sBackup'); if (bs) bs.onchange = () => { ann.stop(); ann.set('backup', bs.value); };
  body.querySelector('#sTest')?.addEventListener('click', test);
  body.querySelector('#sTestB')?.addEventListener('click', (e) => { e.preventDefault(); ann.stop(); ann.sayOnDevice('This is the backup voice. Stee Bot plays, zoea, for 34 points.'); });
  sync();
}
// ---- woogles.io account (woogles.go) ----
// Linking proves the account is yours with a code in your woogles.io "Player bio" (Settings → Personal info). The link lives on this phone
// (wt_woogles: the server's signed token, the user ID and username) and goes with every join. A started link
// (wt_woogles_pending) survives switching to woogles.io and back, even if the page reloads.
let wgOn = false;
appConfig.then((c) => { wgOn = !!c?.woogles; paintWgRow(); });
const wgRead = (k) => { try { return JSON.parse(localStorage.getItem(k) || 'null'); } catch { return null; } };
const wgLink = () => (wgOn ? wgRead('wt_woogles') : null);
function wgPending() { const p = wgRead('wt_woogles_pending'); return p && p.expires > Date.now() ? p : null; }
async function wgPost(path, body) {
  const r = await fetch(path.startsWith('/') ? path : '/api/woogles/' + path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  const j = await r.json().catch(() => ({}));
  if (!r.ok) throw Object.assign(new Error(j.error || 'Something went wrong — try again'), { status: r.status });
  return j;
}
const wgLexicon = () => s?.lexicon || s?.settings?.lexicon || '';
// The line under "Your name": link an account, or who this phone is linked to.
function paintWgRow() {
  const row = $('#wgRow'); if (!row) return;
  row.classList.toggle('hidden', !wgOn);
  const l = wgLink(), p = wgPending();
  row.innerHTML = l ? `<span>Linked to woogles.io as <b>${esc(l.u)}</b> <span class="wgTag"><span class="wgOk">✓</span></span></span><button class="link" type="button">Change</button>`
    : p ? `<span>Finish linking <b>${esc(p.u)}</b> on woogles.io</span><button class="link" type="button">Continue</button>`
    : '<span>Play on woogles.io? Show your rating here</span><button class="link" type="button">Link account</button>';
  row.querySelector('button').onclick = wooglesSheet;
}
function wgCard(c) {
  if (!c) return '';
  const rec = c.games ? `${c.wins}–${c.losses}${c.draws ? '–' + c.draws : ''} in ${c.games.toLocaleString()} games` : '';
  const kind = c.rk && c.rk !== 'regular' ? ` <small class="muted">(${esc(c.rk)})</small>` : '';
  return `<div class="wgCard"><span class="avatar p0">${c.av ? `<img class="wgAv" src="${esc(c.av)}" alt="${esc([...c.u][0] || '?')}">` : esc([...c.u][0] || '?')}</span>
    <div><div class="wgName">${flagOf(c.cc)} ${c.title ? `<b class="wgTitle" title="${esc(c.titleName || '')}">${esc(c.title)}</b> ` : ''}${esc(c.u)}</div>
    <div class="muted">${c.r ? `${esc(wgLexicon() || 'Rating')}: <b class="wgRating">${c.r}</b>${kind}` : `No ${esc(wgLexicon())} rating yet`}</div>
    ${rec ? `<div class="muted">${rec}${c.avg ? ` · avg ${c.avg}` : ''}</div>` : ''}</div></div>`;
}
// Tell the room when this phone's link changes while seated.
function wgSync() { paintWgRow(); if (s && s.you >= 0) ws.send({ t: 'woogles', woogles: wgLink()?.token || '' }); }
async function wooglesSheet() {
  const l = wgLink(), p = wgPending();
  if (l) {
    openModal(`<h3>Woogles.io account</h3><div id="wgBody">${wgCard({ u: l.u })}</div>
      <p class="muted" style="margin:0">Your avatar, flag, title and woogles.io rating show on the TV and the other player's phone. Games here don't count on woogles.io.</p>
      <div class="menuList"><a class="btn" href="${wooglesProfileURL(l.u)}" target="_blank" rel="noopener">View on woogles.io ↗</a>
      <button class="btn danger" id="wgUnlink">Unlink this phone</button></div>`);
    $('#mbody').querySelector('#wgUnlink').onclick = () => { localStorage.removeItem('wt_woogles'); closeModal(null); wgSync(); toast('Unlinked'); };
    try {
      const j = await wgPost('me', { token: l.token, lexicon: wgLexicon() });
      if (j.username !== l.u) { localStorage.setItem('wt_woogles', JSON.stringify({ ...l, u: j.username })); paintWgRow(); }
      const b = document.querySelector('#wgBody'); if (b) b.innerHTML = wgCard(j.card) + (j.record ? `<p class="muted wgWt">On Woogles-TV: <b>${recLine(j.record)}</b></p>` : '');
    } catch (e) {
      if (e.status === 401) { localStorage.removeItem('wt_woogles'); wgSync(); }
      const b = document.querySelector('#wgBody'); if (b) b.insertAdjacentHTML('beforeend', `<small class="muted">${esc(e.message)}</small>`);
    }
    return;
  }
  if (p) { wgVerifySheet(p); return; }
  openModal(`<h3>Link your woogles.io account</h3>
    <p class="muted" style="margin:0">Show your avatar, flag, title and woogles.io rating on the TV. You'll prove the account is yours by adding a short code to your woogles.io profile. No password needed, and games here don't count on woogles.io.</p>
    <form id="wgForm" class="field">woogles.io username <input id="wgUser" maxlength="20" autocomplete="username" autocapitalize="none" spellcheck="false" placeholder="username" value="${esc(localStorage.getItem('wt_woogles_last') || '')}"></form>
    <small class="muted" id="wgMsg"></small>
    <button class="btn primary" id="wgNext">Next</button>`);
  const body = $('#mbody'), go = async (e) => {
    e?.preventDefault();
    const u = body.querySelector('#wgUser').value.trim(); if (!u) return;
    const btn = body.querySelector('#wgNext'); btn.disabled = true; body.querySelector('#wgMsg').textContent = 'Looking…';
    try {
      const j = await wgPost('start', { username: u, lexicon: wgLexicon() });
      localStorage.setItem('wt_woogles_last', j.username);
      const pend = { id: j.id, u: j.username, nonce: j.nonce, code: j.code, expires: j.expires, card: j.card };
      localStorage.setItem('wt_woogles_pending', JSON.stringify(pend)); paintWgRow();
      wgVerifySheet(pend);
    } catch (err) { body.querySelector('#wgMsg').textContent = err.message; btn.disabled = false; }
  };
  body.querySelector('#wgForm').onsubmit = go; body.querySelector('#wgNext').onclick = go;
  body.querySelector('#wgUser').focus();
}
function wgVerifySheet(p) {
  openModal(`<h3>Is this you?</h3>${wgCard(p.card || { u: p.u })}
    <ol class="wgSteps">
      <li>Copy this code:<div class="wgCode"><code>${esc(p.code)}</code><button class="btn" id="wgCopy" type="button">Copy</button></div></li>
      <li>Open <a href="https://woogles.io/settings/personal" target="_blank" rel="noopener">woogles.io → Settings → Personal info ↗</a>, logged in as <b>${esc(p.u)}</b></li>
      <li>Paste the code anywhere in <b>Player bio</b>, then press <b>Save</b> at the bottom of the page</li>
      <li>Come back here and tap <b>Check</b>. After that you can take the code out of your bio (it shows on your public profile until you do).</li>
    </ol>
    <small class="muted" id="wgMsg">The code works for 30 minutes.</small>
    <button class="btn primary" id="wgCheck">Check</button>
    <button class="btn" id="wgCancel">Start over</button>`);
  const body = $('#mbody');
  body.querySelector('#wgCopy').onclick = async () => { try { await navigator.clipboard.writeText(p.code); toast('Copied'); } catch { toast('Copy it by hand: ' + p.code); } };
  body.querySelector('#wgCancel').onclick = () => { localStorage.removeItem('wt_woogles_pending'); paintWgRow(); wooglesSheet(); };
  body.querySelector('#wgCheck').onclick = async () => {
    const btn = body.querySelector('#wgCheck'); btn.disabled = true; body.querySelector('#wgMsg').textContent = 'Checking your woogles.io profile…';
    try {
      const j = await wgPost('verify', { id: p.id, nonce: p.nonce, lexicon: wgLexicon() });
      localStorage.setItem('wt_woogles', JSON.stringify({ token: j.token, id: j.id, u: j.username }));
      localStorage.removeItem('wt_woogles_pending');
      const name = $('#name'); if (!name.value.trim()) { name.value = j.username.slice(0, 16); localStorage.setItem('wt_name', name.value); }
      closeModal(null); wgSync(); toast(`Linked as ${j.username}. You can remove the code from your profile now.`, 'good');
    } catch (err) {
      if (err.status === 410 || err.status === 400) { localStorage.removeItem('wt_woogles_pending'); paintWgRow(); }
      body.querySelector('#wgMsg').textContent = err.message + (err.status === 409 ? ' (Accounts of under-18s keep their bio private, so they can\'t be linked this way.)' : '');
      btn.disabled = false;
    }
  };
}

// ---- Woogles-TV record (records.go) ----
// Every finished game this phone played in counts here (wt_record), linked or not, and stays on this phone. A linked
// player's record is also kept by the server, by woogles.io account, so it follows them to any phone; that's the
// one shown when linked.
const REC_KEY = 'wt_record';
function localRecord() {
  const r = wgRead(REC_KEY) || {};
  return { games: 0, wins: 0, losses: 0, draws: 0, points: 0, bingos: 0, high: 0, bots: {}, seen: [], ...r };
}
function countLocalGame(st) {
  if (st.phase !== 'over' || st.you < 0 || !st.seats?.[st.you]) return;
  const key = `${st.code}:${st.gameNo}`, rec = localRecord();
  if (rec.seen.includes(key)) return;
  const me = st.you, opp = st.seats[1 - me], score = st.seats[me].score;
  const res = st.winner === me ? 'w' : st.winner === 1 - me ? 'l' : 'd';
  rec.games++; rec[{ w: 'wins', l: 'losses', d: 'draws' }[res]]++;
  rec.points += score; rec.high = Math.max(rec.high, score);
  rec.bingos += (st.log || []).filter((m) => m.player === me && m.bingo).length;
  if (opp?.bot && opp.level) { const t = rec.bots[opp.level] || { w: 0, l: 0, d: 0 }; t[res]++; rec.bots[opp.level] = t; }
  rec.seen = [...rec.seen, key].slice(-300);
  try { localStorage.setItem(REC_KEY, JSON.stringify(rec)); } catch {}
}
// The same shape as the server's record view.
function localView() {
  const r = localRecord();
  return { games: r.games, wins: r.wins, losses: r.losses, draws: r.draws, hi: r.high, bots: r.bots,
    avg: r.games ? Math.round(r.points / r.games) : 0, bpg: r.games ? Math.round(r.bingos / r.games * 100) / 100 : 0 };
}
const recLine = (r) => `${r.wins}–${r.losses}${r.draws ? '–' + r.draws : ''}`;
function recordHTML(r, source) {
  if (!r || !r.games) return `<p class="muted">No finished games yet. Games count when they're played out, won on time or resigned.</p>${source}`;
  const pct = Math.round((r.wins + r.draws / 2) / r.games * 100);
  const botName = (id) => (s?.bots || []).find((b) => b.id === id)?.name || id;
  const bots = Object.entries(r.bots || {}).sort((a, b) => (s?.bots || []).findIndex((x) => x.id === a[0]) - (s?.bots || []).findIndex((x) => x.id === b[0]));
  const row = (label, w, l, d) => `<div class="recRow"><span>${esc(label)}</span><b>${w}–${l}${d ? '–' + d : ''}</b></div>`;
  return `<div class="recBig"><b>${recLine(r)}</b><span class="muted">${r.games.toLocaleString()} game${r.games === 1 ? '' : 's'} · ${pct}% won</span></div>
    <div class="recStats"><div><b>${r.avg}</b><small>Average score</small></div><div><b>${(r.bpg || 0).toFixed(2)}</b><small>Bingos a game</small></div><div><b>${r.hi}</b><small>Best game</small></div></div>
    ${bots.length ? `<div class="recList"><small class="muted">Against the computer</small>${bots.map(([id, t]) => row(botName(id), t.w, t.l, t.d)).join('')}</div>` : ''}
    ${r.opp?.length ? `<div class="recList"><small class="muted">Against linked players</small>${r.opp.map((o) => row(o.name || 'woogles.io player', o.w, o.l, o.d)).join('')}</div>` : ''}
    ${source}`;
}
async function recordSheet() {
  const l = wgLink();
  const localNote = wgOn ? '<small class="muted">Kept on this phone only. Link your woogles.io account to keep your record on every phone.</small>' : '<small class="muted">Kept on this phone only.</small>';
  openModal(`<h3>Your Woogles-TV record</h3><div id="recBody">${l ? '<p class="muted">Loading…</p>' : recordHTML(localView(), localNote)}</div>
    <div class="menuList">${l || !wgOn ? '' : '<button class="btn" id="recLink">🔗 Link woogles.io account</button>'}<button class="btn danger" id="recReset">Reset ${l ? 'my record' : 'this phone\'s record'}</button></div>`);
  const body = $('#mbody');
  body.querySelector('#recLink')?.addEventListener('click', () => { closeModal(null); wooglesSheet(); });
  body.querySelector('#recReset').onclick = async () => {
    if (!confirm(l ? `Reset ${l.u}'s Woogles-TV record on this server? This can't be undone.` : "Reset this phone's Woogles-TV record? This can't be undone.")) return;
    if (l) { try { await wgPost('/api/records/reset', { token: l.token }); } catch (e) { toast(e.message); return; } }
    else localStorage.removeItem(REC_KEY);
    closeModal(null); toast('Record reset');
  };
  if (!l) return;
  const box = () => document.querySelector('#recBody');
  try {
    const j = await wgPost('me', { token: l.token, lexicon: wgLexicon() });
    if (box()) box().innerHTML = recordHTML(j.record, `<small class="muted">Linked as <b>${esc(j.username)}</b>: this record follows you to any phone. Games here don't count on woogles.io.</small>`);
  } catch (e) {
    if (box()) box().innerHTML = recordHTML(localView(), `<small class="muted">${esc(e.message)} Showing this phone's record instead.</small>`);
  }
}

// Music on the TV: the room's settings, shared by everyone in the game (and the TV's own menu).
const MUSIC_HELP = { always: 'Plays all the time: quieter during play, and softer still while the announcer talks.',
  breaks: 'Plays in the lobby, while the clock is paused, and after the game.', off: 'No music.' };
function musicSheet() {
  const sts = musicStations(), ms = musicSettings(s.settings);
  const seg = (id, opts, names, cur) => `<div class="seg" id="${id}">${opts.map((o) => `<button data-v="${o}" class="${o === cur ? 'on' : ''}">${names[o]}</button>`).join('')}</div>`;
  openModal(`<h3>Music on the TV</h3><p class="muted" style="margin:0">Internet radio, played by the TV for the whole room. Phones stay quiet.</p>
    <div class="field">When ${seg('muMode', MUSIC_MODES, MUSIC_MODE_NAMES, ms.mode)}<small class="muted" id="muHelp">${MUSIC_HELP[ms.mode]}</small></div>
    <div class="field">Station ${sts.length > 1 ? `<select id="muStation">${sts.map((x, i) => `<option value="${i}" ${i === ms.station ? 'selected' : ''}>${esc(x.name)}</option>`).join('')}</select>` : `<b style="color:var(--ink);text-transform:none;letter-spacing:0;font-size:16px">${esc(sts[0].name)}</b>`}</div>
    <div class="field">Music volume ${seg('muVol', MUSIC_VOLS, MUSIC_VOL_NAMES, ms.vol)}<small class="muted">Relative to the TV's own volume.</small></div>
    ${s.tvs ? '' : '<small class="muted">No TV is showing this game right now.</small>'}`);
  const body = $('#mbody');
  const wire = (id, fn) => body.querySelector('#' + id).querySelectorAll('button').forEach((b) => b.onclick = () => {
    b.parentNode.querySelectorAll('button').forEach((x) => x.classList.toggle('on', x === b)); fn(b.dataset.v);
  });
  wire('muMode', (v) => { ws.send({ t: 'settings', music: v }); body.querySelector('#muHelp').textContent = MUSIC_HELP[v]; });
  wire('muVol', (v) => ws.send({ t: 'settings', musicVol: v }));
  const sel = body.querySelector('#muStation'); if (sel) sel.onchange = () => ws.send({ t: 'settings', station: +sel.value });
}
$('#musicBtn').onclick = musicSheet;
function linkPrompt() {
  openModal(`<h3>Show on a TV</h3><p class="muted" style="margin:0">Type the 6-letter code shown on the TV</p>
    <form id="mLink" class="linkRow"><input id="mTvCode" maxlength="6" placeholder="TV CODE" autocomplete="off" autocapitalize="characters"><button class="btn primary">Show</button></form>`);
  const inp = $('#mTvCode'); inp.focus();
  inp.addEventListener('input', () => { inp.value = inp.value.toUpperCase().replace(/[^A-Z]/g, ''); });
  $('#mLink').addEventListener('submit', (e) => { e.preventDefault(); ws.send({ t: 'linktv', code: inp.value.trim() }); closeModal(null); });
}
// ---- scorecard overlay (toggled by the 📋 chip, which it never covers) ----
let scoreOpen = false;
function placeScoreSheet() {
  const sh = $('#scoreSheet'), top = $('#turnBar').getBoundingClientRect().top, bottom = $('#status').getBoundingClientRect().top;
  sh.style.top = Math.max(8, top) + 'px'; sh.style.height = Math.max(160, bottom - Math.max(8, top) - 6) + 'px';
}
// The move list is drawn in two places: #scoreSheet (overlay toggled by 📋) and #recent (in-flow panel that fills
// spare height on tall phones and is the sidebar scorecard in landscape/tablet layouts).
const recentShown = () => { const r = $('#recent'); return r.offsetParent !== null && !r.classList.contains('tiny'); };
function renderScorecard() {
  if (!s || !s.seats || !s.log) return;
  if (scoreOpen) renderMoves($('#scoreSheet'));
  if (recentShown()) renderMoves($('#recent'));
}
function renderMoves(panel) {
  const n = names();
  const turns = (s.log || []).filter((m) => ['play', 'pass', 'exchange'].includes(m.type)).length;
  panel.querySelector('.scHint').classList.toggle('hidden', !(s.log || []).some((m) => m.type === 'play'));
  panel.querySelector('.scMeta').textContent = `${turns} turn${turns === 1 ? '' : 's'} · ${s.bag} in bag`;
  const list = panel.querySelector('.scList'), log = s.log || [];
  const key = `${s.gameNo}:${log.length}:${s.bag}:${n.join('|')}`;
  if (panel.dataset.key === key) return;
  const fresh = panel.dataset.key === undefined || !panel.dataset.key.startsWith(s.gameNo + ':');
  panel.dataset.key = key;
  const atBottom = list.scrollHeight - list.scrollTop - list.clientHeight < 30;
  list.innerHTML = log.length ? '' : '<li class="empty">No moves yet</li>';
  log.forEach((m, i) => {
    const d = describeMove(m, n);
    const li = el('li', (m.bingo ? 'bingo ' : '') + (d.quiet ? 'quiet' : '') + (m.type === 'play' ? ' word' : ''));
    if (m.type === 'play') li.dataset.move = i;
    const init = avatarInner(s.seats[m.player], n[m.player]);
    li.innerHTML = `<span class="no">${i + 1}</span><span class="av p${m.player}">${init}</span><span class="w">${esc(d.text)}${d.detail ? `<span class="d">${esc(d.detail)}</span>` : ''}</span>
      <span class="s">${d.score > 0 ? '+' : ''}${d.score ?? ''}</span><span class="t">${m.type === 'time' || m.type === 'adjust' ? '' : m.total ?? ''}</span>`;
    list.append(li);
  });
  if (atBottom || fresh) list.scrollTop = list.scrollHeight;
}
// ---- word definitions: double-tap a played word in either scorecard ----
let lastTap = { li: null, at: 0 };
function onScoreTap(e) {
  const li = e.target.closest('li.word'); if (!li) return;
  const now = performance.now();
  if (lastTap.li === li && now - lastTap.at < 400) { lastTap = { li: null, at: 0 }; askDefinition(li); e.preventDefault(); }
  else lastTap = { li, at: now };
}
document.querySelectorAll('.scList').forEach((l) => l.addEventListener('pointerup', onScoreTap));
function askDefinition(li) {
  sfx.ctx(); // unlock audio within the gesture, in case this phone ends up speaking
  li.classList.remove('asked'); void li.offsetWidth; li.classList.add('asked');
  navigator.vibrate?.(15);
  ws.send({ t: 'define', move: +li.dataset.move });
}
let defTimer = null;
function onDefinition(ev) {
  const n = names(), senses = ev.senses || [];
  const phoneCan = ann.mode !== 'off' && ann.available() && sfx.enabled;
  const here = phoneCan && (!ev.tvVoice || withTV());
  let how;
  if (here) ann.sayWhenQuiet(definitionSpeech(ev, n, ann), 2000);
  if (ev.tvVoice && here) how = '🔊 Reading it out here and on the TV';
  else if (ev.tvVoice) how = '🔊 The TV is reading it out';
  else if (here) how = '🔊 Reading it out';
  else how = '🔇 To hear definitions, turn on the announcer on the TV (OK → Announcer) or here (☰ → Sound &amp; voice)';
  const card = $('#defCard');
  card.className = `p${ev.player}`;
  card.innerHTML = `<div class="dw"><b>${esc(ev.word)}</b><span>${esc(n[ev.player] || '')} · ${esc(ev.pos || '')} · ${ev.score} pts</span><button class="dx" aria-label="Close">✕</button></div>` +
    (senses.length ? `<ol>${senses.slice(0, 3).map((x) => `<li>${x.pos ? `<i>${esc(x.pos)}</i> ` : ''}${esc(x.text)}</li>`).join('')}</ol>` : '<p class="none">No definition found for this word.</p>') +
    `<small>${how}</small>`;
  card.querySelector('.dx').onclick = () => card.classList.add('hidden');
  card.classList.remove('hidden');
  clearTimeout(defTimer); defTimer = setTimeout(() => card.classList.add('hidden'), ev.tvVoice || phoneCan ? 15000 : 12000);
}

// hide the in-flow panel when there's too little room for it to be useful
new ResizeObserver(() => {
  const r = $('#recent'), tiny = r.clientHeight < 96;
  if (r.classList.contains('tiny') !== tiny) { r.classList.toggle('tiny', tiny); }
  if (!tiny) { delete r.dataset.key; renderScorecard(); }
}).observe($('#recent'));
function toggleScorecard(on = !scoreOpen) {
  scoreOpen = on; delete $('#scoreSheet').dataset.key;
  $('#scoreSheet').classList.toggle('hidden', !on);
  $('#scoreChip').classList.toggle('on', on); $('#scoreChip').setAttribute('aria-pressed', on);
  if (on) { placeScoreSheet(); renderScorecard(); }
}
$('#scoreChip').onclick = () => toggleScorecard();
window.addEventListener('resize', () => scoreOpen && placeScoreSheet());

function showUnseen() {
  const u = s.unseen || {}; const keys = Object.keys(u).sort((a, b) => (a === '?') - (b === '?') || a.localeCompare(b));
  const total = Object.values(u).reduce((a, b) => a + b, 0);
  const vow = keys.filter((k) => 'AEIOU'.includes(k)).reduce((a, k) => a + u[k], 0);
  openModal(`<h3>Unseen tiles · ${total}</h3><p class="muted" style="margin:0">Bag + opponent's rack</p>
    <div class="unseenSum"><span>Vowels ${vow}</span><span>Consonants ${total - vow - (u['?'] || 0)}</span>${u['?'] ? `<span>Blanks ${u['?']}</span>` : ''}</div>
    <div class="unseen">${keys.map((k) => `<span>${tileEl(k).outerHTML}<b>${u[k]}</b></span>`).join('')}</div>`);
}


// ---- game review (post-game analysis) and the game file ----
// Opening it starts the analysis (if it hasn't run yet) and makes this phone the driver: it steps through the moves
// here and on the TV. The other player's phone follows along. Spectators don't get it.
// /p/CODE?g=N (from "Your games → Finished"): open earlier game N of this room straight away; closing goes home.
const wantGame = +new URLSearchParams(location.search).get('g') || 0;
let rvGame = 0, rvFromList = false, rvCloseAt = 0;
let rvLocal = false, rvHidden = false, rvTab = 'walk', rvCells = null, rvShowP = 'played', rvKeyP = '', rvPicked = false, rvAuto = 0, gcgCache = null;
function openReview(tab = 'walk') {
  if (!s.review?.you) return;
  rvLocal = true; rvHidden = false; rvTab = tab;
  if (s.review.analysis !== false && tab === 'walk') askOpen();
  renderReview();
}
$('#rvBtn').onclick = () => { $('#over').classList.add('hidden'); overDismissed = s.gameNo; openReview(); };
$('#rvLastBtn').onclick = () => openReview();
let rvAsked = 0;
function askOpen() { rvAsked = performance.now(); ws.send({ t: 'review', op: 'open', game: rvGame }); setTimeout(() => s && renderReview(), 6000); }
const rvDriver = () => !!s.review?.open && s.review.driver === s.you;
function renderReview() {
  if (wantGame && !rvFromList && s) {
    rvFromList = true;
    history.replaceState(null, '', location.pathname + location.hash);
    if (s.you < 0) toast('Only the players can look back at that game');
    else { rvGame = wantGame; rvLocal = true; rvTab = s.analysis === false ? 'file' : 'walk'; if (rvTab === 'walk') askOpen(); }
  }
  // an earlier game asked for from the list: shown even before the server has opened it
  const rv = s?.review || (rvGame && rvLocal ? { you: true, analysis: s?.analysis } : null), box = $('#review');
  $('#rvLastBtn').classList.toggle('hidden', !(rv?.you && rv.past));
  if (!rv?.you) { box.classList.add('hidden'); rvLocal = false; rvCells = null; return; }
  rvCloseAt = rv.open && rv.closeIn != null ? Date.now() + rv.closeIn : 0;
  $('#rvIdle').classList.toggle('hidden', !rvCloseAt); tickIdleP();
  if (!rv.open) rvHidden = false;
  const show = (rv.open && !rvHidden) || rvLocal;
  box.classList.toggle('hidden', !show);
  document.body.classList.toggle('reviewOpen', show);
  if (!show) { rvCells = null; return; }
  if (rv.analysis === false) rvTab = 'file';
  $('#rvTabs').classList.toggle('hidden', rv.analysis === false);
  $('#rvTabs').querySelectorAll('button').forEach((b) => b.classList.toggle('on', b.dataset.v === rvTab));
  $('#rvWalk').classList.toggle('hidden', rvTab !== 'walk');
  $('#rvFile').classList.toggle('hidden', rvTab !== 'file');
  if (rvTab === 'file') { $('#rvNav').classList.add('hidden'); $('#rvFollow').classList.add('hidden'); loadGCG(); return; }
  const drive = rvDriver(), names = (rv.seats || s.seats).map((x) => x.name);
  $('#rvNav').classList.toggle('hidden', !drive);
  $('#rvFollow').classList.toggle('hidden', drive || !rv.open);
  if (!rv.open) {
    $('#rvCard').innerHTML = performance.now() - rvAsked < 5500 ? '<div class="rvVerdict wait"><span class="spin"></span>Starting the analysis…</div>'
      : '<div class="rvVerdict wait">The analysis didn\'t start. Try again in a few minutes, or get the game file.</div>';
    return;
  }
  if (!drive) {
    $('#rvFollow span').textContent = rv.driver < 0 ? 'The TV remote is going through it' : rv.driverHere ? `Following ${names[rv.driver]}` : `${names[rv.driver]} has left the review`;
    $('#rvTake').classList.toggle('hidden', rv.driverHere);
  }
  if (!rvCells) rvCells = buildBoard($('#rvBoard'), rv.bonuses, { labels: false });
  const total = rv.marks.length, key = `${rv.game}:${rv.pos}:${rv.step?.ev ?? ''}`;
  if (key !== rvKeyP) { rvKeyP = key; rvShowP = 'played'; rvPicked = false; clearTimeout(rvAuto); }
  // once the analysis of this move is in, show the best move after a moment (unless the player picked a view)
  if (bestDiffers(rv) && !rvPicked && rvShowP === 'played' && !rvAuto) rvAuto = setTimeout(() => { rvAuto = 0; if (!rvPicked && bestDiffers(s.review)) { rvShowP = 'best'; renderReview(); } }, 1800);
  $('#rvCountP').textContent = rv.pos < 0 ? 'Overview' : `Move ${rv.pos + 1} of ${total}`;
  $('#rvShow').classList.toggle('hidden', rv.pos < 0);
  $('#rvShow').querySelectorAll('button').forEach((b) => { b.classList.toggle('on', b.dataset.v === rvShowP); b.disabled = b.dataset.v === 'best' && !bestDiffers(rv); });
  if (rv.pos < 0 || !rv.step) paintBoard(rvCells, rv.board);
  else paintStep(rvCells, rv, rvShowP === 'best' && bestDiffers(rv) ? 'best' : 'played', { animate: true });
  $('#rvCard').innerHTML = rv.pos < 0 ? overviewP(rv, names) : stepHTML(rv, names);
  $('#rvCard').querySelectorAll('.rvMove').forEach((x) => x.classList.toggle('onBoard', x.classList.contains(rvShowP === 'best' && bestDiffers(rv) ? 'best' : 'played')));
  $('#rvProgP').textContent = progressText(rv);
  $('#rvLineP').innerHTML = timelineHTML(rv);
  $('#rvPrev').disabled = rv.pos < 0;
  $('#rvNext').disabled = rv.pos >= total - 1;
  $('#rvNext').textContent = rv.pos < 0 ? 'Start ›' : 'Next ›';
  const on = $('#rvLineP .on'); if (on) on.scrollIntoView({ block: 'nearest', inline: 'center' });
}
function overviewP(rv, names) {
  const t = tally(rv);
  return `<div class="rvOver">${rv.seats.map((x, i) => {
    const y = t[i], me = i === s.you;
    const body = x.bot ? '<div class="rvNote">The computer\'s moves aren\'t analysed</div>'
      : `<div class="rvChips">${['best', 'small', 'medium', 'large'].map((v) => `<span class="chip v-${v}"><b>${y[v]}</b> ${VERDICTS[v].short}</span>`).join('')}</div>${y.missedBingo ? `<div class="rvNote">${y.missedBingo} missed bingo${y.missedBingo === 1 ? '' : 's'}</div>` : ''}`;
    return `<div class="rvPlayer"><span class="avatar p${i}">${avatarInner(x, x.name)}</span><div class="who"><div class="name">${esc(me ? 'You' : names[i])}</div>${body}</div><div class="score">${rv.finals[i]}</div></div>`;
  }).join('')}</div><p class="rvTip">Tap <b>Start</b> to go through ${rv.marks.length === t[s.you]?.moves ? 'your' : 'the'} moves one by one.${rv.shared === false ? ' Just on this phone, while the new game is on.' : s.tvs ? ' They show on the TV too.' : ''}</p>`;
}
const rvStep = (d) => { if (rvDriver()) ws.send({ t: 'review', op: 'step', pos: s.review.pos + d }); };
$('#rvPrev').onclick = () => rvStep(-1);
$('#rvNext').onclick = () => rvStep(1);
$('#rvLineP').addEventListener('click', (e) => { const b = e.target.closest('.rvDot'); if (b && rvDriver()) ws.send({ t: 'review', op: 'step', pos: +b.dataset.k }); });
$('#rvShow').addEventListener('click', (e) => { const b = e.target.closest('button'); if (!b || b.disabled) return; rvShowP = b.dataset.v; rvPicked = true; renderReview(); });
$('#rvTabs').addEventListener('click', (e) => {
  const b = e.target.closest('button'); if (!b) return;
  rvTab = b.dataset.v;
  if (rvTab === 'walk' && !s.review?.open) askOpen();
  renderReview();
});
$('#rvTake').onclick = askOpen;
function tickIdleP() { if (rvCloseAt) { const t = Math.max(0, Math.ceil((rvCloseAt - Date.now()) / 1000)); $('#rvIdle b').textContent = `${Math.floor(t / 60)}:${String(t % 60).padStart(2, '0')}`; } }
setInterval(tickIdleP, 1000);
$('#rvStill').onclick = () => ws.send({ t: 'review', op: 'still' });
$('#rvClose').onclick = () => {
  if (rvDriver()) ws.send({ t: 'review', op: 'close' }); else rvHidden = true;
  if (rvFromList) { location.href = '/'; return; } // opened from Your games: back there
  rvLocal = false; rvCells = null; renderReview();
  if (s.phase === 'over') { overDismissed = -1; renderOver(); } // back to the results
};
// swipe the board to step
let rvTouch = null;
$('#rvBoard').addEventListener('touchstart', (e) => { rvTouch = e.touches[0] ? { x: e.touches[0].clientX, y: e.touches[0].clientY } : null; }, { passive: true });
$('#rvBoard').addEventListener('touchend', (e) => {
  const t = e.changedTouches[0]; if (!rvTouch || !t) return;
  const dx = t.clientX - rvTouch.x, dy = t.clientY - rvTouch.y; rvTouch = null;
  if (Math.abs(dx) > 50 && Math.abs(dx) > 1.5 * Math.abs(dy)) rvStep(dx < 0 ? 1 : -1);
});
// the game file
async function loadGCG(force) {
  const game = rvGame || (s.review?.open ? s.review.game : s.review?.gameNo) || 0;
  const key = `${s.code}:${game}`;
  if (!force && gcgCache?.key === key) return gcgCache;
  $('#gcgText').textContent = 'Loading…';
  try {
    const r = await fetch('/api/gcg', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ code: s.code, token: localStorage.getItem(tokKey) || '', game }) });
    if (!r.ok) throw new Error((await r.json().catch(() => ({}))).error || 'Couldn\'t get the game file');
    gcgCache = { key, text: await r.text(), file: r.headers.get('X-Filename') || 'woogles-tv.gcg' };
    $('#gcgText').textContent = gcgCache.text;
    const f = new File([gcgCache.text], gcgCache.file, { type: 'text/plain' });
    const share = !!navigator.canShare?.({ files: [f] });
    $('#gcgShare').classList.toggle('hidden', !share); $('#gcgDl').classList.toggle('solo', !share);
    return gcgCache;
  } catch (err) { $('#gcgText').textContent = err.message; return null; }
}
$('#gcgDl').onclick = async () => {
  const g = await loadGCG(); if (!g) return;
  const a = document.createElement('a');
  a.href = URL.createObjectURL(new Blob([g.text], { type: 'text/plain' })); a.download = g.file;
  document.body.append(a); a.click(); a.remove(); setTimeout(() => URL.revokeObjectURL(a.href), 5000);
};
$('#gcgShare').onclick = async () => {
  const g = await loadGCG(); if (!g) return;
  try { await navigator.share({ files: [new File([g.text], g.file, { type: 'text/plain' })], title: g.file }); } catch {}
};
$('#gcgCopy').onclick = async () => {
  const g = await loadGCG(); if (!g) return;
  try { await navigator.clipboard.writeText(g.text); toast('Copied the game file', 'good'); } catch { toast('Couldn\'t copy — use Download instead'); }
};
