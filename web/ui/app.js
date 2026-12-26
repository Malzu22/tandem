'use strict';
/* Tandem's interface on the computer. */

// ---- small helpers ----
const $ = s => document.querySelector(s);
function h(tag, props, ...kids) {
  const [name, ...cls] = tag.split('.');
  const el = document.createElement(name || 'div');
  if (cls.length) el.className = cls.join(' ');
  if (props instanceof Node || typeof props === 'string' || Array.isArray(props)) { kids.unshift(props); props = null; }
  for (const [k, v] of Object.entries(props || {})) {
    if (v == null || v === false) continue;
    if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
    else if (k === 'style') el.style.cssText = v;
    else if (k in el && typeof v !== 'string' && k !== 'list') el[k] = v;
    else el.setAttribute(k, v === true ? '' : v);
  }
  for (const c of kids.flat(3)) if (c != null && c !== false) el.append(c);
  return el;
}
function icon(name) {
  const s = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  const u = document.createElementNS('http://www.w3.org/2000/svg', 'use');
  u.setAttribute('href', 'icons.svg#' + name);
  s.setAttribute('aria-hidden', 'true');
  s.append(u);
  return s;
}
const fill = (el, ...kids) => { el.replaceChildren(...kids.flat(3).filter(k => k != null && k !== false)); return el; };
const btn = (label, ic, onclick, cls = '', extra = {}) => h('button.btn' + (cls && '.' + cls.replace(/ /g, '.')), { onclick, type: 'button', ...extra }, ic && icon(ic), label);
const iconBtn = (title, ic, onclick, cls = '') => h('button.btn.icon' + (cls && '.' + cls), { onclick, title, 'aria-label': title, type: 'button' }, icon(ic));

const T = new Intl.DateTimeFormat([], { hour: 'numeric', minute: '2-digit' });
const DAY = new Intl.DateTimeFormat([], { weekday: 'long' });
const DATE = new Intl.DateTimeFormat([], { month: 'short', day: 'numeric' });
const FULL = new Intl.DateTimeFormat([], { month: 'long', day: 'numeric', year: 'numeric' });
const midnight = t => new Date(t).setHours(0, 0, 0, 0);
function dayName(t) {
  const d = Math.round((midnight(Date.now()) - midnight(t)) / 864e5);
  return d <= 0 ? 'Today' : d === 1 ? 'Yesterday' : d < 7 ? DAY.format(t) : new Date(t).getFullYear() === new Date().getFullYear() ? DATE.format(t) : FULL.format(t);
}
const when = t => midnight(t) === midnight(Date.now()) ? T.format(t) : dayName(t);
const clock = ms => { const s = Math.max(0, Math.floor(ms / 1000)), m = Math.floor(s / 60); return (m >= 60 ? Math.floor(m / 60) + ':' + String(m % 60).padStart(2, '0') : m) + ':' + String(s % 60).padStart(2, '0'); };
const bytes = n => n < 1e3 ? n + ' bytes' : n < 1e6 ? Math.round(n / 1e3) + ' KB' : n < 1e9 ? (n / 1e6).toFixed(n < 1e7 ? 1 : 0) + ' MB' : (n / 1e9).toFixed(1) + ' GB';
const digits = s => (s || '').replace(/[^\d+*#]/g, '');
const initials = n => (n || '').split(/\s+/).filter(Boolean).slice(0, 2).map(w => [...w][0]).join('').toUpperCase();
const faces = ['#1556a8', '#00744f', '#b5273c', '#7a4a28', '#0e7f8c', '#6d2e80', '#46566c'];
function face(name) {
  let n = 0; for (const c of name || '') n = (n * 31 + c.codePointAt(0)) >>> 0;
  const ok = /\p{L}/u.test(name || '');
  return h('div.face', { style: '--f:' + (ok ? faces[n % faces.length] : '#46566c') }, ok ? initials(name) : icon('person'));
}
const img = (kind, id, size, v) => `img/${kind}?` + new URLSearchParams({ d: dev?.id || '', id: String(id), s: size, v: v || '' });
const picture = (cls, src, alt = '') => h('img.' + cls, { src, alt, loading: 'lazy', draggable: false, onerror: e => { e.target.style.visibility = 'hidden'; } });

// ---- talking to Tandem ----
const problems = {
  offline: 'Your phone isn’t connected right now.',
  timeout: 'Your phone didn’t answer. Unlock it and try again.',
  'permission:sms': 'Turn on Texts in the Tandem app on your phone.',
  'permission:contacts': 'Turn on Contacts in the Tandem app on your phone.',
  'permission:calls': 'Turn on Calls in the Tandem app on your phone.',
  'permission:calllog': 'Turn on Calls in the Tandem app on your phone.',
  'permission:photos': 'Turn on Photos in the Tandem app on your phone.',
  'permission:notifs': 'Turn on Notifications in the Tandem app on your phone.',
  'permission:access': 'Turn on Screen control in the Tandem app on your phone.',
  tapphone: 'Tap the Tandem notification on your phone to open it.',
  gone: 'That isn’t on your phone any more.',
};
const explain = e => problems[e] || (e ? e[0].toUpperCase() + e.slice(1) + (/[.!?]$/.test(e) ? '' : '.') : 'That didn’t work.');
async function post(path, body) {
  let r;
  try { r = await fetch(path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body || {}) }); }
  catch { throw new Error('Tandem isn’t running on this computer any more. Open it again.'); }
  const j = await r.json().catch(() => ({}));
  if (!r.ok) throw Object.assign(new Error(explain(j.error)), { code: j.error });
  return j;
}
const act = (what, body) => post('do/' + what, body);
const ask = (method, body, d = dev) => d ? post(`phone/${encodeURIComponent(d.id)}/${method}`, body) : Promise.reject(new Error(problems.offline));
// for buttons: shows what went wrong instead of throwing
const attempt = async (p, done) => { try { const r = await p; if (done) toast(done); return r; } catch (e) { toast(e.message, true); return null; } };

function toast(text, bad) {
  const t = h('div.toast' + (bad ? '.bad' : ''), { dir: 'auto' }, text);
  $('#toasts').append(t);
  while ($('#toasts').children.length > 3) $('#toasts').firstChild.remove();
  setTimeout(() => t.remove(), bad ? 6500 : 3500);
}

let S = null, dev = null, ws, view = null, viewName = '', lost = false;
let chosen = store('device');
function store(k, v) { try { if (v === undefined) return localStorage.getItem(k); localStorage.setItem(k, v); } catch { return null; } }
const say = m => { if (ws?.readyState === 1) ws.send(JSON.stringify(m)); };
const input = p => dev && say({ t: 'input', device: dev.id, p });

function connect() {
  ws = new WebSocket(`ws://${location.host}/ws`);
  ws.onopen = () => { lost = false; focusState(); };
  ws.onmessage = e => {
    const m = JSON.parse(e.data);
    if (m.t === 'state') { S = m; update(); }
    else if (m.t === 'toast') toast(m.text);
    else if (m.t === 'notif') { if (m.device === dev?.id && viewName !== 'alerts' && viewName !== 'home') toast(`${m.n.title || m.n.app}: ${m.n.text}`); }
    else view?.event?.(m);
  };
  ws.onclose = () => {
    if (!lost) { lost = true; toast('Tandem was closed on this computer. Open it again from the Start menu or its icon.', true); }
    setTimeout(connect, 1500);
  };
}
const focusState = () => say({ t: 'focus', on: document.hasFocus() });
addEventListener('focus', focusState); addEventListener('blur', focusState);

// ---- the apps ----
const APPS = {
  phone: ['Phone', 'phone', '--green'], messages: ['Messages', 'messages', '--blue'], music: ['Music', 'music', '--red'], maps: ['Maps', 'maps', '#f6f8f5;color:#00744f'],
  photos: ['Photos', 'photos', '--brown'], alerts: ['Alerts', 'alerts', '--yellow;color:#14171c'], apps: ['Phone apps', 'apps', '--slate'], screen: ['Phone screen', 'screen', '--teal'],
  files: ['Files', 'files', '--orange;color:#1a1208'], clipboard: ['Clipboard', 'clipboard', '--purple'], ring: ['Find my phone', 'ring', '--pink'], settings: ['Settings', 'settings', '#667180'],
};
const colour = c => '--c:' + (c.startsWith('--') ? c.replace(/^(--\w+)/, 'var($1)') : c);
const sign = (key, badge) => h('span.sign', { style: colour(APPS[key][2]) }, icon(APPS[key][1]), badge ? h('b', String(badge > 99 ? '99+' : badge)) : null);
let recent = (store('recent') || 'messages,phone,screen').split(',').filter(k => APPS[k]);
const real = l => (l || []).filter(n => !n.ongoing);
const badges = k => !dev ? 0 : k === 'alerts' ? real(dev.notifs).length : k === 'messages' ? real(dev.notifs).filter(n => n.kind === 'msg').length : 0;

function go(name, arg) {
  if (name === 'ring') return ringPhone();
  if (view?.leave) view.leave();
  viewName = name;
  if (APPS[name] && name !== 'settings') {
    recent = [name, ...recent.filter(k => k !== name)].slice(0, 3);
    store('recent', recent.join());
  }
  view = VIEWS[name](arg);
  fill($('#main'), view.el);
  view.update?.();
  drawRail();
  view.el.querySelector('[data-focus]')?.focus();
}
async function ringPhone() {
  if (await attempt(ask('ring', { on: true }))) {
    const t = h('div.toast', 'Your phone is ringing. ', h('button.link', { onclick: () => { ask('ring', { on: false }).catch(() => {}); t.remove(); } }, 'Stop'));
    $('#toasts').append(t); setTimeout(() => t.remove(), 30000);
  }
}

function drawRail() {
  $('#clock').textContent = T.format(Date.now()).replace(/\s?[AP]M/i, '');
  const i = dev?.info, p = $('#power');
  fill(p, i?.battery != null && dev.online ? h('span', { title: dev.name }, i.charging ? icon('bolt') : null, i.battery + '%') : dev && !dev.online ? h('span', 'Offline') : null);
  const usable = recent.filter(k => dev && (dev.kind !== 'iphone' || k === 'files' || k === 'clipboard'));
  fill($('#recent'), usable.map(k => { const s = sign(k, badges(k)); return h('button', { title: APPS[k][0], 'aria-label': APPS[k][0], onclick: () => go(k) }, s); }));
  $('#homeBtn').style.visibility = viewName === 'home' ? 'hidden' : '';
}
$('#homeBtn').onclick = () => go('home');
setInterval(drawRail, 10000);

function update() {
  const before = dev?.id;
  dev = S.devices.find(d => d.id === chosen) || S.devices.find(d => d.online) || S.devices[0] || null;
  Scene.set(S.settings.appearance);
  if (!S.devices.length && viewName !== 'pair') return go('pair');
  if (viewName === 'pair' && view.paired && S.pairedAs && S.pairedAs !== view.paired.before) { chosen = S.pairedAs; store('device', chosen); dev = S.devices.find(d => d.id === chosen) || dev; toast(`${dev.name} is connected.`); return go('home'); }
  if (!viewName) return go('home');
  if (before !== dev?.id && viewName !== 'pair' && viewName !== 'settings') return go('home');
  drawRail(); drawCall();
  view.update?.();
}

// ---- home ----
const VIEWS = {};
VIEWS.home = () => {
  const phones = h('div.phones'), grid = h('div.grid'), glance = h('div.glance');
  const el = h('div.home', h('div.left', phones, grid), glance);
  let sig = '';
  return {
    el, update() {
      const now = JSON.stringify([S.devices.map(d => [d.id, d.name, d.online]), dev.id, dev.media, dev.notifs, dev.shared]);
      if (now === sig) return; sig = now;
      fill(phones, S.devices.map(d => h('button', { 'aria-pressed': String(d.id === dev.id), onclick: () => { chosen = d.id; store('device', d.id); update(); go('home'); } }, h('i' + (d.online ? '.on' : '')), d.name)),
        h('button', { onclick: () => go('pair'), title: 'Connect another phone' }, icon('plus'), S.devices.length > 1 ? null : 'Add a phone'));
      const iph = dev.kind === 'iphone';
      const keys = iph ? ['files', 'clipboard', 'settings'] : Object.keys(APPS);
      fill(grid, keys.map(k => h('button.tile', { onclick: () => go(k), disabled: !dev.online && !['settings', 'files', 'clipboard'].includes(k) }, sign(k, badges(k)), h('span', APPS[k][0]))));
      const cards = [];
      if (iph) {
        cards.push(h('div.card', h('h3', { style: 'font-size:20px;line-height:1.3' }, dev.online ? 'Your iPhone is on the Tandem page' : 'Open Tandem on your iPhone'),
          h('p', { style: 'margin-top:8px;color:var(--ink2)' }, dev.online ? 'Drop photos or files here and they show up there. Apple doesn’t let other apps pass on texts, calls or the screen.' : 'Open the page you saved in Safari. If you closed it, connect the phone again with a new code.')));
      } else if (!dev.online) {
        cards.push(h('div.card', h('h3', { style: 'font-size:20px;line-height:1.3' }, dev.name + ' isn’t connected'), h('p', { style: 'margin-top:8px;color:var(--ink2)' }, 'Put it on the same Wi‑Fi as this computer. It connects by itself, usually within a few seconds. If it doesn’t, open Tandem on the phone.')));
      } else {
        const nav = dev.notifs.find(n => n.kind === 'navigation');
        if (nav) cards.push(h('button.card.turn', { onclick: () => startScreen({ pkg: nav.pkg }) }, h('strong', nav.title), h('span', nav.text)));
        if (dev.media) cards.push(nowPlaying());
        for (const n of real(dev.notifs).slice(0, 4 - cards.length)) cards.push(h('button.card', { onclick: () => go('alerts', n.key) },
          h('div', { style: 'display:flex;gap:13px;align-items:flex-start' }, picture('app', img('icon', n.pkg, 96)),
            h('div', { style: 'min-width:0;flex:1' }, h('h3.cut', { dir: 'auto', style: 'font-size:18px;line-height:1.3' }, n.title || n.app), h('p.two', { dir: 'auto', style: 'color:var(--ink2);line-height:1.3;white-space:pre-line' }, n.text)))));
        if (!cards.length) cards.push(h('div.card', h('h3', { style: 'font-size:20px;line-height:1.3' }, 'All quiet'), h('p', { style: 'margin-top:6px;color:var(--ink2)' }, 'New messages, music and directions from your phone show up here.')));
      }
      fill(glance, cards);
    },
  };
};
const media = (cmd, pos) => attempt(ask('media.cmd', { cmd, pos }));
function controls(big) {
  const m = dev.media;
  return h('div.controls', h('button', { title: 'Previous', 'aria-label': 'Previous', onclick: () => media('prev') }, icon('prev')),
    h('button.main', { title: m.playing ? 'Pause' : 'Play', 'aria-label': m.playing ? 'Pause' : 'Play', onclick: () => media(m.playing ? 'pause' : 'play') }, icon(m.playing ? 'pause' : 'play')),
    h('button', { title: 'Next', 'aria-label': 'Next', onclick: () => media('next') }, icon('next')));
}
function nowPlaying() {
  const m = dev.media;
  return h('div.card.now', m.art ? picture('art', img('art', m.art, 200)) : h('div.art', { style: 'display:grid;place-items:center;font-size:34px' }, icon('music')),
    h('button', { style: 'text-align:left;min-width:0', onclick: () => go('music') }, h('h3.two', { dir: 'auto' }, m.title || m.app), h('p.cut', { dir: 'auto' }, m.artist || m.app)), controls());
}

function page(title, tools, ...body) {
  return h('section.page', { 'aria-label': title }, h('div.head', h('h1', title), h('div.sp'), tools), ...body);
}
const empty = (ic, title, text, ...more) => h('div.empty', icon(ic), h('h2', title), text && h('p', text), ...more);
const loading = () => empty('screen', 'Getting it from your phone', '');
function failed(e, again) { return empty('warning', e.message, '', again && btn('Try again', null, again)); }

// ---- phone calls ----
let contacts = null, contactsOf = '';
async function getContacts() {
  if (!contacts || contactsOf !== dev.id) { contactsOf = dev.id; contacts = await ask('contacts'); }
  return contacts;
}
VIEWS.phone = () => {
  let tab = 'recent', q = '', log = null;
  const list = h('div'), num = h('input', { placeholder: 'Number', 'aria-label': 'Number', oninput: () => {}, onkeydown: e => e.key === 'Enter' && dial(num.value) });
  const search = h('input', { placeholder: 'Search contacts', oninput: e => { q = e.target.value.toLowerCase(); tab = 'contacts'; draw(); } });
  const seg = h('div.seg', { style: 'width:100%;margin:10px 0' });
  const keys = [['1', ''], ['2', 'ABC'], ['3', 'DEF'], ['4', 'GHI'], ['5', 'JKL'], ['6', 'MNO'], ['7', 'PQRS'], ['8', 'TUV'], ['9', 'WXYZ'], ['*', ''], ['0', '+'], ['#', '']];
  const el = page('Phone', null, h('div.split', h('div', h('label.field', icon('search'), search), seg, list),
    h('div.pad', num, h('div.keys', keys.map(([k, s]) => h('button', { onclick: () => { num.value += k; num.focus(); } }, k, h('small', s)))),
      h('div', { style: 'display:flex;gap:12px' }, btn('Call', 'phone', () => dial(num.value), 'go'), iconBtn('Delete', 'erase', () => { num.value = num.value.slice(0, -1); })),
      h('p', { style: 'color:var(--ink2);text-align:center;max-width:36ch;font-size:16px' }, 'The call starts on your phone, and you talk on your phone or its headset.'))));
  const line = (name, number, sub, end, cls = '') => h('button.row' + cls, { onclick: () => { num.value = number; num.focus(); }, ondblclick: () => dial(number), title: 'Double-click to call' },
    face(name), h('div', h('h3.cut', { dir: 'auto' }, name || number), h('p.cut', sub)), end);
  async function draw() {
    fill(seg, ['recent', 'contacts'].map(t => h('button', { style: 'flex:1', 'aria-pressed': String(tab === t), onclick: () => { tab = t; if (t === 'recent') { q = search.value = ''; } draw(); } }, t === 'recent' ? 'Recent' : 'Contacts')));
    try {
      if (tab === 'recent') {
        if (!log) { fill(list, loading()); log = await ask('calls.log'); if (tab !== 'recent') return; }
        const word = { missed: 'Missed', in: 'Answered', out: 'You called', rejected: 'Declined' };
        fill(list, log.length ? log.map(c => line(c.name, c.number, (word[c.type] || 'Call') + (c.secs ? ', ' + clock(c.secs * 1000) : ''), h('div.end', when(c.date)), c.type === 'missed' ? '.miss' : '')) : empty('phone', 'No recent calls', ''));
      } else {
        if (!contacts) fill(list, loading());
        const all = await getContacts(); if (tab !== 'contacts') return;
        const hit = all.filter(c => !q || c.name.toLowerCase().includes(q) || (digits(q) && digits(c.number).includes(digits(q)))).slice(0, 300);
        fill(list, hit.length ? hit.map(c => line(c.name, c.number, `${c.type || 'Phone'}  ${c.number}`, c.starred ? h('div.end', icon('star')) : null)) : empty('person', q ? 'Nobody by that name' : 'No contacts', ''));
      }
    } catch (e) { fill(list, failed(e, () => { log = null; draw(); })); }
  }
  draw();
  let was = !!dev.call;
  return { el, update() { const on = !!dev.call; if (was && !on) { log = null; setTimeout(draw, 1500); } was = on; } };
};
async function dial(n) {
  if (!digits(n)) return toast('Type a number first.', true);
  await attempt(ask('call.dial', { number: digits(n) }), 'Calling on your phone');
}
function drawCall() {
  const bar = $('#callbar'), c = dev?.online && dev.call;
  bar.hidden = !c;
  if (!c) { bar.sig = ''; return; }
  const sig = JSON.stringify(c); if (bar.sig === sig) return; bar.sig = sig;
  const who = c.name || c.number || 'Unknown number', ringing = c.state === 'ringing';
  fill(bar, face(c.name), h('div', h('h2.cut', { dir: 'auto' }, who), h('p', { 'data-since': ringing ? '' : c.since || '' }, ringing ? 'Calling your phone' : 'On a call')),
    ringing ? btn('Answer', 'phone', () => attempt(ask('call.answer'), 'Talk on your phone'), 'go') : null,
    btn(ringing ? 'Decline' : 'Hang up', 'down', () => attempt(ask('call.end')), 'stop'));
}
setInterval(() => { const p = $('#callbar p'); if (p?.dataset.since) p.textContent = 'On a call, ' + clock(Date.now() - p.dataset.since); }, 1000);

// ---- texts ----
VIEWS.messages = arg => {
  let threads = null, open = null, lastLog = '', q = '';
  const list = h('div', { style: 'margin-top:10px' }), right = h('div.talk');
  const search = h('input', { placeholder: 'Search texts', oninput: e => { q = e.target.value.toLowerCase(); drawList(); } });
  const el = page('Messages', btn('New text', 'compose', () => compose()), h('div.split', h('div', h('label.field', icon('search'), search), list), right));
  const none = () => fill(right, empty('messages', 'Pick a conversation', 'Texts you send here go out from your phone, with your number.'));
  none();
  async function load() {
    try { threads = await ask('sms.threads'); drawList(); }
    catch (e) { fill(list, failed(e, load)); }
  }
  function drawList() {
    if (!threads) return fill(list, loading());
    const hit = threads.filter(t => !q || (t.name + ' ' + t.numbers.join(' ') + ' ' + t.snippet).toLowerCase().includes(q));
    fill(list, hit.length ? hit.map(t => h('button.row', { 'aria-current': String(open?.id === t.id), onclick: () => show(t) }, face(t.name),
      h('div', h('h3.cut', { dir: 'auto' }, t.name || t.numbers.join(', ')), h('p.cut', { dir: 'auto' }, t.snippet || 'Picture')),
      h('div.end', when(t.date), t.unread ? h('span.badge', String(t.unread)) : null))) : empty('messages', q ? 'Nothing found' : 'No texts yet', ''));
  }
  const log = h('div.log');
  async function show(t) {
    open = t; t.unread = 0; lastLog = ''; drawList();
    const box = h('textarea', { rows: 1, placeholder: 'Text message', dir: 'auto', oninput: grow, onkeydown: e => { if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); send(); } } });
    function grow() { box.style.height = 'auto'; box.style.height = box.scrollHeight + 'px'; }
    async function send() {
      const text = box.value.trim(); if (!text) return;
      box.value = ''; grow();
      if (await attempt(ask('sms.send', { number: t.numbers[0], text }))) setTimeout(loadLog, 400); else { box.value = text; grow(); }
    }
    fill(log, loading());
    fill(right, h('div.who', face(t.name), h('div', { style: 'flex:1;min-width:0' }, h('h2.cut', { dir: 'auto' }, t.name || t.numbers[0]), h('p.cut', { style: 'color:var(--ink2)' }, t.numbers.join(', '))),
      t.numbers.length === 1 ? iconBtn('Call', 'phone', () => dial(t.numbers[0])) : null), log,
      t.numbers.length === 1 ? h('div.write', h('div.field', box), iconBtn('Send', 'send', send, 'go'))
        : h('div.write', h('p', { style: 'flex:1;color:var(--ink2)' }, 'Group texts can be read here. To answer, open the group on your phone.'), btn('Open on phone', 'screen', () => startScreen({ sms: t.numbers }))));
    if (t.numbers.length === 1) box.focus();
    loadLog();
  }
  async function loadLog() {
    const t = open; if (!t || t.id == null) return;
    let l; try { l = await ask('sms.messages', { thread: t.id }); } catch (e) { return void (open === t && !lastLog && fill(log, failed(e, loadLog))); }
    if (open !== t) return;
    const sig = JSON.stringify(l); if (sig === lastLog) return;
    const end = !lastLog || log.scrollHeight - log.scrollTop - log.clientHeight < 90; lastLog = sig;
    let day = '';
    fill(log, l.map(m => {
      const d = dayName(m.date), out = [];
      if (d !== day) { day = d; out.push(h('div.day', d)); }
      out.push(h('div.msg' + (m.me ? '.me' : ''), { dir: 'auto', title: FULL.format(m.date) + ', ' + T.format(m.date) }, (m.parts || []).map(p => h('img', { src: img('part', p.id, 1000), alt: 'Picture', onclick: () => zoom(img('part', p.id, 2400)), onload: () => { if (end) log.scrollTop = 1e9; } })),
        m.from && t.numbers.length > 1 && !m.me ? h('small', m.from) : null, m.text || null, h('small', T.format(m.date) + (m.failed ? ', not sent' : m.pending ? ', sending' : ''))));
      return out;
    }));
    if (end) log.scrollTop = 1e9;
  }
  async function compose(to) {
    open = { id: null }; drawList();
    const hits = h('div', { style: 'flex:1;overflow:auto;padding:0 12px' });
    const who = h('input', { placeholder: 'Name or number', 'data-focus': true, oninput: find, onkeydown: e => { if (e.key === 'Enter' && digits(who.value).length > 2) start('', digits(who.value)); } });
    const start = (name, number) => { const old = threads?.find(t => t.numbers.length === 1 && digits(t.numbers[0]).slice(-9) === digits(number).slice(-9)); show(old || { id: null, name, numbers: [number], snippet: '', date: Date.now() }); if (!old) fill(log, empty('messages', name || number, 'Write the first text below.')); };
    async function find() {
      const v = who.value.toLowerCase(), all = await getContacts().catch(() => []);
      const l = all.filter(c => !v || c.name.toLowerCase().includes(v) || (digits(v) && digits(c.number).includes(digits(v)))).slice(0, 60);
      fill(hits, digits(who.value).length > 2 && !/\p{L}/u.test(who.value) ? h('button.row', { onclick: () => start('', digits(who.value)) }, face(''), h('div', h('h3', 'Text ' + who.value))) : null,
        l.map(c => h('button.row', { onclick: () => start(c.name, c.number) }, face(c.name), h('div', h('h3.cut', { dir: 'auto' }, c.name), h('p.cut', c.type + '  ' + c.number)))));
    }
    fill(right, h('div.who', h('label.field', { style: 'flex:1' }, icon('person'), who)), hits);
    if (to) who.value = to;
    who.focus(); find();
  }
  load();
  let t;
  return { el, event(m) { if (m.t === 'sms' && m.device === dev.id) { clearTimeout(t); t = setTimeout(async () => { await load(); if (open?.id == null && open?.numbers) { const f = threads?.find(x => x.numbers.length === 1 && digits(x.numbers[0]).slice(-9) === digits(open.numbers[0]).slice(-9)); if (f) open = f; } loadLog(); }, 300); } } };
};

// ---- music ----
VIEWS.music = () => {
  const el = page('Music', null, h('div', { style: 'flex:1;display:grid;min-height:0' })), body = el.lastChild;
  let sig = '', timer = 0;
  return {
    el, leave: () => clearInterval(timer), update() {
      const m = dev.media, i = dev.info || {}, now = JSON.stringify([m, i.volume]);
      if (now === sig) return; sig = now; clearInterval(timer);
      if (!m) return void fill(body, empty('music', 'Nothing is playing', 'Start a song, podcast or video on your phone and control it from here. The sound stays on the phone.', btn('Open an app', 'apps', () => go('apps'))));
      const at = () => Math.min(m.dur || 1e12, m.pos + (m.playing ? Date.now() - m.seen : 0));
      m.seen ||= Date.now();
      const left = h('span'), right = h('span', m.dur ? clock(m.dur) : ''), pos = h('input', { type: 'range', min: '0', max: String(m.dur || 0), 'aria-label': 'Position', oninput: () => { held = true; tick(); }, onchange: () => { held = false; media('seek', +pos.value); } });
      let held = false;
      const tick = () => { if (!held) pos.value = at(); left.textContent = clock(+pos.value); pos.style.setProperty('--v', (pos.value / (m.dur || 1) * 100) + '%'); };
      const vol = h('input', { type: 'range', min: '0', max: String(i.maxVolume || 15), 'aria-label': 'Volume', oninput: () => paint(), onchange: () => attempt(ask('volume.set', { v: +vol.value })) });
      vol.value = i.volume || 0; const paint = () => vol.style.setProperty('--v', (vol.value / (i.maxVolume || 15) * 100) + '%'); paint();
      fill(body, h('div.player', m.art ? picture('art', img('art', m.art, 700)) : h('div.art', { style: 'display:grid;place-items:center;font-size:120px;color:var(--ink2)' }, icon('music')),
        h('div', { style: 'min-width:0' }, h('h2', { dir: 'auto' }, m.title || m.app), h('p.by', { dir: 'auto' }, m.artist || m.app), controls(), m.dur ? [pos, h('div.times', left, right)] : null, h('div.vol', { style: 'margin-top:20px' }, icon('volume'), vol))));
      if (m.dur) { tick(); timer = setInterval(tick, 500); }
    },
  };
};

// ---- maps ----
VIEWS.maps = () => {
  const to = h('input', { placeholder: 'Address or place', 'data-focus': true, 'aria-label': 'Where to', onkeydown: e => e.key === 'Enter' && start('drive') });
  const start = mode => { const q = to.value.trim(); if (!q && mode) return toast('Type where you’re going first.', true); if (q) remember(q); startScreen({ maps: { q, mode } }); };
  const past = () => { try { return JSON.parse(store('places') || '[]'); } catch { return []; } };
  const remember = q => store('places', JSON.stringify([q, ...past().filter(x => x !== q)].slice(0, 8)));
  const box = h('div', { style: 'max-width:680px;margin:0 auto;width:100%' });
  let sig = null;
  return {
    el: page('Maps', btn('Open the map', 'screen', () => start('')), h('div.body', box)), update() {
      const nav = dev.notifs.find(n => n.kind === 'navigation'), now = JSON.stringify(nav || 0);
      if (now === sig) return; sig = now;
      fill(box, nav ? h('div.card.turn', { style: 'margin-bottom:20px;box-shadow:none' }, h('strong', nav.title), h('span', nav.text)) : null,
        h('label.field', { style: 'min-height:66px;font-size:21px;margin-top:10px' }, icon('maps'), to),
        h('div', { style: 'display:flex;gap:11px;margin:15px 0 24px;flex-wrap:wrap' }, btn('Start directions', 'maps', () => start('drive'), 'go'), btn('Show on map', null, () => start('show'))),
        past().map(p => h('button.row', { onclick: () => { to.value = p; to.focus(); } }, h('div.face', icon('maps')), h('div', h('h3.cut', { dir: 'auto' }, p)))),
        past().length ? null : h('p', { style: 'color:var(--ink2)' }, 'Directions open in Google Maps on your phone. You see the map here, and the voice comes from the phone.'));
    },
  };
};

// ---- photos ----
VIEWS.photos = () => {
  let items = [], more = true, busy = false, picking = false, picked = new Set(), day = '';
  const grid = h('div.shots'), tools = h('div', { style: 'display:flex;gap:10px' }), foot = h('div', { style: 'height:60px' });
  const body = h('div.body', { onscroll: () => { if (body.scrollTop + body.clientHeight > body.scrollHeight - 900) load(); } }, grid, foot);
  const bar = () => fill(tools, picking ? [btn(`Save ${picked.size || ''} to laptop`, 'save', saveAll, 'go', { disabled: !picked.size }), btn('Cancel', null, () => { picking = false; picked.clear(); bar(); marks(); })] : btn('Select', 'check', () => { picking = true; bar(); marks(); }));
  const marks = () => grid.querySelectorAll('button').forEach(b => { b.setAttribute('aria-pressed', String(picked.has(b.dataset.id))); b.querySelector('.tick').hidden = !picking; });
  async function saveAll() {
    const ids = [...picked]; picking = false; picked.clear(); bar(); marks();
    toast(`Saving ${ids.length} to your laptop`);
    for (const id of ids) if (!await attempt(ask('photo.get', { id }))) return;
  }
  async function load() {
    if (busy || !more) return; busy = true;
    try {
      const l = await ask('photos', { offset: items.length, limit: 90 });
      more = l.length === 90; items = items.concat(l);
      if (!items.length) fill(grid, h('div', { style: 'grid-column:1/-1' }, empty('photos', 'No photos on this phone', '')));
      for (const p of l) {
        const d = dayName(p.date); if (d !== day) { day = d; grid.append(h('h2', d)); }
        grid.append(h('button', { 'data-id': p.id, 'aria-pressed': 'false', title: p.name, onclick: () => { if (picking) { picked.has(p.id) ? picked.delete(p.id) : picked.add(p.id); bar(); marks(); } else viewer(items, items.indexOf(p)); } },
          h('img', { src: img('thumb', p.id, 320, p.date), alt: '', loading: 'lazy' }), p.video ? h('span.len', clock(p.secs * 1000)) : null, h('span.tick', { hidden: !picking }, icon('check'))));
      }
    } catch (e) { if (!items.length) fill(grid, h('div', { style: 'grid-column:1/-1' }, failed(e, () => { fill(grid); load(); }))); else toast(e.message, true); more = !!items.length && more; }
    busy = false;
  }
  bar(); load();
  return { el: page('Photos', tools, body), event(m) { if (m.t === 'photos' && !picking && body.scrollTop < 50) { items = []; more = true; day = ''; fill(grid); load(); } } };
};
function viewer(items, i) {
  const pic = h('img', { alt: '' }), name = h('b', { style: 'flex:1' }), stage = h('div.stage', pic);
  const show = n => { i = Math.max(0, Math.min(items.length - 1, n)); const p = items[i]; pic.src = img(p.video ? 'thumb' : 'photo', p.id, 1800, p.date); name.textContent = `${dayName(p.date)}, ${T.format(p.date)}` + (p.video ? '. Save the video to play it.' : ''); };
  const close = () => { v.remove(); removeEventListener('keydown', keys, true); };
  const keys = e => { const f = { Escape: close, ArrowLeft: () => show(i - 1), ArrowRight: () => show(i + 1) }[e.key]; if (f) { e.preventDefault(); e.stopPropagation(); f(); } };
  const v = h('div.viewer', h('div.bar', name, btn('Save to laptop', 'save', () => attempt(ask('photo.get', { id: items[i].id }), 'Saving to your laptop'), 'go'), iconBtn('Close', 'x', close)), stage,
    h('button.side', { style: 'left:16px', 'aria-label': 'Newer', onclick: () => show(i - 1) }, icon('back')), h('button.side', { style: 'right:16px', 'aria-label': 'Older', onclick: () => show(i + 1) }, icon('right')));
  addEventListener('keydown', keys, true); document.body.append(v); show(i);
}
function zoom(src) {
  const close = () => { v.remove(); removeEventListener('keydown', key, true); }, key = e => { if (e.key === 'Escape') { e.stopPropagation(); close(); } };
  const v = h('div.viewer', { onclick: close }, h('div.bar', h('span', { style: 'flex:1' }), iconBtn('Close', 'x', close)), h('div.stage', { style: 'padding-bottom:30px' }, h('img', { src, alt: '' })));
  addEventListener('keydown', key, true); document.body.append(v);
}

// ---- notifications ----
VIEWS.alerts = key => {
  const list = h('div.notes'); let sig = '', replying = key || null;
  const draft = {};
  const el = page('Alerts', btn('Clear all', null, () => attempt(ask('notif.clear'))), h('div.body', list));
  const me = {
    el, update(force) {
      const l = real(dev.notifs), now = JSON.stringify(l);
      if (now === sig && !force) return; sig = now;
      el.querySelector('.head .btn').disabled = !l.length;
      if (dev.info && !dev.info.caps?.notifs) return void fill(list, empty('alerts', 'Notifications are off', 'Open Tandem on your phone and turn on Notifications to see and answer them here.'));
      const had = document.activeElement?.dataset?.reply;
      fill(list, l.length ? l.map(n => {
        const acts = n.actions || [], rep = acts.find(a => a.reply), open = rep && replying === n.key;
        const send = async () => { const t = draft[n.key]?.trim(); if (!t) return; if (await attempt(ask('notif.action', { key: n.key, i: rep.i, text: t }), 'Sent')) { delete draft[n.key]; replying = null; me.update(true); } };
        const box = open && h('input', { placeholder: 'Reply to ' + (n.title || n.app), dir: 'auto', 'data-reply': n.key, oninput: e => { draft[n.key] = e.target.value; }, onkeydown: e => e.key === 'Enter' && send() });
        if (box) { box.value = draft[n.key] || ''; if (had === n.key || !had) setTimeout(() => box.focus()); }
        return h('article.note', picture('app', img('icon', n.pkg, 96)), h('div', { style: 'min-width:0' }, h('div.meta', `${n.app}, ${when(n.time)}`), h('h3', { dir: 'auto' }, n.title || n.app)),
          h('button.close', { title: 'Dismiss', 'aria-label': 'Dismiss', onclick: () => attempt(ask('notif.dismiss', { key: n.key })) }, icon('x')),
          h('div.text', { dir: 'auto' }, n.text),
          h('div.acts', open ? [h('div.field', box), btn('Send', 'send', send, 'go small')] : null,
            acts.filter(a => !(a.reply && open)).map(a => btn(a.title, null, () => { if (a.reply) { replying = n.key; me.update(true); } else attempt(ask('notif.action', { key: n.key, i: a.i })); }, 'small')),
            btn('Open on phone', 'screen', () => startScreen({ notif: n.key }), 'small')));
      }) : empty('alerts', 'No notifications', 'When your phone gets one, it shows up here and in Windows.'));
    },
  };
  return me;
};

// ---- the phone's apps ----
VIEWS.apps = () => {
  let all = null, q = '';
  const grid = h('div.appgrid'), body = h('div.body', grid);
  const search = h('input', { placeholder: 'Search apps', 'data-focus': true, oninput: e => { q = e.target.value.toLowerCase(); draw(); }, onkeydown: e => { if (e.key === 'Enter') grid.querySelector('button')?.click(); } });
  function draw() {
    const l = all.filter(a => a.name.toLowerCase().includes(q));
    fill(grid, l.map(a => h('button', { onclick: () => startScreen({ pkg: a.pkg }), title: `Open ${a.name}` }, picture('app', img('icon', a.pkg, 144)), h('span.cut', { dir: 'auto' }, a.name))));
    if (!l.length) fill(grid, h('div', { style: 'grid-column:1/-1' }, empty('apps', 'No app by that name', '')));
  }
  (async function load() {
    fill(grid, h('div', { style: 'grid-column:1/-1' }, loading()));
    try { all = await ask('apps'); draw(); } catch (e) { fill(grid, h('div', { style: 'grid-column:1/-1' }, failed(e, load))); }
  })();
  return { el: page('Phone apps', h('label.field', { style: 'width:260px' }, icon('search'), search), body) };
};

// ---- the phone's screen ----
async function startScreen(what = {}) {
  if (viewName !== 'screen') go('screen', what); else view.open(what);
}
VIEWS.screen = what => {
  const cv = h('canvas', { tabIndex: 0, width: 540, height: 1170, 'aria-label': 'Your phone’s screen' }), cx = cv.getContext('2d', { alpha: false });
  const stage = h('div.mirror'), nav = n => input({ k: 'nav', nav: n });
  const tools = h('div.tools', [['Back', 'back', 'back'], ['Home', 'circle', 'home'], ['Open apps', 'recents', 'recents'], ['Notifications', 'shade', 'shade'], ['Lock', 'lock', 'lock']].map(([t, ic, n]) => h('button', { title: t, 'aria-label': t, onclick: () => { nav(n); cv.focus(); } }, icon(ic))));
  const el = page('Phone screen', [iconBtn('Full screen', 'full', () => document.fullscreenElement ? document.exitFullscreen() : document.documentElement.requestFullscreen()), btn('Stop sharing', null, () => { attempt(ask('mirror.stop')); go('home'); })], stage);
  let sock, dec, setup, live = false, gone = false, shown = '', waitKey = true, asked = 0;

  function show(state) {
    if (shown === state) return; shown = state;
    if (state === 'live') { fill(stage, h('div.device', cv), tools); cv.focus({ preventScroll: true }); }
    else if (state === 'waiting') fill(stage, empty('screen', 'Say yes on your phone', 'Your phone is asking to share its screen. Choose the whole screen, then tap Start. Android asks this every time.'));
    else if (state === 'error') fill(stage, empty('warning', me.why, '', btn('Try again', null, () => me.open({}), 'go')));
    else fill(stage, empty('screen', 'See and use your phone here', '', btn('Show my phone’s screen', 'screen', () => me.open({}), 'go')));
  }
  function decode(buf) {
    const b = new Uint8Array(buf), flag = b[0], data = b.subarray(9);
    if (flag & 1) {
      for (let i = 0; i + 7 < data.length; i++) if (!data[i] && !data[i + 1] && data[i + 2] === 1 && (data[i + 3] & 31) === 7) {
        const codec = 'avc1.' + [4, 5, 6].map(k => data[i + k].toString(16).padStart(2, '0')).join('');
        if (dec && dec.state !== 'closed') dec.close();
        dec = new VideoDecoder({ output: paint, error: e => { console.warn('video', e.message); waitKey = true; if (setup) decode(setup); } });
        dec.configure({ codec, optimizeForLatency: true }); waitKey = true; setup = buf;
        return;
      }
      return;
    }
    if (!dec || dec.state !== 'configured' || (waitKey && !(flag & 2))) return;
    if (dec.decodeQueueSize > 8 && !(flag & 2)) { waitKey = true; return; } // behind: jump to the next full picture
    waitKey = false;
    dec.decode(new EncodedVideoChunk({ type: flag & 2 ? 'key' : 'delta', timestamp: Number(new DataView(buf).getBigUint64(1)), data }));
  }
  function paint(f) {
    if (cv.width !== f.displayWidth || cv.height !== f.displayHeight) { cv.width = f.displayWidth; cv.height = f.displayHeight; }
    cx.drawImage(f, 0, 0); f.close(); me.frames++;
    if (!live) { live = true; show('live'); }
  }
  function watch() {
    if (sock || gone) return;
    sock = new WebSocket(`ws://${location.host}/video?d=${encodeURIComponent(dev.id)}`); sock.binaryType = 'arraybuffer';
    sock.onmessage = e => { try { decode(e.data); } catch (x) { console.warn('video', x.message); waitKey = true; } };
    sock.onclose = () => { sock = null; live = false; if (!gone && dev?.mirror?.state === 'on') setTimeout(watch, 600); };
  }
  // mouse as a finger
  let down = false, next = null;
  const at = e => { const r = cv.getBoundingClientRect(); return { x: Math.max(0, Math.min(1, (e.clientX - r.left) / r.width)), y: Math.max(0, Math.min(1, (e.clientY - r.top) / r.height)) }; };
  cv.onpointerdown = e => { if (e.button === 2 || e.button === 3) return nav('back'); if (e.button) return; cv.setPointerCapture(e.pointerId); cv.focus(); down = true; input({ k: 'down', ...at(e) }); };
  cv.onpointermove = e => { if (!down) return; if (!next) requestAnimationFrame(() => { if (down && next) input({ k: 'move', ...next }); next = null; }); next = at(e); };
  cv.onpointerup = cv.onpointercancel = e => { if (!down) return; down = false; next = null; input({ k: 'up', ...at(e) }); };
  cv.oncontextmenu = e => e.preventDefault();
  let wheel = 0, wt = 0;
  cv.addEventListener('wheel', e => { e.preventDefault(); wheel += e.deltaY; const p = at(e); if (!wt) wt = setTimeout(() => { input({ k: 'wheel', ...p, dy: wheel }); wheel = 0; wt = 0; }, 70); }, { passive: false });
  cv.onkeydown = e => {
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    e.stopPropagation();
    if (e.key === 'Escape') { e.preventDefault(); return nav('back'); }
    if (e.key.length === 1) { e.preventDefault(); input({ k: 'text', s: e.key }); }
    else if (['Backspace', 'Enter', 'ArrowLeft', 'ArrowRight', 'Delete'].includes(e.key)) { e.preventDefault(); input({ k: 'key', key: e.key }); }
  };
  const paste = e => { if (document.activeElement === cv) { e.preventDefault(); input({ k: 'text', s: e.clipboardData.getData('text') }); } };
  addEventListener('paste', paste);

  const me = {
    el, frames: 0, why: '',
    async open(w) {
      try {
        me.why = ''; asked = Date.now();
        if (dev.mirror?.state !== 'on') { show('waiting'); await ask('mirror.start', { size: 1280, fps: 60 }); }
        if (w.pkg) await ask('app.open', { pkg: w.pkg });
        if (w.maps) await ask('maps.open', w.maps);
        if (w.notif) await ask('notif.open', { key: w.notif });
        if (w.sms) await ask('sms.open', { numbers: w.sms });
        me.update();
      } catch (e) {
        if (e.code === 'tapphone') return toast(e.message);
        if (live) return toast(e.message, true);
        me.why = e.message; shown = ''; show('error');
      }
    },
    update() {
      const m = dev.mirror;
      if (!dev.online) { me.why = problems.offline; return show('error'); }
      if (m?.state === 'on') { watch(); if (!live && shown !== 'live') show('waiting'); }
      else if (m?.state === 'waiting') show('waiting');
      else if (m?.state === 'off' && shown !== 'error' && Date.now() - asked > 1500) { live = false; if (shown === 'waiting' && m.why === 'no') { me.why = 'Your phone didn’t start sharing its screen.'; show('error'); } else show('idle'); }
      else if (!shown) show('idle');
      if (live && dev.info && !dev.info.caps?.access && !me.told) { me.told = true; toast('You can watch, but not click yet. ' + problems['permission:access'], true); }
    },
    leave() { gone = true; removeEventListener('paste', paste); sock?.close(); if (dec && dec.state !== 'closed') dec.close(); },
  };
  setTimeout(() => me.open(what || {}));
  return me;
};

// ---- files ----
const picker = h('input', { type: 'file', multiple: true, hidden: true, onchange: () => { sendFiles([...picker.files]); picker.value = ''; } });
document.body.append(picker);
let queue = Promise.resolve();
function sendFiles(files) {
  if (!dev) return;
  if (!files.length) return;
  if (!dev.online && dev.kind !== 'iphone') return toast(problems.offline, true);
  const d = dev;
  if (viewName !== 'files') go('files');
  for (const f of files) queue = queue.then(async () => {
    try {
      const r = await fetch('send?' + new URLSearchParams({ d: d.id, name: f.name, size: f.size, mime: f.type }), { method: 'POST', headers: { 'Content-Type': 'application/octet-stream' }, body: f });
      const j = await r.json().catch(() => ({})); if (!r.ok && j.error !== 'cancelled') toast(`${f.name}: ${explain(j.error)}`, true);
    } catch { toast(`Couldn’t read ${f.name}. Folders can’t be sent; zip them first.`, true); }
  });
}
VIEWS.files = () => {
  const list = h('div', { style: 'margin-top:14px' }); let sig = '';
  const iph = dev.kind === 'iphone';
  const el = page('Files', btn('Open the folder', 'folder', () => attempt(act('folder'))), h('div.body',
    h('button.zone', { onclick: () => picker.click() }, icon('files'), h('div', h('h2', 'Drop photos or files here, or click to choose'),
      h('p', iph ? 'They wait on this computer until you download them on the iPhone.' : `They’re saved on ${dev.name}: photos and videos in the Gallery, everything else in Downloads.`))), list));
  return {
    el, update() {
      const l = S.transfers.filter(t => t.device === dev.id), now = JSON.stringify([l, dev.shared]); if (now === sig) return; sig = now;
      const shared = new Map((dev.shared || []).map(f => [f.id, f]));
      fill(list, l.length ? l.map(t => {
        const busy = t.state === 'active' || t.state === 'waiting', isIn = t.dir === 'in', sh = shared.get(t.id);
        const text = t.state === 'failed' ? explain(t.error) : t.state === 'cancelled' ? 'Cancelled' : busy ? `${isIn ? 'Receiving' : 'Sending'}, ${bytes(t.done)} of ${bytes(t.size)}` : `${isIn ? 'Saved here' : iph ? (sh ? (sh.taken ? 'Downloaded on the iPhone' : 'Waiting for the iPhone') : 'No longer offered') : 'Sent'}, ${bytes(t.size)}`;
        return h('div.row.hover', h('div.face', { style: '--f:' + (t.state === 'failed' ? '#b5273c' : isIn ? '#00744f' : '#1556a8') }, icon(t.state === 'failed' ? 'warning' : isIn ? 'save' : 'upload')),
          h('div', h('h3.cut', { dir: 'auto' }, t.name), h('p.cut', text), busy ? h('div.bar2', h('i', { style: `width:${t.size ? t.done / t.size * 100 : 0}%` })) : null),
          busy ? btn('Cancel', null, () => act('cancel', { id: t.id }), 'small') : t.path ? [btn('Open', null, () => attempt(act('open', { id: t.id })), 'small'), iconBtn('Show in folder', 'folder', () => attempt(act('reveal', { id: t.id })))] : sh ? btn('Remove', null, () => attempt(act('unshare', { device: dev.id, id: t.id })), 'small') : null);
      }) : h('div', { style: 'padding-top:26px' }, empty('files', 'Nothing sent yet', iph ? 'Photos and files you send from the iPhone show up here too.' : 'On your phone, tap Share on any photo or file and pick Tandem to send it here.')));
    },
  };
};
let dragging = 0;
addEventListener('dragenter', e => { if (e.dataTransfer?.types.includes('Files') && dev) { dragging++; $('#drop').hidden = false; } });
addEventListener('dragleave', () => { if (--dragging <= 0) { dragging = 0; $('#drop').hidden = true; } });
addEventListener('dragover', e => e.preventDefault());
addEventListener('drop', e => { e.preventDefault(); dragging = 0; $('#drop').hidden = true; sendFiles([...(e.dataTransfer?.files || [])]); });

// ---- clipboard ----
VIEWS.clipboard = () => {
  const list = h('div.clips'); let sig = '';
  const box = h('textarea', { rows: 3, placeholder: `Type or paste something to put on ${dev.name}`, dir: 'auto', 'data-focus': true });
  const el = page('Clipboard', null, h('div.body', h('div', { style: 'max-width:820px;margin:0 auto' }, h('div.field', { style: 'align-items:flex-start' }, box),
    h('div', { style: 'display:flex;gap:16px;align-items:center;margin-top:12px' }, btn('Send to phone', 'send', async () => { if (box.value && await attempt(act('clip', { text: box.value, device: dev.id }), 'Ready to paste on your phone')) box.value = ''; }, 'go'),
      h('p', { style: 'color:var(--ink2);flex:1' }, S.settings.autoClip ? (dev.kind === 'iphone' ? 'What you copy here also shows up on the iPhone page.' : 'What you copy on this computer is ready to paste on your phone.') : 'Automatic copying is off. You can turn it on in Settings.')), list)));
  return {
    el, update() {
      const now = JSON.stringify([S.clips, S.devices.map(d => d.name)]); if (now === sig) return; sig = now;
      fill(list, S.clips.map(c => h('div.clip', h('div', h('div.two', { dir: 'auto' }, c.text), h('small', `${c.from === 'pc' ? 'This computer' : S.devices.find(d => d.id === c.from)?.name || 'Phone'}, ${when(new Date(c.at))}`)),
        /^https?:\/\/\S+$/.test(c.text.trim()) ? btn('Open', null, () => window.open(c.text.trim(), '_blank', 'noopener'), 'small') : null,
        iconBtn('Copy', 'copy', () => attempt(act('copy', { text: c.text }), 'Copied')))));
    },
  };
};

// ---- settings ----
VIEWS.settings = () => {
  const body = h('div.set'); let sig = '';
  const toggle = (key, title, text) => h('div.opt', h('div', h('h3', title), h('p', text)), h('button.switch', { role: 'switch', 'aria-checked': String(!!S.settings[key]), 'aria-label': title, onclick: () => attempt(act('settings', { ...S.settings, [key]: !S.settings[key] })) }));
  return {
    el: page('Settings', null, h('div.body', body)), update() {
      const now = JSON.stringify([S.settings, S.devices.map(d => [d.id, d.name, d.online, d.info?.caps])]); if (now === sig) return; sig = now;
      const need = { notifs: 'Notifications', sms: 'Texts', contacts: 'Contacts', calls: 'Calls', photos: 'Photos', access: 'Screen control' };
      fill(body, h('h2', 'Phones'), h('div.box', S.devices.map(d => {
        const off = d.online && d.info?.caps ? Object.keys(need).filter(k => !d.info.caps[k]).map(k => need[k]) : [];
        const rm = btn('Remove', null, () => { if (rm.dataset.sure) attempt(act('forget', { device: d.id }), d.name + ' was removed'); else { rm.dataset.sure = 1; rm.textContent = 'Remove it?'; rm.classList.add('stop'); setTimeout(() => { delete rm.dataset.sure; rm.textContent = 'Remove'; rm.classList.remove('stop'); }, 4000); } }, 'small');
        return h('div.opt', h('i.dot' + (d.online ? '.on' : '')), h('div', h('h3', { dir: 'auto' }, d.name), h('p', !d.online ? 'Not connected' : off.length ? 'Still off on the phone: ' + off.join(', ') : 'Connected')), rm);
      }), h('div.opt', h('div', h('h3', 'Connect another phone'), h('p', 'Samsung and other Android phones, or an iPhone')), btn('Show the code', 'qr', () => go('pair'), 'go small'))),
        h('h2', 'This computer'), h('div.box',
          toggle('startWithPC', 'Start with Windows', 'Tandem waits next to the clock, so your phone connects by itself.'),
          toggle('toasts', 'Show phone notifications in Windows', 'They pop up in the corner when Tandem isn’t in front.'),
          toggle('autoClip', 'Copy here, paste on your phone', 'Sends the text you copy on this computer. Passwords copied from a password manager are left out.'),
          h('div.opt', h('div', h('h3', 'Files from your phone'), h('p', S.settings.downloadDir)), btn('Change', null, () => attempt(act('pickfolder')), 'small')),
          h('div.opt', h('div', h('h3', 'Light or dark'), h('p', 'Automatic follows the sun, like a car screen.')), h('div.seg', [['auto', 'Automatic'], ['day', 'Day'], ['night', 'Night']].map(([v, t]) => h('button', { 'aria-pressed': String(S.settings.appearance === v), onclick: () => attempt(act('settings', { ...S.settings, appearance: v })) }, t))))),
        h('p', { style: 'color:var(--ink2);padding:20px 4px;font-size:16px' }, `Tandem ${S.version}. Your phone and this computer talk directly over your own network. Nothing goes through the internet.`),
        btn('Quit Tandem', null, () => { act('quit').catch(() => {}); window.close(); }, 'small'));
    },
  };
};

// ---- connecting a phone ----
VIEWS.pair = () => {
  const card = h('div.card'), el = h('div.welcome', card);
  const me = { el, paired: { before: S.pairedAs || '' }, update() {} };
  let n = 0, timer = 0;
  me.leave = () => clearTimeout(timer);
  (async function load() {
    let p; try { p = await act('pair'); } catch (e) { return void fill(card, failed(e, load)); }
    if (viewName !== 'pair') return;
    const a = p.addresses[n % p.addresses.length], size = a.qr.length;
    const qr = document.createElementNS('http://www.w3.org/2000/svg', 'svg'); qr.setAttribute('viewBox', `0 0 ${size} ${size}`); qr.setAttribute('role', 'img'); qr.setAttribute('aria-label', 'Code to scan with your phone');
    const path = document.createElementNS('http://www.w3.org/2000/svg', 'path'); let d = '';
    a.qr.forEach((r, y) => { for (let x = 0; x < size; x++) if (r[x] === '1') { let w = 1; while (r[x + w] === '1') w++; d += `M${x} ${y}h${w}v1h-${w}z`; x += w; } });
    path.setAttribute('d', d); qr.append(path); qr.setAttribute('shape-rendering', 'crispEdges');
    fill(card, h('div.pair', h('div.qr', { 'data-url': a.url }, qr), h('div', h('h1', S.devices.length ? 'Connect another phone' : 'Point your phone’s camera at this code'),
      h('ol', h('li', h('div', h('b', 'Same Wi‑Fi'), h('p', 'Put the phone on the same Wi‑Fi as this computer.'))),
        h('li', h('div', h('b', 'Scan and tap the link'), h('p', 'Use the normal camera app, on a Samsung or an iPhone.'))),
        h('li', h('div', h('b', 'Follow the page that opens'), h('p', 'A Samsung installs the Tandem app from this computer. An iPhone needs no app.')))),
      h('p.help', 'If the page doesn’t open, click Allow if Windows asks about the network', p.addresses.length > 1 ? [', or ', h('button.link', { onclick: () => { n++; load(); } }, 'try a different code')] : null, '.'),
      S.devices.length ? h('div', { style: 'margin-top:20px' }, btn('Back', 'back', () => go('home'))) : null)));
    timer = setTimeout(load, Math.max(60000, new Date(p.expires) - Date.now() - 60000));
  })();
  return me;
};

addEventListener('keydown', e => {
  if (e.key === 'Escape' && viewName !== 'home' && dev) { if (document.activeElement?.tagName === 'INPUT' && document.activeElement.value) return document.activeElement.blur(); go('home'); }
  if (e.key === 'F11') return;
});
connect();
