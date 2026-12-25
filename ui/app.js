'use strict';
history.replaceState(null, '', '/');

/* ---------- small helpers ---------- */
const $ = (s, r = document) => r.querySelector(s);
const esc = s => String(s ?? '').replace(/[&<>"']/g, c => `&#${c.charCodeAt(0)};`);
let T = TEXT.pl, LANG = 'pl';
const count = (n, forms) => `${n.toLocaleString(LANG)}\u00a0${plural[LANG](n, forms)}`;
const RESERVE = 56 * 2 ** 20; // what the engine leaves free on every drive

function size(b) {
  const u = ['B', 'KB', 'MB', 'GB', 'TB'];
  let i = 0;
  while (b >= 1000 && i < 4) { b /= 1024; i++; }
  const d = i < 3 || b >= 100 ? 0 : b >= 10 ? 1 : 2;
  return b.toLocaleString(LANG, { minimumFractionDigits: 0, maximumFractionDigits: d }) + '\u00a0' + u[i];
}
// "0,4 / 6,3 GB", as in the launcher: both numbers share the unit of the second one.
function progress(a, b) {
  const u = ['B', 'KB', 'MB', 'GB', 'TB'];
  let i = 0;
  while (b >= 1000 && i < 4) { a /= 1024; b /= 1024; i++; }
  const f = v => v.toLocaleString(LANG, { minimumFractionDigits: i < 3 ? 0 : 1, maximumFractionDigits: i < 3 ? 0 : 1 });
  return `${f(a)} / ${f(b)}\u00a0${u[i]}`;
}
// Speeds use decimal units, so 1 MB/s is exactly 8 Mb/s. From a thousand on they move up to Gb/s or GB/s.
function speed(bytes) {
  let v = bytes / 1e6 * (S.settings.bytes ? 1 : 8), giga = false, digits = 1;
  if (Math.round(v * 10) / 10 >= 1000) { v /= 1000; giga = true; digits = 2; }
  return v.toLocaleString(LANG, { minimumFractionDigits: giga ? 2 : 1, maximumFractionDigits: digits }) + '\u00a0' + (giga ? 'G' : 'M') + (S.settings.bytes ? 'B/s' : 'b/s');
}
function time(s) {
  if (!isFinite(s) || s < 0) return '—';
  s = Math.round(s);
  const h = Math.floor(s / 3600), m = Math.floor(s % 3600 / 60);
  if (h) return `${h}\u00a0h ${m}\u00a0min`;
  if (m) return `${m}\u00a0min ${String(s % 60).padStart(2, '0')}\u00a0s`;
  return `${s}\u00a0s`;
}
async function post(url, data = {}) {
  const r = await fetch(url, { method: 'POST', headers: { 'X-EpicCarryOn': '1' }, body: JSON.stringify(data) });
  const j = await r.json().catch(() => null);
  if (!r.ok) { toast(T.err[j?.error] || T.err.other); throw new Error(j?.error || r.status); }
  return j;
}
let toastTimer;
function toast(text) {
  $('#toast').textContent = text;
  $('#toast').classList.add('on');
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => $('#toast').classList.remove('on'), 4200);
}
function modal({ title, text = '', yes, no, danger }) {
  const d = $('#modal');
  d.innerHTML = `<h2>${esc(title)}</h2>${text ? `<p>${esc(text)}</p>` : ''}
    <div class="acts"><button class="btn" value="0">${esc(no)}</button><button class="btn ${danger ? 'red' : 'blue'}" value="1">${esc(yes)}</button></div>`;
  return new Promise(done => {
    d.onclick = e => { if (e.target.value !== undefined && e.target.tagName === 'BUTTON') d.close(e.target.value); };
    d.onclose = () => { const v = d.returnValue === '1'; d.returnValue = ''; done(v); };
    d.showModal();
  });
}
/* ---------- motion ---------- */
const still = matchMedia('(prefers-reduced-motion: reduce)');
const EASE = 'cubic-bezier(.2,.7,.2,1)';
let pageFrom = 1; // side a new page slides in from
const ENTER = {
  page: () => [{ opacity: 0, transform: `translateX(${pageFrom * 18}px)` }, 280],
  side: () => [{ opacity: 0 }, 280],
  tile: () => [{ opacity: 0, transform: 'translateY(12px)' }, 320],
  card: () => [{ opacity: 0, transform: 'translateY(8px)' }, 260],
  rise: () => [{ opacity: 0, transform: 'translateY(12px)' }, 340],
  fade: () => [{ opacity: 0 }, 600],
};
function enter(node) {
  if (still.matches || node.nodeType !== 1) return;
  const turn = {};
  for (const e of [...(node.dataset.enter ? [node] : []), ...node.querySelectorAll('[data-enter]')]) {
    const kind = e.dataset.enter, n = turn[kind] = (turn[kind] ?? -1) + 1;
    if (n > 40) continue;
    const [from, duration, easing = EASE] = ENTER[kind]();
    e.animate([from, {}], { duration, easing, delay: Math.min(n * (kind === 'rise' ? 50 : 18), 360), fill: 'backwards' });
  }
}
// Changes the page into the given HTML while keeping elements that stay, so that transitions,
// focus, typing and scrolling survive an update.
function morph(old, fresh) {
  const wanted = new Set([...fresh.children].map(c => c.dataset.key).filter(Boolean)), keyed = new Map();
  for (const c of [...old.children]) if (c.dataset.key) wanted.has(c.dataset.key) ? keyed.set(c.dataset.key, c) : c.remove();
  let cur = old.firstChild;
  for (const n of [...fresh.childNodes]) {
    const key = n.dataset?.key;
    let m = key ? keyed.get(key) : cur && !cur.dataset?.key ? cur : null;
    if (m && m.nodeName !== n.nodeName) m = null;
    if (!m) { old.insertBefore(n, cur); enter(n); continue; }
    if (m === cur) cur = cur.nextSibling; else old.insertBefore(m, cur);
    patch(m, n);
  }
  while (cur) { const next = cur.nextSibling; cur.remove(); cur = next; }
}
function patch(m, n) {
  if (m.nodeType !== 1) { if (m.data !== n.data) m.data = n.data; return; }
  const live = m.hasAttribute('data-live'); // drawn by script: its size, width and children stay
  for (const a of [...m.attributes]) if (!live && !n.hasAttribute(a.name) && !(m.nodeName === 'IMG' && a.name === 'class')) m.removeAttribute(a.name);
  for (const a of n.attributes) if (m.getAttribute(a.name) !== a.value) m.setAttribute(a.name, a.value);
  if (m.nodeName === 'INPUT' && m !== document.activeElement) m.value = n.value;
  if (m.nodeName === 'OPTION') m.selected = n.hasAttribute('selected');
  if (!live) morph(m, n);
}
function show(html) {
  const t = document.createElement('template');
  t.innerHTML = html;
  morph($('#main'), t.content);
}
// Tiles glide to their new places after sorting or searching.
function glide(change) {
  if (still.matches) return change();
  const was = new Map();
  for (const e of document.querySelectorAll('.tile')) {
    const r = e.getBoundingClientRect();
    if (r.bottom > 0 && r.top < innerHeight) was.set(e, r);
  }
  change();
  for (const [e, a] of was) {
    if (!e.isConnected) continue;
    const b = e.getBoundingClientRect(), x = a.left - b.left, y = a.top - b.top;
    if (x || y) e.animate([{ transform: `translate(${x}px,${y}px)` }, { transform: 'none' }], { duration: 320, easing: EASE });
  }
}

/* ---------- artwork ---------- */
const badArt = new Set(); // artwork that isn't there; don't ask again
const hue = id => { let h = 7; for (const c of String(id)) h = (h * 31 + c.charCodeAt(0)) % 360; return h; };
function art(src, id, name) {
  const h = hue(id);
  return `<span class="art" style="background:linear-gradient(160deg,hsl(${h} 46% 44%),hsl(${(h + 45) % 360} 48% 18%))"><span class="blank">${esc(name)}</span>${badArt.has(src) ? '' : `<img src="${esc(src)}" alt="" loading="lazy" draggable="false">`}</span>`;
}
// Wide artwork for cards; when a game has none, the upright cover is used.
function wide(kind, id, name, local) {
  const a = local ? `/api/hero/${id}` : `/api/package-hero/${kind}`, b = local ? `/api/cover/${id}` : `/api/package-cover/${kind}`;
  return `<span class="wide">${art(badArt.has(a) ? b : a, id, name)}</span>`;
}
const heroSrc = (set, id, local) => { const a = local ? `/api/hero/${id}` : `/api/package-hero/${set}`; return badArt.has(a) ? (local ? `/api/cover/${id}` : `/api/package-cover/${set}`) : a; };

// Every card takes its colours from the game's artwork: a dark tint behind the text and the most
// vivid colour for the bar and the glow.
const looks = new Map();
function look(src, id) {
  const c = looks.get(src) || (badArt.has(src) ? palette([[hue(id), .5, 1]]) : null);
  return c ? ` style="${c}"` : '';
}
function palette(found) {
  if (!found.length) return '--tint:#2c2c33;--tint2:#212126;--bar-bg:#45454d;--btn:#4a4a52;--ink:#cfd0d6;--accent:#d6d6dc;--accent2:#fff;--accent-soft:#3a3a3e';
  const [h] = found[0], [v] = found[1] || found[0], hs = (x, s, l) => `hsl(${Math.round(x)} ${s}% ${l}%)`;
  return `--tint:${hs(h, 40, 17)};--tint2:${hs(h, 24, 13)};--bar-bg:${hs(h, 18, 29)};--btn:${hs(h, 20, 32)};--accent-soft:${hs(h, 30, 28)};--accent:${hs(v, 94, 52)};--accent2:${hs(v + 14, 84, 62)};--ink:${hs(v, 92, 76)}`;
}
function readColours(img) {
  const src = img.getAttribute('src');
  if (looks.has(src) || !img.naturalWidth) return;
  const n = 36, c = document.createElement('canvas');
  c.width = c.height = n;
  const x = c.getContext('2d', { willReadFrequently: true });
  x.drawImage(img, 0, 0, n, n);
  const d = x.getImageData(0, 0, n, n).data, area = new Float64Array(24), vivid = new Float64Array(24), sx = new Float64Array(24), sy = new Float64Array(24);
  let all = 0;
  for (let i = 0; i < d.length; i += 4) {
    const r = d[i] / 255, g = d[i + 1] / 255, b = d[i + 2] / 255, hi = Math.max(r, g, b), lo = Math.min(r, g, b), k = hi - lo;
    if (k < .08) continue;
    let h = hi === r ? (g - b) / k : hi === g ? 2 + (b - r) / k : 4 + (r - g) / k;
    h = (h * 60 + 360) % 360;
    const s = k / hi, q = Math.floor(h / 15) % 24, w = k;
    area[q] += w; vivid[q] += w * s * s * hi; all += w;
    sx[q] += w * Math.cos(h * Math.PI / 180); sy[q] += w * Math.sin(h * Math.PI / 180);
  }
  const top = a => a.reduce((m, v, i) => v > a[m] ? i : m, 0), mean = q => (Math.atan2(sy[q], sx[q]) * 180 / Math.PI + 360) % 360;
  looks.set(src, palette(all < n * n * .012 ? [] : [[mean(top(area))], [mean(top(vivid))]]));
  return true;
}
let recolour;
document.addEventListener('load', e => {
  if (e.target.tagName !== 'IMG') return;
  e.target.classList.add('on');
  if (e.target.closest('.art') && readColours(e.target)) { // the cards pick the new colours up together
    clearTimeout(recolour);
    recolour = setTimeout(() => { shape = ''; if (S.jobView) jobRender(); else render(); }, 40);
  }
}, true);
document.addEventListener('error', e => {
  if (e.target.tagName !== 'IMG' || e.target.id === 'foot-art') return;
  badArt.add(e.target.getAttribute('src'));
  const hero = e.target.closest('.wide');
  e.target.remove();
  if (hero) { shape = ''; if (S.jobView) jobRender(); else render(); }
}, true);

/* ---------- state ---------- */
const S = {
  tab: 'send', games: [], libraries: [], launcher: '', settings: {}, version: '',
  drives: [], packages: [], allDrives: false,
  picked: new Set(), pickedDrives: [], touchedDrives: false, packs: new Set(), touchedPacks: false, library: '',
  query: '', sort: 'name', job: null, jobView: false, loaded: false,
};
const driveId = d => d.path + '|' + d.serial;
const driveName = d => `${d.label || T.noLabel} (${short(d.path)})`;
const short = p => /^[A-Z]:\\$/i.test(p) ? p.slice(0, 2) : p;
const active = j => j && !['done', 'error', 'cancelled'].includes(j.state);

let measureTimer;
async function loadState(fresh) {
  const r = await (await fetch('/api/state' + (fresh ? '?fresh=1' : ''))).json();
  Object.assign(S, { games: r.games, libraries: r.libraries, launcher: r.launcher, settings: r.settings, version: r.version, loaded: true });
  clearTimeout(measureTimer);
  if (r.measuring) measureTimer = setTimeout(() => loadState().then(() => { if (!S.jobView) render(); }).catch(() => {}), 900);
  LANG = r.settings.lang || (/^pl/i.test(navigator.language) ? 'pl' : 'en');
  T = TEXT[LANG];
  document.documentElement.lang = LANG;
  for (const id of [...S.picked]) if (!S.games.some(g => g.appid === id && usable(g))) S.picked.delete(id);
  if (!S.libraries.some(l => l.path === S.library && l.writable)) S.library = S.libraries.find(l => l.writable)?.path || '';
}
let lastDrives = '';
async function loadDrives(force) {
  const text = await (await fetch('/api/drives' + (S.allDrives ? '?all=1' : ''))).text();
  if (text === lastDrives && !force) return;
  lastDrives = text;
  const r = JSON.parse(text);
  S.drives = r.drives; S.packages = r.packages;
  S.pickedDrives = S.pickedDrives.filter(id => S.drives.some(d => driveId(d) === id));
  if (!S.touchedDrives) { // with one or two sticks plugged in the choice is obvious
    const ext = S.drives.filter(d => d.external);
    S.pickedDrives = ext.length <= 2 ? ext.map(driveId) : [];
  }
  for (const s of [...S.packs]) if (!S.packages.some(p => p.set === s)) S.packs.delete(s);
  if (!S.touchedPacks) S.packs = new Set(S.packages.filter(p => (p.complete || S.packages.length === 1) && !installed(p)).map(p => p.set));
  if (S.jobView) jobDrives(); else render();
}
const usable = g => g.complete;
const folderOf = p => p.replace(/[\\/][^\\/]*$/, '') || p;
const home = p => S.libraries.find(l => folderOf(installed(p)?.dir || '').toLowerCase() === l.path.toLowerCase())?.path || S.library;
const installed = p => S.games.find(g => g.appid === p.appid);
function save(patch) {
  Object.assign(S.settings, patch);
  return post('/api/settings', S.settings);
}

/* ---------- frame ---------- */
function frame() {
  for (const b of document.querySelectorAll('.tabs button')) {
    const html = icon(b.dataset.tab) + `<span>${T[b.dataset.tab]}</span>`;
    if (b.dataset.html !== html) { b.dataset.html = html; b.innerHTML = html; }
    b.setAttribute('aria-selected', String(!S.jobView && S.tab === b.dataset.tab));
  }
  $('#lang').innerHTML = icon('globe') + `<span>${T.langName}</span>`;
  $('#units').title = T.units;
  $('#units').setAttribute('aria-label', T.unitsShort);
  $('#units').setAttribute('aria-checked', String(!!S.settings.bytes));
  $('#folder').title = T.folder;
  $('#folder').hidden = !S.library;
  $('#folder').innerHTML = icon('folder') + `<span>${esc(S.library)}</span>`;
  $('#version').textContent = 'Epic Carry On ' + S.version;
  footJob();
  tabPill();
}
function tabPill() {
  const t = $('.tabs [aria-selected=true]'), l = $('#tab-pill');
  l.style.opacity = t ? 1 : 0;
  if (t) { l.style.width = t.offsetWidth + 'px'; l.style.transform = `translateX(${t.offsetLeft}px)`; }
  if (!l.classList.contains('on')) requestAnimationFrame(() => l.classList.add('on')); // no slide on start-up
}
document.fonts?.ready.then(tabPill);
const phase = j => j.state === 'paused' ? T.paused : j.state === 'needDrive' ? T.waiting : j.state === 'done' ? T.copied : j.state === 'error' ? T.failed : j.state === 'cancelled' ? T.cancelled
  : j.state === 'finishing' || j.state === 'close' ? T.finishing : j.state === 'preparing' ? T.preparing : checking(j) ? T.phaseCheck : j.kind === 'send' ? T.phaseCopy : T.phaseInstall;
// The small progress in the middle of the bottom bar, as long as its page is not open.
function footJob() {
  const f = $('#foot-job'), j = S.job;
  f.hidden = S.jobView || !j;
  if (f.hidden) return;
  const g = j.games[j.current], src = g && (j.kind !== 'send' && g.set ? `/api/package-cover/${g.set}` : `/api/cover/${g.appid}`);
  f.title = T.showJob;
  if (src && $('#foot-art').getAttribute('src') !== src) $('#foot-art').setAttribute('src', src);
  $('#foot-what').textContent = phase(j);
  $('#foot-pct').textContent = active(j) || j.state === 'done' ? pct(j) + '%' : '';
  f.querySelector('.line i').style.width = share(j) * 100 + '%';
}
// Copying and the check after it share one bar.
const share = j => j.state === 'done' ? 1 : !j.total ? 0
  : j.kind === 'verify' ? j.checked / j.total : j.verify ? (j.done + j.checked) / (2 * j.total) : j.done / j.total;
const pct = j => j.state === 'done' ? 100 : Math.min(99, Math.floor(share(j) * 100));

function render() {
  frame();
  if (S.jobView || !S.loaded) return;
  show(!S.launcher
    ? `<div class="content" data-key="none"><div class="empty" data-enter="rise">${icon('game', 1.5)}<h2>${T.noEpic}</h2><p>${T.noEpicHint}</p><button class="btn blue" data-do="refresh">${icon('refresh')}${T.refresh}</button></div></div>`
    : S.tab === 'send' ? sendView() : receiveView());
}
const empty = (h, p, extra = '', pic = 'game') => `<div class="empty" data-key="empty" data-enter="rise">${icon(pic, 1.5)}<h2>${h}</h2><p>${p}</p>${extra}</div>`;
const toggle = (key, on, label, hint) => `<button class="switch" role="switch" aria-checked="${on}" data-do="toggle" data-id="${key}" data-key="t-${key}"><span>${label}<small>${hint}</small></span><i></i></button>`;

/* ---------- send ---------- */
// Mirrors the engine: a game goes whole onto the fullest drive that can take it, otherwise it
// fills the selected drives one after another.
function plan(games, drives) {
  const room = drives.map(d => Math.max(0, d.free - RESERVE)), used = drives.map(() => 0);
  let missing = 0, parts = 1;
  for (const g of games) {
    const fit = room.map((r, i) => [r, i]).filter(([r]) => r > g.size * 1.00002).sort((a, b) => a[0] - b[0])[0];
    if (fit) { room[fit[1]] -= g.size; used[fit[1]] += g.size; continue; }
    let left = g.size, n = 0;
    for (let i = 0; i < room.length && left > 0; i++) {
      if (room[i] < 32 * 2 ** 20) continue;
      const x = Math.min(room[i], left);
      room[i] -= x; used[i] += x; left -= x; n++;
    }
    missing += left;
    parts = Math.max(parts, n);
  }
  return { used, missing, parts };
}
const bytesOf = g => Math.max(0, g.size); // unknown while it is being measured
const capacity = (d, use = 0) => `<span class="cap"><i class="used" style="width:${((d.total - d.free) / d.total * 100).toFixed(2)}%"></i>${use ? `<i class="plan" style="width:${(Math.min(use, d.free) / d.total * 100).toFixed(2)}%"></i>` : ''}</span>`;
const room = d => `${T.free}: ${size(d.free)} ${T.of} ${size(d.total)}`;
function sendView() {
  const q = S.query.trim().toLocaleLowerCase(LANG);
  let games = S.games.filter(g => !q || g.name.toLocaleLowerCase(LANG).includes(q));
  games = [...games].sort(S.sort === 'size' ? (a, b) => b.size - a.size : (a, b) => a.name.localeCompare(b.name, LANG));
  const tiles = games.map(g => {
    const src = `/api/cover/${g.appid}`, on = S.picked.has(g.appid), note = !g.complete ? T.incomplete : '';
    return `<button class="tile" data-enter="tile" data-do="game" data-id="${esc(g.appid)}" data-key="g-${esc(g.appid)}" aria-pressed="${on}" ${usable(g) ? '' : 'aria-disabled="true"'} title="${esc(g.name)}"${look(src, g.appid)}>
      ${art(src, g.appid, g.name).slice(0, -7)}<span class="tick">${icon('check', 3)}</span><span class="do">${icon(on ? 'check' : 'plus', 2.5)}${on ? T.chosen : T.choose1}</span></span>
      <span class="name">${esc(g.name)}</span><span class="meta ${note ? 'warn' : ''}">${note || (g.size < 0 ? T.measuring : size(g.size))}</span></button>`;
  }).join('');
  const picked = S.games.filter(g => S.picked.has(g.appid));
  const total = picked.reduce((a, g) => a + bytesOf(g), 0);
  const drives = S.pickedDrives.map(id => S.drives.find(d => driveId(d) === id)).filter(Boolean);
  const p = plan(picked.map(g => ({ size: bytesOf(g) })), drives);
  const cards = S.drives.map(d => {
    const at = S.pickedDrives.indexOf(driveId(d)), use = at < 0 ? 0 : p.used[at];
    return `<button class="card" data-enter="card" data-do="drive" data-id="${esc(driveId(d))}" data-key="d-${esc(driveId(d))}" aria-pressed="${at >= 0}">
      <span class="row">${icon(d.external ? 'usb' : 'disk')}<span class="name">${esc(driveName(d))}</span>${at >= 0 && drives.length > 1 ? `<span class="num">${at + 1}</span>` : ''}</span>
      <span class="meta"><span>${room(d)}</span>${use ? `<em>+${size(use)}</em>` : ''}</span>${capacity(d, use)}</button>`;
  }).join('');
  let hint = '', cls = '';
  if (!picked.length) hint = T.pickGames;
  else if (!drives.length) hint = T.pickDrive;
  else if (picked.some(g => g.size < 0)) hint = T.measuring;
  else if (p.missing > 0) { hint = T.lacks(size(p.missing)); cls = 'warn'; }
  else { hint = p.parts > 1 ? T.splits(p.parts) : T.fits; cls = 'ok'; }
  return `<section class="content" data-key="send" data-enter="page">
    <div class="tools"><h1>${T.gamesTitle}</h1><label class="find">${icon('search')}<input id="q" type="search" placeholder="${T.search}" aria-label="${T.search}" value="${esc(S.query)}" spellcheck="false"></label><span class="sep"></span>
      <button class="round" data-do="refresh" title="${T.refresh}" aria-label="${T.refresh}">${icon('refresh')}</button>
      <span class="pick">${icon('sort')}<select id="sort" aria-label="${T.sort}" title="${T.sort}"><option value="name" ${S.sort === 'name' ? 'selected' : ''}>${T.sortName}</option><option value="size" ${S.sort === 'size' ? 'selected' : ''}>${T.sortSize}</option></select></span></div>
    <div class="scroll" style="display:flex;flex-direction:column">${tiles ? `<div class="grid" data-key="grid">${tiles}</div>` : S.games.length ? empty(T.noMatch, '', '', 'search') : empty(T.noGames, T.noGamesHint)}</div></section>
  <aside class="side" data-key="side-send" data-enter="side"><div class="side-scroll">
      <section class="box"><h2>${T.drives}</h2><div>${cards || empty(T.noDrives, T.noDrivesHint, '', 'usb')}${allLink()}</div></section>
      <section class="box"><h2>${T.options}</h2><div>${toggle('verify', S.settings.verify, T.verify, T.verifyHint)}${toggle('compress', S.settings.compress, T.compress, T.compressHint)}${toggle('withApp', S.settings.withApp, T.withApp, T.withAppHint)}</div></section></div>
    <div class="cta"><div class="sum"><span>${T.selected}: ${count(picked.length, T.games)}</span><b>${size(total)}</b></div>
      <p class="hint ${cls}">${hint}</p>
      <button class="btn big blue" data-do="send" data-key="cta" ${picked.length && drives.length ? '' : 'disabled'}>${icon('send')}${T.go}</button></div></aside>`;
}
const allLink = () => `<button class="link" data-do="all" data-key="all">${S.allDrives ? T.hideDrives : T.allDrives}</button>`;

/* ---------- receive ---------- */
function receiveView() {
  const rows = S.packages.map(p => {
    const on = S.packs.has(p.set), have = installed(p);
    const chips = [
      ...p.parts.map(x => ({ n: x.n, html: `<span class="chip">${T.part} ${x.n}: ${esc(x.label || T.noLabel)} (${esc(short(x.drive))})</span>` })),
      ...p.missing.map(n => ({ n, html: `<span class="chip miss">${T.part} ${n}: ${T.missing}</span>` })),
    ].sort((a, b) => a.n - b.n).map(c => c.html).join('');
    return `<div class="pack-row" data-key="row-${p.set}" data-enter="rise"><button class="pack" data-do="pack" data-id="${p.set}" data-key="p-${p.set}" aria-pressed="${on}"${look(heroSrc(p.set, p.appid), p.appid)}>
      ${wide(p.set, p.appid, p.name)}
      <span class="body"><span class="title">${esc(p.name)}</span>
        <span class="meta">${size(p.size)} · ${count(p.files, T.files)}${have ? ` · ${T.here} (${have.version === p.version ? T.sameBuild : T.otherBuild})` : ''}</span>
        <span class="chips">${p.complete ? `<span class="chip good">${T.ready}</span>` : ''}${chips}</span></span>
      <span class="tick">${icon('check', 3)}</span></button>
      <div class="pack-acts"><button class="sq" data-do="verify" data-id="${p.set}" data-key="v-${p.set}" title="${T.checkTitle}" aria-label="${T.checkTitle}: ${esc(p.name)}">${icon('shield')}</button>
      <button class="sq" data-do="trash" data-id="${p.set}" title="${T.remove}" aria-label="${T.remove}: ${esc(p.name)}">${icon('trash')}</button></div></div>`;
  }).join('');
  const picked = S.packages.filter(p => S.packs.has(p.set));
  const need = {};
  for (const p of picked) { const l = home(p); need[l] = (need[l] || 0) + p.size; }
  const total = picked.reduce((a, p) => a + p.size, 0);
  const libs = S.libraries.map(l => {
    const n = need[l.path] || 0;
    return `<button class="card" role="radio" data-do="library" data-id="${esc(l.path)}" data-key="l-${esc(l.path)}" aria-checked="${l.path === S.library}" title="${esc(l.path)}" ${l.writable ? '' : 'disabled'}>
      <span class="row">${icon('disk')}<span class="name">${esc(l.path)}</span></span>
      <span class="meta"><span>${l.writable ? room(l) : T.noWrite}</span>${n ? `<em>+${size(n)}</em>` : ''}</span>${capacity(l, n)}</button>`;
  }).join('');
  const short_ = Math.max(0, ...S.libraries.map(l => (need[l.path] || 0) + (need[l.path] ? 100 * 2 ** 20 : 0) - l.free));
  let hint = '', cls = '';
  if (!picked.length) hint = S.packages.length ? T.pickPacks : '';
  else if (!S.library) { hint = T.err.no_folder; cls = 'warn'; }
  else if (short_ > 0) { hint = T.noSpace(size(short_)); cls = 'warn'; }
  else if (picked.some(p => !p.complete)) { hint = T.notReady; cls = 'warn'; }
  else { hint = T.fits; cls = 'ok'; }
  return `<section class="content" data-key="receive" data-enter="page"><div class="tools"><h1>${T.packsTitle}</h1><button class="round" data-do="refresh" title="${T.refresh}" aria-label="${T.refresh}">${icon('refresh')}</button></div>
    <div class="scroll" style="display:flex;flex-direction:column">${rows ? `<div data-key="rows">${rows}</div>${S.allDrives ? `<div data-key="hide">${allLink()}</div>` : ''}` : empty(T.noPacks, T.noPacksHint, allLink(), 'usb')}</div></section>
  <aside class="side" data-key="side-receive" data-enter="side"><div class="side-scroll">
      <section class="box" role="radiogroup" aria-label="${T.target}"><h2>${T.target}</h2><div><div class="edit"><p title="${esc(S.library)}">${esc(S.library || '—')}</p><button class="btn" data-do="folder">${T.edit}</button></div>${libs}</div></section>
      <section class="box"><h2>${T.options}</h2><div>${toggle('restart', S.settings.restart, T.restart, T.restartHint)}${toggle('delete', S.settings.delete, T.del, T.delHint)}</div></section></div>
    <div class="cta"><div class="sum"><span>${T.selected}: ${count(picked.length, T.games)}</span><b>${size(total)}</b></div>
      <p class="hint ${cls}">${hint}</p>
      <button class="btn big blue" data-do="receive" data-key="cta" ${picked.length && S.library && !(short_ > 0) ? '' : 'disabled'}>${icon('receive')}${T.install}</button></div></aside>`;
}

/* ---------- transfer ---------- */
let shape = '', lines = { read: [], write: [] }, lastSample = 0, queue = [], shown = [], tail = '', tickTimer;
function jobRender() {
  const j = S.job;
  if (!j) return;
  // The skeleton is rebuilt only when the stage changes; numbers are updated in place.
  const key = [j.id, j.state, j.canSkip, j.current, j.part, j.drive, j.reason, j.canFree, j.restart, (j.manual || []).length, LANG, j.games.map(g => g.state + g.parts.length + g.size).join()].join('|');
  if (key !== shape) { shape = key; jobSkeleton(j); }
  jobNumbers(j);
}
const moving = j => ['copying', 'verifying'].includes(j.state);
function jobSkeleton(j) {
  const g = j.games[j.current] || { appid: '0', name: '', parts: [] };
  const local = j.kind === 'send', src = heroSrc(g.set, g.appid, local);
  const where = j.drive ? `${j.label || T.noLabel} (${short(j.drive)})` : '';
  const ended = !active(j), many = j.games.length > 1, clean = j.state === 'done' && !j.verdict?.list.length && !j.manual;
  const part = j.part > 1 || g.parts.length ? `, ${T.part.toLocaleLowerCase(LANG)} ${j.part}` : '';
  const what = {
    preparing: T.preparing, paused: T.paused, finishing: j.reason === 'confirm' ? T.confirm : T.finishing, close: T.finishing, needDrive: T.waiting,
    verifying: `${T.verifying} ${where}${part}`, copying: `${local ? T.copyTo : T.copyFrom} ${where}${part}`,
    done: `${j.kind === 'verify' ? T.doneCheck : j.kind === 'receive' ? T.doneRecv : j.verified ? T.doneSendOk : T.doneSend} ${T.doneIn} ${time(j.elapsed)}`, error: T.failed, cancelled: T.cancelled,
  }[j.state];
  const title = ended && many && j.state !== 'error' ? count(j.games.length, T.games) : g.name;
  const btn = (act, pic, label) => `<button class="sq" data-do="${act}" data-key="a-${act}" title="${label}" aria-label="${label}">${icon(pic, 2.3)}</button>`;
  const acts = ended ? '' : `${moving(j) ? btn('pause', 'pause', T.pause) : j.state === 'paused' ? btn('resume', 'play', T.resume) : ''}${j.canSkip || j.state === 'finishing' ? '' : btn('cancel', 'x', T.stop)}`;
  const flow = !ended && !['needDrive', 'close'].includes(j.state);
  show(`<section class="job" data-key="job" data-enter="side"${look(src, g.appid)}>
    <div class="job-top" data-key="top"><h1>${{ send: T.titleSend, receive: T.titleReceive, verify: T.titleVerify }[j.kind]}</h1>${ended ? `<button class="btn" data-do="dismiss" data-key="back">${icon('back')}${T.back}</button>` : j.canSkip ? `<button class="btn" data-do="skip" data-key="skip">${T.skipCheck}</button>` : ''}</div>
    <div class="cols" data-key="cols"><div data-key="left">
      <div class="dl ${moving(j) ? 'run' : ''} ${clean ? 'ok' : ''}" data-key="dl" data-enter="rise">${wide(g.set, g.appid, g.name, local)}<div class="dl-in">
        <p class="t">${esc(title)}</p>
        <div class="mid"><div class="bar ${moving(j) ? 'run ' : ''}${!ended && j.verify ? 'two ' : ''}${clean ? 'full' : flow && j.state !== 'paused' ? '' : 'hold'}" role="progressbar" aria-valuemin="0" aria-valuemax="100"><i data-key="fill" data-live></i></div>${acts ? `<div class="acts">${acts}</div>` : ''}</div>
        <p class="st"><b>${esc(what)}</b><span id="n-pct"></span><span id="n-eta"></span></p>
        <div class="nums">${j.kind === 'verify' || checking(j) || (j.state === 'done' && j.verify) ? '' : `<span>${icon('down')}<b>${T.readBytes}</b><span id="n-read"></span></span>`}${j.kind === 'verify' ? '' : `<span>${icon('disk')}<b>${T.wroteBytes}</b><span id="n-wrote"></span></span>`}${checking(j) || (j.state === 'done' && j.verify) ? `<span>${icon('shield')}<b>${T.checkedBytes}</b><span id="n-checked"></span></span>` : ''}</div>
      </div></div>
      <div class="asks" data-key="ask-${j.state}-${j.reason || ''}" data-enter="rise">${j.state === 'error' ? note('bad', 'alert', `<p>${esc(T.err[j.error] || T.err.other)}</p>${j.detail ? `<p class="detail">${esc(j.detail)}</p>` : ''}`) : ''}${ask(j)}</div>
      ${flow ? `<section class="box logs" data-key="logs" data-enter="rise"><h2>${checking(j) ? T.filesCheck : T.filesPanel}<span id="n-files"></span></h2><ol class="ticker" id="ticker" data-key="ticker" data-live aria-hidden="true"></ol></section>` : ''}
      ${many ? `<section class="box queue" data-key="queue" data-enter="rise"><h2>${count(j.games.length, T.games)}</h2><ul>${j.games.map(x => `<li class="${x.state}">${art(j.kind !== 'send' ? `/api/package-cover/${x.set}` : `/api/cover/${x.appid}`, x.appid, x.name)}<div><p class="qt">${esc(x.name)}</p><p class="m">${size(x.size)} · ${{ done: T.copied, bad: T.bad, active: phase(j) }[x.state] || T.queued}</p></div></li>`).join('')}</ul></section>` : ''}
    </div>
    <aside data-key="right"><section class="box" data-key="rates" data-enter="rise"><h2>${checking(j) ? T.speedCheck : T.speedCopy}</h2><div>
        <div class="rate"><div><h3>${icon('down')}${T.read}</h3><p id="n-rate-read">—</p></div><canvas id="g-read" data-key="g-read" data-live aria-hidden="true"></canvas></div>
        ${j.kind === 'verify' ? '' : `<div class="rate"><div><h3>${icon('disk')}${T.write}</h3><p id="n-rate-write">—</p></div><canvas id="g-write" data-key="g-write" data-live aria-hidden="true"></canvas></div>`}
        <p class="peak"><span>${T.peak}</span><span id="n-peak">—</span></p></div></section>
      <section class="box" data-key="disks" data-enter="rise"><h2>${T.space}</h2><div id="disks" data-key="disklist" data-live></div></section></aside></div></section>`);
  if (!$('#ticker')?.children.length) for (const n of shown.splice(0)) addLine(n, false);
  jobDrives();
}
const note = (kind, pic, html) => `<div class="ask ${kind}">${icon(pic)}<div>${html}</div></div>`;
function ask(j) {
  const g = j.games[j.current];
  if (j.state === 'needDrive' && j.kind === 'send') {
    return note('warn', 'usb', `<h2>${T.needSend}</h2><p>${esc(T.needSendHint(size(j.total - j.done), j.part, g.name))}</p><div class="list" id="pick"></div>`);
  }
  if (j.state === 'needDrive') {
    return note('warn', 'usb', `<h2>${T.needRecv(j.part)}</h2><p>${T.needRecvHint}</p>
      ${j.canFree ? `<div class="extra"><div><b>${T.oneStick}</b><p>${T.oneStickHint}</p></div><button class="btn" data-do="free">${T.freeStick}</button></div>` : ''}`);
  }
  if (j.state === 'close') {
    const [h, p] = { game: [T.closeGame, T.closeGameHint], download: [T.closeDownload, T.closeDownloadHint], manual: [T.closeManual, T.closeManualHint] }[j.reason] || [T.closing, T.closingHint];
    return note(j.reason === 'epic' ? '' : 'warn', j.reason === 'epic' ? 'info' : 'alert', `<h2>${h}</h2><p>${p}</p>${j.reason === 'epic' ? '' : `<div class="acts">${j.reason === 'download' ? `<button class="btn blue" data-do="force">${T.closeNow}</button>` : ''}<button class="btn" data-do="skip">${T.skip}</button></div>`}`);
  }
  if (j.state !== 'done') return '';
  if (j.kind === 'verify') return verdict(j.verdict, j);
  if (j.kind === 'receive') {
    const kept = j.kept ? note('', 'info', `<p>${T.keptNote}</p>${j.kept.map(k => `<p class="detail">${esc(k)}</p>`).join('')}`) : '';
    if (j.manual) return note('warn', 'alert', `<h2>${T.manual}</h2><p>${T.manualHint}</p><ol class="steps"><li>${T.manual1}</li><li>${esc(T.manual2(folderOf(j.manual[0])))}</li><li>${T.manual3}</li></ol>${j.manual.map(m => `<p class="detail">${esc(m)}</p>`).join('')}`) + kept;
    return note('good', 'check', `<p>${j.restart ? T.recvNoRestart : S.settings.restart ? T.recvNote : T.recvStart}</p>
      ${j.restart ? `<div class="acts"><button class="btn blue" data-do="restart">${T.restartNow}</button></div>` : ''}`) + kept;
  }
  const byDrive = new Map();
  for (const x of j.games) for (const p of x.parts) {
    const k = `${p.label || T.noLabel} (${short(p.drive)})`;
    byDrive.set(k, [...(byDrive.get(k) || []), x.name + (x.parts.length > 1 ? ` (${T.part.toLocaleLowerCase(LANG)} ${p.n})` : '')]);
  }
  const text = j.verified ? T.sentOk : j.verify ? T.sentUnchecked : '';
  return `${text ? note(j.verified ? 'good' : 'warn', j.verified ? 'shield' : 'alert', `<p>${text}</p>`) : ''}${j.skipped ? note('warn', 'alert', `<p>${T.skippedNote(j.skipped)}</p>`) : ''}
    ${note('', 'info', `<h2>${T.nextTitle}</h2><ol class="steps"><li>${byDrive.size > 1 ? T.next1b : T.next1}</li><li>${S.settings.withApp ? T.next2 : T.next2b}</li><li>${T.next3}</li></ol><div class="where">${[...byDrive].map(([d, n]) => `<div><b>${esc(d)}</b>: ${n.map(esc).join(', ')}</div>`).join('')}</div>`)}`;
}
function verdict(v, j) {
  const n = count(j.fileTotal, T.files), bad = v.damaged + v.changed + v.missing;
  const list = v.list.length ? `<ul class="diff">${v.list.map(x => `<li><span>${esc(x.path.replaceAll('/', '\\'))}</span><em>${T.why[x.why]}</em></li>`).join('')}${bad > v.list.length ? `<li>${T.andMore(bad - v.list.length)}</li>` : ''}</ul>` : '';
  const extra = v.extra ? `<p>${T.extra(v.extra)}</p>` : '';
  if (v.damaged) return note('bad', 'alert', `<h2>${T.damagedTitle}</h2><p>${T.damagedNote(count(v.damaged, T.files))}</p>${list}`);
  if (bad) return note('warn', 'alert', `<h2>${T.changedTitle}</h2><p>${T.changedNote}</p>${list}${extra}`);
  return note('good', 'shield', `<p>${v.compared ? T.allSame(n) : T.onlySums(n)}</p>${extra}`);
}
function jobDrives() {
  const j = S.job, box = $('#pick'), disks = $('#disks');
  if (!j) return;
  if (disks) {
    const to = j.kind === 'receive' ? S.libraries.find(l => l.path === j.library) : null;
    const rows = [...(to ? [{ key: to.path, name: to.path, d: to, on: true }] : []),
      ...S.drives.filter(d => d.external || d.path === j.drive).map(d => ({ key: driveId(d), name: driveName(d), d, on: !to && d.path === j.drive }))];
    const t = document.createElement('template');
    t.innerHTML = rows.map(r => `<div class="disk ${r.on ? 'to' : ''}" data-key="${esc(r.key)}"><p><b title="${esc(r.name)}">${esc(r.name)}</b><span>${room(r.d)}</span></p>${capacity(r.d)}</div>`).join('');
    morph(disks, t.content);
  }
  if (!box) return;
  const need = Math.min(32 * 2 ** 20, j.needLeft || 0) + 24 * 2 ** 20;
  box.innerHTML = S.drives.filter(d => !d.system).map(d => {
    const ok = d.free >= need;
    return `<button class="card" data-do="give" data-id="${esc(d.path)}" ${ok ? '' : 'disabled'}><span class="row">${icon(d.external ? 'usb' : 'disk')}<span class="name">${esc(driveName(d))}</span><span>${ok ? T.use : ''}</span></span>
      <span class="meta"><span>${T.free}: ${size(d.free)}</span>${ok ? '' : `<span>${T.full}</span>`}</span>${capacity(d)}</button>`;
  }).join('') || `<p>${T.noDrives}</p>`;
}
const checking = j => j.kind === 'verify' || j.state === 'verifying' || (j.state === 'paused' && j.verify && j.done >= j.total);
function jobNumbers(j) {
  const put = (id, v) => { const e = $(id); if (e && e.textContent !== v) e.textContent = v; };
  const end = j.state === 'done', on = moving(j), check = checking(j), send = j.kind === 'send';
  put('#n-pct', j.total && !['error', 'cancelled'].includes(j.state) ? pct(j) + '%' : '');
  put('#n-eta', on && j.eta ? time(j.eta) : '');
  // On the way out data is packed before it is written; on the way in it is packed when it is read.
  put('#n-read', send ? progress(end ? j.total : j.done, j.total) : size(j.stored));
  put('#n-wrote', send ? size(j.stored) : progress(end ? j.total : j.done, j.total));
  put('#n-checked', progress(end && (j.verified || j.kind === 'verify') ? j.total : j.checked, j.total));
  const bar = $('.bar');
  if (bar) { bar.firstElementChild.style.width = share(j) * 100 + '%'; bar.setAttribute('aria-valuenow', pct(j)); }
  const read = !on ? 0 : check || send ? j.speed : j.wire, write = !on || check ? 0 : send ? j.wire : j.speed;
  put('#n-rate-read', active(j) ? speed(read) : '—');
  put('#n-rate-write', active(j) ? speed(write) : '—');
  put('#n-peak', j.peak ? speed(j.peak) : '—');
  put('#n-files', j.fileTotal ? j.state === 'preparing' ? count(j.fileTotal, T.files) : `${(check ? j.checkedFiles : j.files).toLocaleString(LANG)} / ${j.fileTotal.toLocaleString(LANG)}` : '');
  feed(j.recent);
  const now = performance.now();
  if (active(j) && j.state !== 'preparing' && now - lastSample > SAMPLE) {
    lastSample = now;
    lines.read.push(read); lines.write.push(write);
    for (const l of Object.values(lines)) if (l.length > 200) l.shift();
  }
  if (active(j)) graphRun(); else graphs();
}
// File names roll upwards; the bottom one is being copied now.
function feed(names) {
  let i = names.lastIndexOf(tail);
  for (const n of names.slice(i + 1)) if (n !== tail) { queue.push(n); tail = n; }
  if (queue.length > 5) queue.splice(0, queue.length - 5);
  if (!tickTimer) tickTimer = setInterval(() => {
    if (!queue.length) { clearInterval(tickTimer); tickTimer = null; return; }
    addLine(queue.shift(), true);
  }, 110);
}
function addLine(path, roll) {
  shown = [...shown, path].slice(-5);
  const t = $('#ticker');
  if (!t) return;
  const cut = path.lastIndexOf('/') + 1, li = document.createElement('li');
  li.innerHTML = `<span class="dir">${esc(path.slice(0, cut).replaceAll('/', '\\'))}</span><span class="file">${esc(path.slice(cut))}</span>`;
  if (roll) li.className = 'in';
  t.append(li);
  while (t.children.length > 6) t.firstChild.remove();
  void li.offsetWidth;
  li.className = '';
  [...t.children].reverse().forEach((e, i) => e.style.setProperty('--i', i));
}
const SAMPLE = 500, POINTS = 46;
const scale = { read: 0, write: 0 };
let graphOn = false;
function graphs() { graph('read', '#7270f6'); graph('write', '#fe54ba'); }
// A thin line over a soft glow. It scrolls with time, and new points slide in from the right.
function graph(name, colour) {
  const c = $('#g-' + name);
  if (!c) return;
  const r = devicePixelRatio || 1, w = c.clientWidth, h = c.clientHeight;
  if (!w || !h) return;
  if (c.width !== Math.round(w * r) || c.height !== Math.round(h * r)) { c.width = Math.round(w * r); c.height = Math.round(h * r); }
  const x = c.getContext('2d'), data = lines[name].slice(-POINTS - 1);
  x.setTransform(r, 0, 0, r, 0, 0);
  x.clearRect(0, 0, w, h);
  if (!data.length) data.push(0);
  const live = active(S.job) && !still.matches, t = live ? Math.min(1, (performance.now() - lastSample) / SAMPLE) : 1;
  const step = w / (POINTS - 1), top = Math.max(1, ...data) * 1.06;
  scale[name] = !scale[name] || !live ? top : scale[name] + (top - scale[name]) * .1; // the scale eases, too
  const y = v => h - 2 - Math.min(1, v / scale[name]) * (h - 5), at = i => w - (data.length - 1 - i) * step + (1 - t) * step;
  const pts = data.map((v, i) => [at(i), y(v)]);
  if (pts[0][0] > 0) pts.unshift([pts[0][0], h - 2]);
  x.beginPath();
  pts.forEach(([a, b], i) => i ? x.lineTo(a, b) : x.moveTo(a, b));
  x.lineWidth = 1.8; x.lineJoin = 'round'; x.strokeStyle = colour; x.stroke();
  x.lineTo(pts.at(-1)[0], h); x.lineTo(pts[0][0], h); x.closePath();
  const g = x.createLinearGradient(0, 0, 0, h);
  g.addColorStop(0, colour + '5c'); g.addColorStop(1, colour + '00');
  x.fillStyle = g; x.fill();
}
// Runs at 30 frames a second, and only while a transfer is going on and visible.
function graphRun() {
  if (graphOn) return;
  if (still.matches) return graphs();
  graphOn = true;
  let last = 0;
  const frame = now => {
    if (!S.jobView || !$('#g-read') || !active(S.job)) { graphOn = false; graphs(); return; }
    if (now - last > 32) { last = now; graphs(); }
    requestAnimationFrame(frame);
  };
  requestAnimationFrame(frame);
}
addEventListener('resize', () => { tabPill(); if (S.jobView) graphs(); });

function openJob() { S.jobView = true; shape = ''; frame(); jobRender(); }
function onJob(j) {
  const before = S.job;
  S.job = j;
  if (j && (!before || before.id !== j.id)) { lines = { read: [], write: [] }; scale.read = scale.write = 0; queue = []; shown = []; tail = ''; lastSample = 0; openJob(); return; }
  if (!j) { if (S.jobView) { S.jobView = false; render(); } footJob(); return; }
  if (before && active(before) && !active(j)) {
    if (j.state === 'done' && j.kind === 'send') S.picked.clear(); // keep the choice after a failure
    loadState().then(() => { loadDrives(true); if (S.jobView) { shape = ''; frame(); jobRender(); } });
  }
  if (S.jobView) jobRender(); else footJob();
}
function listen() {
  const es = new EventSource('/api/events');
  es.onmessage = e => onJob(JSON.parse(e.data));
}

/* ---------- actions ---------- */
const toggleIn = (set, v) => { set.has(v) ? set.delete(v) : set.add(v); };
const ACT = {
  game(id, el) { if (el.getAttribute('aria-disabled') === 'true') return toast(el.querySelector('.meta').textContent); toggleIn(S.picked, id); render(); },
  drive(id) {
    S.touchedDrives = true;
    S.pickedDrives = S.pickedDrives.includes(id) ? S.pickedDrives.filter(x => x !== id) : [...S.pickedDrives, id];
    render();
  },
  pack(id) { S.touchedPacks = true; toggleIn(S.packs, id); render(); },
  library(id) { S.library = id; render(); },
  toggle(id) { save({ [id]: !S.settings[id] }); render(); },
  all() { S.allDrives = !S.allDrives; return loadDrives(true); }, // hidden disks also lose their selection
  async refresh(_, el) {
    el?.firstElementChild.animate([{ transform: 'none' }, { transform: 'rotate(360deg)' }], { duration: still.matches ? 0 : 650, easing: 'cubic-bezier(.4,.1,.3,1)' });
    badArt.clear(); looks.clear(); await loadState(true); await loadDrives(true);
  },
  async folder() {
    const { path } = await post('/api/pick-folder');
    if (!path) return;
    const old = S.settings.folder, same = l => l.path.toLowerCase() === path.replace(/(.)[\\/]+$/, (m, c) => c === ':' ? m : c).toLowerCase();
    await save({ folder: path });
    await loadState();
    const l = S.libraries.find(same);
    if (l && !l.writable) { await save({ folder: old }); await loadState(); toast(T.wrongFolder); } else if (l) S.library = l.path;
    frame(); render();
  },
  async send() {
    const drives = S.pickedDrives.map(id => S.drives.find(d => driveId(d) === id)?.path).filter(Boolean);
    await post('/api/send', { appids: [...S.picked], drives, compress: S.settings.compress, withApp: S.settings.withApp, verify: S.settings.verify });
  },
  async receive() {
    await post('/api/receive', { sets: [...S.packs], library: S.library, restart: S.settings.restart, delete: S.settings.delete });
    S.touchedPacks = false;
  },
  verify: id => post('/api/verify', { set: id }),
  async trash(id) {
    const p = S.packages.find(x => x.set === id);
    if (p && await modal({ title: T.removeQ(p.name), text: T.removeNote, yes: T.yesRemove, no: T.cancel, danger: true })) {
      await post('/api/package/delete', { set: id });
      loadDrives(true);
    }
  },
  pause: () => post('/api/job/pause'),
  resume: () => post('/api/job/resume'),
  skip: () => post('/api/job/skip'),
  force: () => post('/api/job/force'),
  async cancel() {
    if (await modal({ title: T.stopQ, text: stopText(), yes: T.yesStop, no: T.keep, danger: true })) post('/api/job/cancel');
  },
  give: path => post('/api/job/drive', { path }),
  async free() { await post('/api/job/free'); toast(T.freed); loadDrives(true); },
  dismiss: () => post('/api/job/dismiss'),
  async restart(_, el) { el.disabled = true; await post('/api/launcher/restart'); },
};
document.addEventListener('click', e => {
  const b = e.target.closest('[data-do]');
  if (b && !b.disabled) Promise.resolve(ACT[b.dataset.do](b.dataset.id, b)).catch(() => {});
});
document.addEventListener('input', e => {
  if (e.target.id === 'q') { S.query = e.target.value; glide(render); }
  if (e.target.id === 'sort') { S.sort = e.target.value; glide(render); }
});
document.addEventListener('contextmenu', e => e.preventDefault());
document.addEventListener('keydown', e => { if (e.key === 'F5' || (e.ctrlKey && e.key === 'r')) { e.preventDefault(); if (!S.jobView) ACT.refresh(); } });
$('.tabs').addEventListener('click', e => {
  const b = e.target.closest('[data-tab]');
  if (!b) return;
  pageFrom = b.dataset.tab === 'receive' ? 1 : -1;
  S.tab = b.dataset.tab; S.jobView = false;
  render();
  loadState().then(() => loadDrives(true));
});
$('#folder').onclick = () => ACT.folder().catch(() => {});
$('#foot-job').onclick = openJob;
$('#units').onclick = () => {
  save({ bytes: !S.settings.bytes }).catch(() => {});
  frame();
  if (S.jobView && S.job) jobNumbers(S.job);
};
$('#lang').onclick = () => {
  LANG = LANG === 'pl' ? 'en' : 'pl'; T = TEXT[LANG];
  document.documentElement.lang = LANG;
  save({ lang: LANG });
  frame(); shape = '';
  if (S.jobView) jobRender(); else render();
};
// Called by the window when someone closes it during a transfer.
const stopText = () => S.job?.kind === 'verify' || S.job?.canSkip ? T.stopCheck : S.job?.kind === 'send' ? T.stopSend : T.stopReceive;
window.askQuit = async () => {
  if ($('#modal').open) return;
  if (!await modal({ title: T.quitQ, text: stopText(), yes: T.yesQuit, no: T.keep, danger: true })) return;
  toast(T.quitting);
  await post('/api/job/cancel');
  const t = setInterval(() => { if (!active(S.job)) { clearInterval(t); window.nativeQuit?.(); } }, 200);
};

(async () => {
  await loadState();
  render();
  await loadDrives(true);
  if (!S.games.length && S.packages.length) { S.tab = 'receive'; render(); }
  listen();
  setInterval(() => loadDrives().catch(() => {}), 1500);
})();
