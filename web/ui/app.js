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
const faces = ['#2f7bff', '#14b35f', '#f0405e', '#ff8a2b', '#12a7b8', '#8a4dff', '#e14fb4'];
function face(name) {
  let n = 0; for (const c of name || '') n = (n * 31 + c.codePointAt(0)) >>> 0;
  const ok = /\p{L}/u.test(name || '');
  return h('div.face', { style: '--f:' + (ok ? faces[n % faces.length] : '#7b879e') }, ok ? initials(name) : icon('person'));
}
const img = (kind, id, size, v) => `img/${kind}?` + new URLSearchParams({ d: dev?.id || '', id: String(id), s: size, v: v || '' });
const picture = (cls, src, alt = '') => h('img.' + cls, { src, alt, loading: 'lazy', draggable: false, onerror: e => { e.target.style.visibility = 'hidden'; } });

// ---- talking to Tandem ----
const NAMES = { notifs: 'Notifications', sms: 'Texts', contacts: 'Contacts', calls: 'Calls', calllog: 'Calls', photos: 'Photos', access: 'Screen control', settings: 'Phone settings', dnd: 'Do not disturb', camera: 'Camera', calendar: 'Calendar', files: 'Phone storage' };
const problems = {
  offline: 'Your phone isn’t connected right now.',
  timeout: 'Your phone didn’t answer. Unlock it and try again.',
  contacts: 'The iPhone hasn’t shared its contacts yet.',
  tapphone: 'Tap the Tandem notification on your phone to open it.',
  gone: 'That isn’t on your phone any more.',
  'this version of the phone app can’t do that yet': 'Update Tandem on your phone to use this.',
};
const explain = e => problems[e] || (e?.startsWith('permission:') ? `Turn on ${NAMES[e.slice(11)] || 'this'} in the Tandem app on your phone.` : e ? e[0].toUpperCase() + e.slice(1) + (/[.!?]$/.test(e) ? '' : '.') : 'That didn’t work.');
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
const attempt = async (p, done) => { try { const r = await p; if (done) toast(done); return r; } catch (e) { toast(e.message, true, fixFor(e)); return null; } };
// what the person can do about a problem right here
function fixFor(e) {
  const c = e?.code || '';
  if (c.startsWith('permission:') && dev?.info?.v) return ['Open it there', () => attempt(ask('setup.open', { what: c.slice(11) }), 'Look at your phone')];
  if (c.startsWith('this version')) return ['Show me how', () => go('update')];
}

// ---- the live pill at the top ----
// One place for everything that is going on: calls, directions, music, files
// on their way, and short messages.
const Pill = (() => {
  const el = $('#island'); let shown = '', note = null, timer = 0, ringing = false, inner = null;
  new ResizeObserver(() => fit()).observe(document.body);
  function fit() { if (inner) { el.style.width = Math.ceil(inner.offsetWidth) + 'px'; el.style.height = Math.ceil(inner.offsetHeight) + 'px'; } }
  function put(key, wide, ...kids) {
    if (key === shown) return; shown = key;
    inner = h('div.in' + (wide ? '.big' : ''), kids); el.classList.toggle('wide', !!wide); fill(el, inner);
    requestAnimationFrame(fit); inner.querySelectorAll('img').forEach(i => { i.onload = fit; });
  }
  const bars = () => h('span.bars', h('i'), h('i'), h('i'), h('i'));
  function draw() {
    if (!S) return;
    const c = dev?.online && dev.call;
    if (c) {
      const who = c.name || c.number || 'Unknown number', rings = c.state === 'ringing';
      return put('call' + JSON.stringify(c), true, face(c.name), h('div.text', { style: 'min-width:150px' }, h('div.cut', { dir: 'auto', style: 'font-size:18px;font-weight:640' }, who), h('p', { id: 'since', 'data-since': rings ? '' : c.since || '' }, rings ? 'Calling your phone' : 'On a call')),
        h('button.round.stop', { title: rings ? 'Decline' : 'Hang up', 'aria-label': rings ? 'Decline' : 'Hang up', onclick: () => attempt(ask('call.end')) }, icon('down')),
        rings ? h('button.round.go', { title: 'Answer', 'aria-label': 'Answer', onclick: () => attempt(ask('call.answer'), 'Talk on your phone') }, icon('phone')) : null);
    }
    if (note) return put('note' + note.id, false, icon(note.ic || (note.bad ? 'warning' : 'check')), h('div.txt', { dir: 'auto' }, note.text), note.action ? h('button.link', { onclick: () => { const f = note.action[1]; note = null; draw(); f(); } }, note.action[0]) : null);
    if (ringing) return put('ring', false, icon('ring'), h('div', 'Your phone is ringing'), h('button.link', { onclick: () => { ringing = false; ask('ring', { on: false }).catch(() => {}); draw(); } }, 'Stop'));
    const t = S.transfers.filter(t => t.state === 'active' && t.device === dev?.id);
    if (t.length) {
      const done = t.reduce((a, t) => a + t.done, 0) / (t.reduce((a, t) => a + t.size, 0) || 1), len = 56.5;
      put('files' + t.map(t => t.id), false, icon(t[0].dir === 'in' ? 'save' : 'upload'), h('button.cut', { style: 'max-width:260px', onclick: () => go('files') }, t.length > 1 ? `${t.length} files` : t[0].name), svg('ring', 24, h => [['circle', { cx: 12, cy: 12, r: 9 }], ['circle', { cx: 12, cy: 12, r: 9, 'stroke-dasharray': len, 'stroke-dashoffset': len }]]));
      const ring = inner.querySelector('circle + circle'); if (ring) ring.style.strokeDashoffset = len * (1 - done);
      return;
    }
    const nav = dev?.online && dev.notifs.find(n => n.kind === 'navigation');
    if (nav && viewName !== 'home' && viewName !== 'screen') return put('nav' + nav.title + nav.text, false, icon('maps'), h('button.cut', { style: 'max-width:420px', onclick: () => startScreen({ pkg: nav.pkg }) }, h('b', nav.title), ' ', h('span', { style: 'opacity:.7' }, nav.text)));
    const m = dev?.online && dev.media;
    if (m?.playing && viewName !== 'home' && viewName !== 'music' && viewName !== 'controls') return put('music' + m.title + m.art, false, m.art ? picture('art', img('art', m.art, 80)) : icon('music'), h('button.cut', { dir: 'auto', style: 'max-width:240px', onclick: () => go('music') }, m.title || m.app), bars());
    if (!dev) return put('none', false, h('div', 'Tandem'));
    put('idle' + dev.id + dev.name + dev.online + S.devices.length, false, h('i.dot' + (dev.online ? '.on' : '')), h('button', { onclick: menu, 'aria-haspopup': 'true' }, dev.name), icon('open'));
    inner.lastChild.classList.add('open');
  }
  function say(text, bad, action, ic) {
    note = { id: Math.random(), text, bad, action, ic }; clearTimeout(timer);
    timer = setTimeout(() => { note = null; draw(); }, action ? 9000 : bad ? 6500 : 3200); draw();
  }
  function menu(e) {
    e.stopPropagation(); const m = $('#menu'); if (!m.hidden) return void (m.hidden = true);
    fill(m, S.devices.map(d => h('button', { onclick: () => { chosen = d.id; store('device', d.id); m.hidden = true; update(); go('home'); } }, h('i.dot' + (d.online ? '.on' : '')), h('span', d.name), d.id === dev.id ? icon('check') : null)), h('hr'),
      h('button', { onclick: () => { m.hidden = true; go('pair'); } }, icon('plus'), h('span', 'Connect another phone')), h('button', { onclick: () => { m.hidden = true; go('settings'); } }, icon('settings'), h('span', 'Settings')));
    m.hidden = false;
  }
  addEventListener('pointerdown', e => { if (!e.target.closest('#menu, #island')) $('#menu').hidden = true; });
  setInterval(() => { const p = $('#since'); if (p?.dataset.since) p.textContent = 'On a call, ' + clock(Date.now() - p.dataset.since); }, 1000);
  return { draw, say, ring(on) { ringing = on; draw(); if (on) setTimeout(() => { ringing = false; draw(); }, 40000); } };
})();
const toast = (text, bad, action, ic) => Pill.say(text, bad, action, ic);
function svg(cls, size, kids) {
  const s = document.createElementNS('http://www.w3.org/2000/svg', 'svg'); s.setAttribute('class', cls); s.setAttribute('viewBox', `0 0 ${size} ${size}`);
  for (const [t, a] of kids()) { const e = document.createElementNS('http://www.w3.org/2000/svg', t); for (const [k, v] of Object.entries(a)) e.setAttribute(k, v); s.append(e); }
  return s;
}
// Something the phone is sending: say so when it's here, with a way to open it.
function expect(name, done) {
  const known = new Set(S.transfers.map(t => t.id)), until = Date.now() + 60000;
  waiting.push(() => {
    const t = S.transfers.find(t => !known.has(t.id) && t.dir === 'in' && t.name === name && t.state === 'done');
    if (t) { done?.(t); return true; } return Date.now() > until;
  });
}
const waiting = [];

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
    if (m.t === 'state') { if (S && S.version !== m.version) return location.reload(); S = m; update(); }
    else if (m.t === 'toast') toast(m.text, m.bad);
    else if (m.t === 'notif') { if (m.device === dev?.id && viewName !== 'alerts' && viewName !== 'home') toast(`${m.n.title || m.n.app}: ${m.n.text}`, false, ['Show', () => go('alerts', m.n.key)], 'alerts'); }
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
  phone: ['Phone', 'phone', '#63ea93', '#0ca64c'], messages: ['Messages', 'messages', '#6bc1ff', '#1467f2'], music: ['Music', 'music', '#ff86ad', '#ee1f5c'], screen: ['Phone screen', 'screen', '#8c8bff', '#3f2be0'], controls: ['Controls', 'controls', '#a7b4cb', '#48546e'],
  photos: ['Photos', 'photos', '#ffd976', '#ff7426'], camera: ['Camera', 'camera', '#5a6277', '#12151f'], calendar: ['Calendar', '', '#ff9d83', '#ea2f4d'], alerts: ['Notifications', 'alerts', '#ffe170', '#ffa200'],
  maps: ['Maps', 'maps', '#7ff0ce', '#079a84'], clock: ['Clock', '', '#ffffff', '#c9d2e4'], files: ['Files', 'files', '#74e5ff', '#0a93cf'], clipboard: ['Clipboard', 'clipboard', '#cfa7ff', '#7433ee'],
  apps: ['Phone apps', 'apps', '#ffa6e0', '#c52fb6'], shot: ['Screenshot', 'shot', '#d3f57c', '#58a816'], ring: ['Find my phone', 'ring', '#ff9a94', '#dc2138'], settings: ['Settings', 'settings', '#c3cbd9', '#69758b'],
};
const DOCK = ['phone', 'messages', 'screen', 'controls', 'music'], IPHONE = ['files', 'clipboard', 'settings'];
const iphone = () => dev?.kind === 'iphone';
const dockKeys = () => !iphone() ? DOCK : dev.radio ? ['messages', 'alerts', 'music'] : IPHONE;
function appIcon(key, badge) {
  const [, ic, a, b] = APPS[key], n = new Date();
  const inside = key === 'calendar' ? h('div.day', h('small', DAY.format(n).slice(0, 3)), String(n.getDate())) : key === 'clock' ? hands(n) : icon(ic);
  return h('span.ic', { style: `--a:${a};--b:${b}` }, inside, badge ? h('b.n', String(badge > 99 ? '99+' : badge)) : null);
}
function hands(n) {
  const at = (deg, len) => { const r = deg * Math.PI / 180; return { x1: 50 - Math.sin(r) * 8, y1: 50 + Math.cos(r) * 8, x2: 50 + Math.sin(r) * len, y2: 50 - Math.cos(r) * len, 'stroke-linecap': 'round' }; };
  return svg('hands', 100, () => [...Array.from({ length: 12 }, (_, i) => { const r = i * Math.PI / 6; return ['circle', { cx: 50 + Math.sin(r) * 40, cy: 50 - Math.cos(r) * 40, r: i % 3 ? 2 : 3.6, fill: '#28304a' }]; }),
    ['line', { ...at((n.getHours() % 12 + n.getMinutes() / 60) * 30, 22), stroke: '#28304a', 'stroke-width': 7 }], ['line', { ...at(n.getMinutes() * 6, 33), stroke: '#28304a', 'stroke-width': 5 }], ['circle', { cx: 50, cy: 50, r: 5, fill: '#ff3f5c' }]]);
}
const real = l => (l || []).filter(n => !n.ongoing);
// The iPhone doesn't hand over its apps' icons, so they are drawn here.
const TILES = { 'com.apple.MobileSMS': ['messages', '#6be88b', '#12b347'], 'com.apple.mobilephone': ['phone', '#63ea93', '#0ca64c'], 'com.apple.facetime': ['video', '#63ea93', '#0ca64c'], 'com.apple.mobilemail': ['send', '#6bc1ff', '#1467f2'], 'com.apple.mobilecal': ['calendar', '#ff9d83', '#ea2f4d'], 'com.apple.reminders': ['check', '#ffd976', '#ff7426'], 'com.apple.Music': ['music', '#ff86ad', '#ee1f5c'], 'net.whatsapp.WhatsApp': ['talk', '#5ee887', '#12a84a'], 'com.apple.Photos': ['photos', '#ffd976', '#ff7426'], 'com.apple.mobiletimer': ['alarm', '#5a6277', '#12151f'], 'com.apple.Maps': ['maps', '#7ff0ce', '#079a84'] };
function appPic(n) {
  if (!iphone()) return picture('app', img('icon', n.pkg, 96));
  const t = TILES[n.pkg], c = faces[[...n.pkg].reduce((a, x) => (a * 31 + x.codePointAt(0)) >>> 0, 0) % faces.length];
  return h('span.app.tile', { style: t ? `--a:${t[1]};--b:${t[2]}` : `--a:${c}bb;--b:${c}` }, t ? icon(t[0]) : ([...(n.app || '?')][0] || '?').toUpperCase());
}
const oldApp = d => d?.kind === 'android' && d.online && !!d.info && !(d.info.v >= 4);
const badges = k => !dev ? 0 : k === 'alerts' ? real(dev.notifs).length : k === 'messages' ? real(dev.notifs).filter(n => n.kind === 'msg').length : 0;
const usable = k => dev && (iphone() ? IPHONE.includes(k) || !!dev.radio && (k === 'messages' || ['alerts', 'music'].includes(k) && dev.radio.notes === 'ready') : dev.online || ['settings', 'files', 'clipboard'].includes(k));

const smooth = !matchMedia('(prefers-reduced-motion: reduce)').matches;
const EASE = 'cubic-bezier(.22,1,.3,1)';
function place(r, box) { return `translate(${r.left - box.left}px, ${r.top - box.top}px) scale(${r.width / box.width}, ${r.height / box.height})`; }
function go(name, arg, from) {
  if (name === 'ring') return ringPhone();
  if (name === 'shot') return screenshot();
  const old = view, oldEl = view?.el, was = viewName, r = from?.getBoundingClientRect?.();
  if (old?.leave) old.leave();
  viewName = name;
  view = VIEWS[name](arg);
  const inApp = name !== 'home', b = document.body;
  b.classList.toggle('inapp', inApp); b.classList.remove('showdock'); b.classList.toggle('first', !was);
  Glass.back(inApp);
  if (oldEl && smooth && was !== 'home' && name === 'home' && oldEl.classList.contains('page')) { // the app shrinks away
    const o = oldEl; o.style.pointerEvents = 'none'; o.style.zIndex = 2; $('#main').append(o);
    fill($('#main'), view.el, o);
    const box = o.getBoundingClientRect(), icon = lastIcon && document.querySelector(`[data-app="${lastIcon}"] .ic`)?.getBoundingClientRect();
    o.animate([{ transform: 'none', opacity: 1 }, { opacity: .7, offset: .35 }, { transform: icon ? place(icon, box) : 'translate(20%, 22%) scale(.6)', opacity: 0 }], { duration: 340, easing: EASE }).onfinish = () => o.remove();
  } else fill($('#main'), view.el);
  view.update?.();
  drawBar(); drawDock(); Pill.draw();
  if (inApp && smooth && view.el.classList.contains('page')) {
    const box = view.el.getBoundingClientRect(), inside = view.el.firstElementChild;
    view.el.animate([{ transform: r ? place(r, box) : 'translate(2.5%, 3%) scale(.95)', opacity: r ? .5 : 0 }, { transform: 'none', opacity: 1 }], { duration: r ? 460 : 260, easing: EASE });
    if (r) inside.animate([{ opacity: 0 }, { opacity: 0, offset: .25 }, { opacity: 1 }], { duration: 460, easing: 'ease-out' });
  } else if (inApp && smooth) view.el.animate([{ transform: 'scale(.94)', opacity: 0 }, { transform: 'none', opacity: 1 }], { duration: 380, easing: EASE });
  view.el.querySelector('[data-focus]')?.focus();
}
let lastIcon = '';
const launch = (k, e) => { lastIcon = k; go(k, undefined, e.currentTarget.querySelector('.ic')); };
async function ringPhone() { if (await attempt(ask('ring', { on: true }))) Pill.ring(true); }
async function screenshot() {
  const r = await attempt(ask('screenshot')); if (!r) return;
  toast('Taking a screenshot', false, null, 'shot');
  if (r.name) expect(r.name, t => toast('The screenshot is on your laptop', false, ['Open', () => attempt(act('open', { id: t.id }))]));
}

function drawBar() {
  const n = new Date();
  fill($('#time'), T.format(n).replace(/\s?[AP]M/i, ''), h('span', new Intl.DateTimeFormat([], { weekday: 'short', month: 'short', day: 'numeric' }).format(n)));
  const i = dev?.info, on = i?.battery != null && dev.online;
  fill($('#right'), on && i.dnd ? icon('moon') : null, on && i.ringer === 'silent' ? icon('silent') : null, dev && !dev.online ? h('span', { style: 'opacity:.8' }, 'Not connected') : null,
    on ? h('div.cell' + (i.battery <= 20 && !i.charging ? '.low' : i.charging ? '.plug' : ''), { title: dev.name }, i.battery + '%', h('i', h('u', { style: `width:${i.battery}%` })), i.charging ? icon('bolt') : null) : null);
}
let dockSig = '';
function drawDock() {
  const keys = dockKeys(), sig = JSON.stringify([keys, keys.map(k => [usable(k), badges(k)]), dev?.id]);
  document.body.classList.toggle('paired0', !S?.devices.length); document.body.classList.toggle('few', iphone() && !dev.radio);
  if (sig === dockSig) return; dockSig = sig;
  fill($('#dock'), keys.map(k => h('button', { title: APPS[k][0], 'aria-label': APPS[k][0], 'data-app': k, disabled: !usable(k), onclick: e => launch(k, e) }, appIcon(k, badges(k)))));
}
$('#homebar').onclick = () => go('home');
let dockTimer;
const dockUp = on => { clearTimeout(dockTimer); dockTimer = setTimeout(() => document.body.classList.toggle('showdock', on), on ? 260 : 380); };
for (const el of [$('#homebar'), $('#dock')]) { el.addEventListener('pointerenter', () => dockUp(true)); el.addEventListener('pointerleave', () => dockUp(false)); }
setInterval(drawBar, 5000);

function update() {
  const before = dev?.id;
  dev = S.devices.find(d => d.id === chosen) || S.devices.find(d => d.online) || S.devices[0] || null;
  if (dev?.info && !dev.info.volumes) dev.info.volumes = { media: [dev.info.volume, dev.info.maxVolume] }; // an older app on the phone
  const [paper, stamp] = (S.settings.wallpaper || 'dusk').split(':');
  Glass.set(S.settings.appearance, paper, 'wallpaper?' + (stamp || ''));
  for (let i = waiting.length; i--;) if (waiting[i]()) waiting.splice(i, 1);
  if (!S.devices.length && viewName !== 'pair' && viewName !== 'iphone') return go('pair');
  if (viewName === 'pair' && view.paired && S.pairedAs && S.pairedAs !== view.paired.before) { chosen = S.pairedAs; store('device', chosen); dev = S.devices.find(d => d.id === chosen) || dev; go('home'); return toast(`${dev.name} is connected.`); }
  if (!viewName) return go('home');
  if (before !== dev?.id && viewName !== 'pair' && viewName !== 'settings' && viewName !== 'iphone') return go('home');
  drawBar(); drawDock(); Pill.draw();
  view.update?.();
}

// ---- home ----
const VIEWS = {};
const set = (k, v) => attempt(ask('ctl.set', { k, v }));
// The round switches, on the home screen and in Controls.
const SWITCHES = {
  torch: ['Flashlight', 'flash', '#ff9d0a', i => i.torch, on => set('torch', on)],
  dnd: ['Do not disturb', 'moon', '#6b4dff', i => i.dnd, on => set('dnd', on)],
  silent: ['Silent', 'silent', '#f0324a', i => i.ringer === 'silent', on => set('ringer', on ? 'silent' : 'normal')],
  rotate: ['Auto-rotate', 'rotate', '#0fa958', i => i.rotate, on => set('rotate', on)],
};
function flip(key, cls = 'button.kn') {
  const [name, ic, colour, get, put] = SWITCHES[key], on = !!get(dev.info || {});
  return h(cls + (on ? cls.endsWith('kn') ? '.on' : '' : ''), { style: `--k:${colour}`, title: name, 'aria-label': name, 'aria-pressed': String(on), onclick: () => put(!on) }, icon(ic));
}
const hoursLeft = m => m >= 90 ? `${Math.round(m / 60)} hours` : m > 60 ? 'an hour' : `${m} min`;
let agenda = null, agendaOf = '', agendaAt = 0;
async function today() { // the next few days, for the home screen
  if (!dev?.online || !dev.info?.caps?.calendar) return [];
  if (agendaOf !== dev.id || Date.now() - agendaAt > 300000) { agendaOf = dev.id; agendaAt = Date.now(); agenda = await ask('cal.list', { from: midnight(Date.now()), to: midnight(Date.now()) + 7 * 864e5 }).catch(() => []); }
  return agenda.filter(e => e.end > Date.now()).sort((a, b) => a.start - b.start);
}
const noteCard = (x, glass) => glass('wide', 'button', { class: 'w glass wide extra', onclick: () => go('alerts', x.key), style: 'padding:0' },
          h('div.wn', appPic(x), h('div', { style: 'min-width:0' }, h('h3.cut', { dir: 'auto' }, x.title || x.app), h('p.cut', { dir: 'auto' }, x.text)), h('time', when(x.time).replace(/\s?[AP]M/i, ''))));
const span = e => e.allDay ? 'All day' : `${T.format(e.start)} to ${T.format(e.end)}`;
VIEWS.home = () => {
  const icons = h('div.icons'), widgets = h('div.widgets');
  const el = h('div.home', widgets, icons);
  let sig = '', isig = '', next = [];
  const glass = (cls, tag, props, ...kids) => h(`${tag}.w.glass.${cls}`, { 'data-g': 'panel', ...props }, kids);
  const me = {
    el, update() {
      const keys = iphone() ? IPHONE : Object.keys(APPS).filter(k => !DOCK.includes(k)), n = new Date();
      const s1 = JSON.stringify([dev.id, keys.map(k => [usable(k), badges(k)]), n.getDate(), n.getMinutes()]);
      if (s1 !== isig) { isig = s1; fill(icons, keys.map(k => h('button.appi', { 'data-app': k, disabled: !usable(k), onclick: e => launch(k, e) }, appIcon(k, badges(k)), h('span', APPS[k][0])))); }
      const i = dev.info || {}, now = JSON.stringify([dev, next, n.getDate()]);
      if (now === sig) return; sig = now;
      const w = [];
      if (iphone()) {
        const r = dev.radio, gauge = i.battery != null && r?.notes === 'ready';
        if (gauge) {
          const len = 201;
          w.push(glass('sq', 'div', {}, h('div.gauge' + (i.battery <= 20 ? '.low' : ''), svg('g', 74, () => [['circle', { cx: 37, cy: 37, r: 32 }], ['circle', { cx: 37, cy: 37, r: 32, 'stroke-dasharray': len, 'stroke-dashoffset': len * (1 - i.battery / 100) }]]), icon('screen')), h('div', h('div.bignum', String(i.battery), h('small', '%')), h('p.cut', { style: 'margin-top:4px' }, dev.name))));
          const u = real(dev.notifs).filter(n => n.kind === 'msg').length;
          w.push(glass('sq', 'button', { onclick: () => go('messages') }, h('span.app.tile', { style: '--a:#6be88b;--b:#12b347;width:58px;height:58px;font-size:26px' }, icon('messages')), h('div', h('h3', u ? u === 1 ? '1 new text' : `${u} new texts` : 'Messages'), h('p.cut', u ? 'Click to answer' : 'Read and write texts'))));
        }
        if (r && (r.notes !== 'ready' || r.texts !== 'ready')) w.push(glass('wide', 'button', { onclick: () => go('iphone') }, h('h3', { style: 'font-size:18px;margin-bottom:5px' }, radioState(r)[0]), h('p', radioState(r)[1])));
        if (!r && S.bluetooth) w.push(glass('wide', 'button', { onclick: () => go('iphone'), 'data-tint': '.05,.62,.3,.7' }, h('div.navcard', { style: 'padding:0' }, h('span.arrow', icon('messages')), h('div', { style: 'min-width:0' }, h('h3', 'Get its texts and notifications'), h('p', 'Connect this iPhone over Bluetooth. You do it once, and nothing is installed on it.')))));
        if (dev.media) w.push(nowPlaying());
        if (!r) w.push(glass('wide', 'div', {}, h('h3', { style: 'font-size:19px;margin-bottom:6px' }, dev.page ? 'Your iPhone is on the Tandem page' : 'Open Tandem on your iPhone'),
          h('p', dev.page ? 'Drop photos or files anywhere in this window and they show up there.' : 'For photos, files and copying, open the page you saved in Safari. If you closed it, connect the phone again with a new code.'),
          S.devices.filter(d => d.id !== dev.id).map(d => btn('Switch to ' + d.name, 'screen', () => { chosen = d.id; store('device', d.id); update(); go('home'); }, 'small', { style: 'margin-top:12px' }))));
        for (const x of real(dev.notifs).slice(0, 5)) w.push(noteCard(x, glass));
      } else if (!dev.online) {
        w.push(glass('wide', 'div', {}, h('h3', { style: 'font-size:19px;margin-bottom:6px' }, dev.name + ' isn’t connected'), h('p', 'Unlock it, on the same Wi‑Fi as this computer. If it doesn’t connect within a few seconds, open Tandem on the phone and check that Connection is on.')));
      } else {
        const len = 201;
        const g = h('div.gauge' + (i.battery <= 20 && !i.charging ? '.low' : ''), svg('g', 74, () => [['circle', { cx: 37, cy: 37, r: 32 }], ['circle', { cx: 37, cy: 37, r: 32, 'stroke-dasharray': len, 'stroke-dashoffset': len * (1 - i.battery / 100) }]]), icon(i.charging ? 'bolt' : 'screen'));
        w.push(glass('sq', 'button', { onclick: () => go('controls') }, g, h('div', h('div.bignum', String(i.battery), h('small', '%')), h('p.cut', { style: 'margin-top:4px' }, i.charging ? (i.chargeMins ? `Full in ${hoursLeft(i.chargeMins)}` : 'Charging') : i.storage ? `${bytes(i.storage[0])} free` : 'On battery'))));
        const e = next[0];
        w.push(glass('sq', 'button', { onclick: () => go('calendar') }, h('div', h('div.wd', DAY.format(n)), h('div.date', String(n.getDate()))),
          e ? h('div.ev', { style: `--e:${e.color || '#1f6bff'}` }, h('i'), h('div', { style: 'min-width:0' }, h('h3.cut', { dir: 'auto' }, e.title), h('p.cut', (midnight(e.start) === midnight(Date.now()) ? '' : dayAhead(e.start) + (e.allDay ? '' : ', ')) + (e.allDay ? midnight(e.start) === midnight(Date.now()) ? 'All day' : '' : T.format(e.start))))) : h('p', i.caps?.calendar ? 'Nothing planned' : 'Open the calendar')));
        const nav = dev.notifs.find(n => n.kind === 'navigation');
        if (nav) w.push(glass('wide', 'button', { onclick: () => startScreen({ pkg: nav.pkg }), 'data-tint': '.02,.5,.36,.72' }, h('div.navcard', { style: 'padding:0' }, h('span.arrow', icon('maps')), h('div', { style: 'min-width:0' }, h('h3', nav.title), h('p.cut', nav.text)))));
        if (dev.media) w.push(nowPlaying());
        if (oldApp(dev)) w.push(glass('wide', 'button', { onclick: () => go('update') }, h('h3', 'Update Tandem on your phone'), h('p', i.v ? 'The new one has an off switch, and it stops searching when this computer is off. Click to see how.' : 'The new version adds the flashlight, camera, sound, calendar and more. Click to see how.')));
        if (i.v) w.push(h('div.w.glass.wide.quick', { 'data-g': 'panel' }, flip('torch'), flip('dnd'), flip('silent'), h('button.kn', { title: 'Screenshot', 'aria-label': 'Screenshot', onclick: screenshot }, icon('shot')), h('button.kn', { title: 'Lock the phone', 'aria-label': 'Lock the phone', onclick: () => attempt(ask('ctl.set', { k: 'lock', v: true }), 'Your phone is locked') }, icon('lock'))));
        for (const x of real(dev.notifs).slice(0, 4)) w.push(noteCard(x, glass));
      }
      fill(widgets, w);
      // as many notifications as there is room for
      while (widgets.scrollHeight > widgets.clientHeight + 1 && widgets.lastChild?.classList.contains('extra')) widgets.lastChild.remove();
    },
  };
  today().then(l => { next = l; if (viewName === 'home' && view === me && l.length) me.update(); });
  return me;
};
const dayAhead = t => { const d = Math.round((midnight(t) - midnight(Date.now())) / 864e5); return d <= 0 ? 'Today' : d === 1 ? 'Tomorrow' : d < 7 ? DAY.format(t) : DATE.format(t); };
const media = (cmd, pos) => attempt(ask('media.cmd', { cmd, pos }));
function controls() {
  const m = dev.media;
  return h('div.controls', h('button', { title: 'Previous', 'aria-label': 'Previous', onclick: () => media('prev') }, icon('prev')),
    h('button.main', { title: m.playing ? 'Pause' : 'Play', 'aria-label': m.playing ? 'Pause' : 'Play', onclick: () => media(m.playing ? 'pause' : 'play') }, icon(m.playing ? 'pause' : 'play')),
    h('button', { title: 'Next', 'aria-label': 'Next', onclick: () => media('next') }, icon('next')));
}
const cover = size => dev.media.art ? picture('art', img('art', dev.media.art, size)) : h('div.art', { style: 'display:grid;place-items:center;font-size:32px' }, icon('music'));
function nowPlaying() {
  const m = dev.media;
  return h('div.w.glass.wide.now', { 'data-g': 'panel' }, cover(240), h('div', { style: 'min-width:0' }, h('button', { style: 'display:block;max-width:100%', onclick: () => go('music') }, h('h3.cut', { dir: 'auto' }, m.title || m.app), h('p.cut', { dir: 'auto' }, m.artist || m.app)), controls()));
}

// Every app is a sheet of glass; what's inside is clipped to its shape.
function page(title, tools, ...body) {
  return h('section.page.glass', { 'data-g': 'sheet', 'aria-label': title }, h('div.clip', h('div.head', h('h1', title), h('div.sp'), tools), ...body));
}
const empty = (ic, title, text, ...more) => h('div.empty', icon(ic), h('h2', title), text && h('p', text), ...more);
const loading = () => empty('screen', 'Getting it from your phone', '');
function failed(e, again) { const f = fixFor(e); return empty('warning', e.message, '', f && btn(f[0], null, f[1], 'go'), again && btn('Try again', null, again)); }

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
      h('div', { style: 'display:flex;gap:12px' }, btn('Call', 'phone', () => dial(num.value), 'call'), iconBtn('Delete', 'erase', () => { num.value = num.value.slice(0, -1); })),
      h('p', { style: 'color:var(--ink2);text-align:center;max-width:36ch;font-size:14.5px' }, 'The call starts on your phone, and you talk on your phone or its headset.'))));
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
// ---- texts ----
VIEWS.messages = arg => {
  let threads = null, open = null, lastLog = '', q = '', problem = '';
  const list = h('div', { style: 'margin-top:10px' }), right = h('div.talk');
  const search = h('input', { placeholder: 'Search texts', oninput: e => { q = e.target.value.toLowerCase(); drawList(); } });
  const el = page('Messages', btn('New text', 'compose', () => compose()), h('div.split', h('div', h('label.field', icon('search'), search), list), right));
  const none = () => fill(right, empty('messages', 'Pick a conversation', iphone() ? 'Your iPhone sends what you write here, as an iMessage when it can.' : 'Texts you send here go out from your phone, with your number.'));
  none();
  async function load() {
    try { const r = await ask('msg.threads'); threads = r.threads; problem = r.problem || ''; if (open?.id != null) { const t = threads.find(t => t.id === open.id); if (t) { t.unread = 0; const no = open.no; Object.assign(open, t, { unread: 0 }); if (no !== open.no && (no || open.no)) foot(); } } drawList(); }
    catch (e) { fill(list, failed(e, load)); }
  }
  // Why the phone's own texts are missing, and what to do about it.
  function notice() {
    if (!problem) return null;
    if (iphone()) { const [title, text] = radioState(dev.radio || {}, true); return h('button.notice', { onclick: () => go('iphone') }, h('b', title), h('span', text)); }
    return h('div.notice', h('b', 'Your phone isn’t sharing its texts yet'),
      h('span', dev.info?.v ? 'Turn on Texts in the Tandem app. Newer Samsungs block that switch the first time: the app shows what to tap.' : 'Turn on Texts in the Tandem app on your phone.'),
      threads?.length ? h('span', 'Until then you see the chats that are in its notifications.') : dev.info?.caps?.notifs === false ? h('span', 'Turn on Notifications too, and new chats show up here, WhatsApp included.') : null,
      h('div', dev.info?.v ? btn('Open it on the phone', 'screen', () => attempt(ask('setup.open', { what: 'sms' }), 'Look at your phone'), 'go small') : null, btn('Use Google Messages', 'open', () => attempt(act('googletexts')), 'small', { title: 'Opens Google’s own page for texts in your browser' })));
  }
  function drawList() {
    if (!threads) return fill(list, loading());
    const hit = threads.filter(t => !q || (t.name + ' ' + t.numbers.join(' ') + ' ' + t.snippet).toLowerCase().includes(q));
    fill(list, notice(), hit.length ? hit.map(t => h('button.row', { 'aria-current': String(open != null && open.id === t.id), onclick: () => show(t) }, face(t.name),
      h('div', h('h3.cut', { dir: 'auto' }, t.name || t.numbers.join(', ')), h('p.cut', { dir: 'auto' }, t.app ? h('b.via', t.app) : null, t.snippet || 'Picture')),
      h('div.end', when(t.date), t.unread ? h('span.badge', String(t.unread)) : null))) : problem && !q ? null : empty('messages', q ? 'Nothing found' : 'No texts yet', !q && iphone() ? 'An iPhone shares its newest texts. Others show up here as they come in.' : ''));
  }
  const log = h('div.log'), write = h('div.write');
  const box = h('textarea', { rows: 1, placeholder: 'Text message', dir: 'auto', oninput: grow, onkeydown: e => { if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); send(); } } });
  const go2 = iconBtn('Send', 'send', send, 'go');
  function grow() { box.style.height = 'auto'; box.style.height = box.scrollHeight + 'px'; }
  async function send() {
    const text = box.value.trim(), t = open; if (!text || go2.disabled) return;
    box.value = ''; grow(); go2.disabled = true;
    const ok = await attempt(ask('msg.send', { id: t.id, number: t.numbers[0], text })); go2.disabled = false;
    if (ok) setTimeout(async () => { if (t.id == null) await load(); loadLog(); }, 400); else if (open === t && !box.value) { box.value = text; grow(); }
  }
  function foot() { // where the answer is written, or why it can't be
    const t = open, many = !t.app && !t.pkg && t.numbers.length > 1;
    const why = t.no || (many ? 'Group texts can be read here. To answer, open the group on your phone.' : '');
    if (!why) return fill(write, h('div.field', box), go2);
    fill(write, h('p', { style: 'flex:1;color:var(--ink2)' }, why), iphone() ? null : btn('Open on phone', 'screen', () => startScreen(t.pkg ? { pkg: t.pkg } : { sms: t.numbers })));
  }
  async function show(t) {
    open = t; t.unread = 0; lastLog = ''; drawList(); box.value = ''; grow();
    fill(log, loading()); foot();
    const about = t.numbers.join(', ') || t.app || '';
    fill(right, h('div.who', face(t.name), h('div', { style: 'flex:1;min-width:0' }, h('h2.cut', { dir: 'auto' }, t.name || t.numbers[0]), about && about !== t.name ? h('p.cut', { style: 'color:var(--ink2)' }, about) : null),
      !iphone() && t.numbers.length === 1 ? iconBtn('Call', 'phone', () => dial(t.numbers[0])) : null), log, write);
    if (box.isConnected) box.focus();
    loadLog();
  }
  async function loadLog() {
    const t = open; if (!t || t.id == null) return;
    let l; try { l = await ask('msg.messages', { id: t.id }); } catch (e) { return void (open === t && !lastLog && fill(log, failed(e, loadLog))); }
    if (open !== t) return;
    const sig = JSON.stringify(l); if (sig === lastLog) return;
    const end = !lastLog || log.scrollHeight - log.scrollTop - log.clientHeight < 90; lastLog = sig;
    let day = '';
    fill(log, l.map(m => {
      const d = dayName(m.date), out = [];
      if (d !== day) { day = d; out.push(h('div.day', d)); }
      out.push(h('div.msg' + (m.me ? '.me' : ''), { dir: 'auto', title: FULL.format(m.date) + ', ' + T.format(m.date) }, (m.parts || []).map(p => h('img', { src: img('part', p.id, 1000), alt: 'Picture', onclick: () => zoom(img('part', p.id, 2400)), onload: () => { if (end) log.scrollTop = 1e9; } })),
        m.from && (t.group || t.numbers.length > 1) && !m.me ? h('small', m.from) : null, m.text || null, h('small', T.format(m.date) + (m.failed ? ', not sent' : m.pending ? ', sending' : ''))));
      return out;
    }));
    if (end) log.scrollTop = 1e9;
  }
  const same = (a, b) => a.includes('@') || b.includes('@') ? a.toLowerCase() === b.toLowerCase() : digits(a).slice(-9) === digits(b).slice(-9);
  const mine = n => threads?.find(t => !t.app && t.numbers.length === 1 && same(t.numbers[0], n));
  async function compose(to) {
    open = { id: null, numbers: [] }; drawList();
    const hits = h('div', { style: 'flex:1;overflow:auto;padding:0 12px' });
    const who = h('input', { placeholder: 'Name or number', 'data-focus': true, oninput: find, onkeydown: e => { if (e.key === 'Enter' && digits(who.value).length > 2) start('', digits(who.value)); } });
    const start = (name, number) => { const old = mine(number); show(old || { id: null, name, numbers: [number], snippet: '', date: Date.now() }); if (!old) fill(log, empty('messages', name || number, 'Write the first text below.')); };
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
  let t, shared = '';
  return { el, update() { const now = JSON.stringify([dev.id, dev.info?.caps?.sms, dev.radio?.texts]); if (now !== shared) { shared = now; load(); } }, event(m) { if (m.t === 'sms' && m.device === dev.id) { clearTimeout(t); t = setTimeout(async () => { await load(); if (open && open.id == null && open.numbers.length) { const f = mine(open.numbers[0]); if (f) open = f; } else if (open?.id != null && threads && !threads.some(x => x.id === open.id) && open.name) { const f = threads.find(x => x.name === open.name && !x.app === !open.app); if (f) { open = f; foot(); } } loadLog(); }, 300); } } };
};

// ---- music ----
VIEWS.music = () => {
  const el = page('Music', null, h('div', { style: 'flex:1;display:grid;min-height:0' })), body = el.lastChild;
  let sig = '', timer = 0;
  return {
    el, leave: () => clearInterval(timer), update() {
      const m = dev.media, i = dev.info || {}, now = JSON.stringify([m, i.volume]);
      if (now === sig) return; sig = now; clearInterval(timer);
      if (!m) return void fill(body, empty('music', 'Nothing is playing', 'Start a song, podcast or video on your phone and control it from here. The sound stays on the phone.', iphone() ? null : btn('Open an app', 'apps', () => go('apps'))));
      const at = () => Math.min(m.dur || 1e12, m.pos + (m.playing ? Date.now() - m.seen : 0));
      m.seen ||= Date.now();
      const left = h('span'), right = h('span', m.dur ? clock(m.dur) : ''), pos = h('input', { type: 'range', min: '0', max: String(m.dur || 0), 'aria-label': 'Position', disabled: iphone(), oninput: () => { held = true; tick(); }, onchange: () => { held = false; media('seek', +pos.value); } });
      let held = false;
      const tick = () => { if (!held) pos.value = at(); left.textContent = clock(+pos.value); pos.style.setProperty('--v', (pos.value / (m.dur || 1) * 100) + '%'); };
      const vol = h('input', { type: 'range', min: '0', max: String(i.maxVolume || 15), 'aria-label': 'Volume', oninput: () => paint(), onchange: () => attempt(ask('volume.set', { v: +vol.value })) });
      vol.value = i.volume || 0; const paint = () => vol.style.setProperty('--v', (vol.value / (i.maxVolume || 15) * 100) + '%'); paint();
      fill(body, h('div.player', cover(800),
        h('div', { style: 'min-width:0' }, h('h2', { dir: 'auto' }, m.title || m.app), h('p.by', { dir: 'auto' }, m.artist || m.app), controls(), m.dur ? [pos, h('div.times', left, right)] : null, iphone() ? h('div', { style: 'display:flex;gap:12px;margin-top:20px' }, btn('Quieter', 'volume', () => media('quieter')), btn('Louder', 'volume', () => media('louder'))) : h('div.vol', { style: 'margin-top:20px' }, icon('volume'), vol))));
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
      fill(box, nav ? h('div.navcard', { style: 'margin-bottom:18px;border-radius:30px;background:linear-gradient(180deg,#19bd90,#057a5e);box-shadow:inset 0 1px .5px rgba(255,255,255,.7)' }, h('span.arrow', icon('maps')), h('div', h('h3', nav.title), h('p', nav.text))) : null,
        h('label.field', { style: 'min-height:60px;border-radius:30px;font-size:19px;margin-top:10px' }, icon('maps'), to),
        h('div', { style: 'display:flex;gap:11px;margin:15px 0 24px;flex-wrap:wrap' }, btn('Start directions', 'maps', () => start('drive'), 'go'), btn('Show on map', null, () => start('show'))),
        past().map(p => h('button.row', { onclick: () => { to.value = p; to.focus(); } }, h('div.face', { style: '--f:#0ba587' }, icon('pin')), h('div', h('h3.cut', { dir: 'auto' }, p)))),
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
  const v = h('div.viewer', h('div.bar', name, btn('Use as wallpaper', 'palette', async () => { if (items[i].video) return toast('Pick a photo, not a video.', true); toast('Getting the photo'); await attempt(act('wallpaper', { device: dev.id, id: items[i].id }), 'That’s your wallpaper now'); }), btn('Save to laptop', 'save', () => attempt(ask('photo.get', { id: items[i].id }), 'Saving to your laptop'), 'go'), iconBtn('Close', 'x', close)), stage,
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
  const el = page('Notifications', btn('Clear all', null, () => attempt(ask('notif.clear'))), h('div.body', list));
  const me = {
    el, update(force) {
      const l = real(dev.notifs), now = JSON.stringify(l);
      if (now === sig && !force) return; sig = now;
      el.querySelector('.head .btn').disabled = !l.length;
      if (dev.info && !dev.info.caps?.notifs) return void fill(list, iphone() ? empty('alerts', ...radioState(dev.radio || {}), btn('See what to do', 'bt', () => go('iphone'), 'go')) : empty('alerts', 'Notifications are off', 'Open Tandem on your phone and turn on Notifications to see and answer them here.'));
      const had = document.activeElement?.dataset?.reply;
      fill(list, l.length ? l.map(n => {
        const acts = n.actions || [], rep = acts.find(a => a.reply), open = rep && replying === n.key;
        const send = async () => { const t = draft[n.key]?.trim(); if (!t) return; if (await attempt(ask('notif.action', { key: n.key, i: rep.i, text: t }), 'Sent')) { delete draft[n.key]; replying = null; me.update(true); } };
        const box = open && h('input', { placeholder: 'Reply to ' + (n.title || n.app), dir: 'auto', 'data-reply': n.key, oninput: e => { draft[n.key] = e.target.value; }, onkeydown: e => e.key === 'Enter' && send() });
        if (box) { box.value = draft[n.key] || ''; if (had === n.key || !had) setTimeout(() => box.focus()); }
        return h('article.note', appPic(n), h('div', { style: 'min-width:0' }, h('div.meta', `${n.app}, ${when(n.time)}`), h('h3', { dir: 'auto' }, n.title || n.app)),
          n.fixed ? h('span') : h('button.close', { title: 'Dismiss', 'aria-label': 'Dismiss', onclick: () => attempt(ask('notif.dismiss', { key: n.key })) }, icon('x')),
          h('div.text', { dir: 'auto' }, n.text),
          h('div.acts', open ? [h('div.field', box), btn('Send', 'send', send, 'go small')] : null,
            acts.filter(a => !(a.reply && open)).map(a => btn(a.title, null, () => { if (a.reply) { replying = n.key; me.update(true); } else attempt(ask('notif.action', { key: n.key, i: a.i })); }, 'small')),
            iphone() ? null : btn('Open on phone', 'screen', () => startScreen({ notif: n.key }), 'small')));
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
  const tools = h('div.tools', [['Back', 'back', 'back'], ['Home', 'circle', 'home'], ['Open apps', 'recents', 'recents'], ['Notifications', 'shade', 'shade'], ['Lock', 'lock', 'lock']].map(([t, ic, n]) => h('button.kn', { title: t, 'aria-label': t, onclick: () => { nav(n); cv.focus(); } }, icon(ic))), h('button.kn', { title: 'Screenshot', 'aria-label': 'Screenshot', onclick: screenshot }, icon('shot')));
  const el = page('Phone screen', [iconBtn('Full screen', 'full', () => document.fullscreenElement ? document.exitFullscreen() : document.documentElement.requestFullscreen()), btn('Stop sharing', null, () => { attempt(ask('mirror.stop')); go('home'); })], stage);
  let sock, dec, setup, live = false, gone = false, shown = '', waitKey = true, asked = 0;

  function show(state) {
    if (shown === state) return; shown = state;
    if (state === 'live') { fill(stage, h('div.device', cv), tools); cv.focus({ preventScroll: true }); }
    else if (state === 'waiting') fill(stage, empty('screen', 'Say yes on your phone', 'Your phone is asking to share its screen. Choose the whole screen, then tap Start. Android asks this every time.'));
    else if (state === 'error') fill(stage, empty('warning', me.why, '', btn('Try again', null, () => me.open({}), 'go')));
    else fill(stage, empty('screen', 'See and use your phone here', '', btn('Show my phone’s screen', 'screen', () => me.open({}), 'go')));
  }
  const lostIt = () => { if (sock?.readyState === 1) sock.send('key'); };
  function decode(buf) {
    const b = new Uint8Array(buf), flag = b[0], data = b.subarray(9);
    if (flag & 1) {
      for (let i = 0; i + 7 < data.length; i++) if (!data[i] && !data[i + 1] && data[i + 2] === 1 && (data[i + 3] & 31) === 7) {
        const codec = 'avc1.' + [4, 5, 6].map(k => data[i + k].toString(16).padStart(2, '0')).join('');
        if (dec && dec.state !== 'closed') dec.close();
        dec = new VideoDecoder({ output: paint, error: e => { console.warn('video', e.message); waitKey = true; if (setup) decode(setup); lostIt(); } });
        dec.configure({ codec, optimizeForLatency: true }); waitKey = true; setup = buf;
        return;
      }
      return;
    }
    if (!dec || dec.state !== 'configured' || (waitKey && !(flag & 2))) return;
    if (dec.decodeQueueSize > 8 && !(flag & 2)) { waitKey = true; return lostIt(); } // behind: jump to the next full picture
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
        if (w.panel) await ask('ctl.panel', { what: w.panel });
        if (w.cal) await ask('cal.open', { id: w.cal, at: w.at });
        me.update();
      } catch (e) {
        if (e.code === 'tapphone') return toast(e.message);
        if (live) return toast(e.message, true, fixFor(e));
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
const picker = h('input', { type: 'file', multiple: true, hidden: true, onchange: () => { sendFiles([...picker.files], view?.folder?.()); picker.value = ''; } });
document.body.append(picker);
let queue = Promise.resolve();
function sendFiles(files, dir = '') {
  if (!dev) return;
  if (!files.length) return;
  if (!dev.online && dev.kind !== 'iphone') return toast(problems.offline, true);
  const d = dev;
  if (viewName !== 'files') go('files');
  if (dir) toast(files.length === 1 ? 'Copying to your phone' : `Copying ${files.length} files to your phone`, false, null, 'upload');
  for (const f of files) queue = queue.then(async () => {
    try {
      const r = await fetch('send?' + new URLSearchParams({ d: d.id, name: f.name, size: f.size, mime: f.type, dir }), { method: 'POST', headers: { 'Content-Type': 'application/octet-stream' }, body: f });
      const j = await r.json().catch(() => ({})); if (!r.ok && j.error !== 'cancelled') toast(`${f.name}: ${explain(j.error)}`, true);
    } catch { toast(`Couldn’t read ${f.name}. Folders can’t be sent; zip them first.`, true); }
  });
}
let dragging = 0;
addEventListener('dragenter', e => { if (e.dataTransfer?.types.includes('Files') && dev) { dragging++; $('#drop').hidden = false; } });
addEventListener('dragleave', () => { if (--dragging <= 0) { dragging = 0; $('#drop').hidden = true; } });
addEventListener('dragover', e => e.preventDefault());
addEventListener('drop', e => { e.preventDefault(); dragging = 0; $('#drop').hidden = true; sendFiles([...(e.dataTransfer?.files || [])], view?.folder?.()); });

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
      fill(list, S.clips.map(c => h('div.clipi', h('div', h('div.two', { dir: 'auto' }, c.text), h('small', `${c.from === 'pc' ? 'This computer' : S.devices.find(d => d.id === c.from)?.name || 'Phone'}, ${when(new Date(c.at))}`)),
        /^https?:\/\/\S+$/.test(c.text.trim()) ? btn('Open', null, () => window.open(c.text.trim(), '_blank', 'noopener'), 'small') : null,
        dev.info?.v && /^https?:\/\/\S+$/.test(c.text.trim()) ? iconBtn('Open on the phone', 'screen', () => attempt(ask('url.open', { url: c.text.trim() }), 'Opened on your phone')) : null, iconBtn('Copy', 'copy', () => attempt(act('copy', { text: c.text }), 'Copied')))));
    },
  };
};

// ---- connecting a phone ----
function drawCode(rows) {
  let d = ''; const size = rows.length;
  rows.forEach((r, y) => { for (let x = 0; x < size; x++) if (r[x] === '1') { let w = 1; while (r[x + w] === '1') w++; d += `M${x} ${y}h${w}v1h-${w}z`; x += w; } });
  const q = svg('code', size, () => [['path', { d }]]); q.setAttribute('role', 'img'); q.setAttribute('aria-label', 'Code to scan with your phone'); q.setAttribute('shape-rendering', 'crispEdges');
  return q;
}
VIEWS.pair = () => {
  const card = h('div.card.glass', { 'data-g': 'sheet' }), el = h('div.welcome', card);
  const me = { el, paired: { before: S.pairedAs || '' }, update() {} };
  let n = 0, timer = 0;
  me.leave = () => clearTimeout(timer);
  (async function load() {
    let p; try { p = await act('pair'); } catch (e) { return void fill(card, failed(e, load)); }
    if (viewName !== 'pair') return;
    const a = p.addresses[n % p.addresses.length];
    const qr = drawCode(a.qr);
    fill(card, h('div.pair', h('div.qr', { 'data-url': a.url }, qr), h('div', h('h1', S.devices.length ? 'Connect another phone' : 'Point your phone’s camera at this code'),
      h('ol', h('li', h('div', h('b', 'Same Wi‑Fi'), h('p', 'Put the phone on the same Wi‑Fi as this computer.'))),
        h('li', h('div', h('b', 'Scan and tap the link'), h('p', 'Use the normal camera app, on a Samsung or an iPhone.'))),
        h('li', h('div', h('b', 'Follow the page that opens'), h('p', 'A Samsung installs the Tandem app from this computer. An iPhone needs no app.')))),
      h('p.help', 'If the page doesn’t open, click Allow if Windows asks about the network', p.addresses.length > 1 ? [', or ', h('button.link', { onclick: () => { n++; load(); } }, 'try a different code')] : null, '.'),
      S.bluetooth || S.devices.length ? h('div', { style: 'margin-top:20px;display:flex;gap:10px;flex-wrap:wrap' }, S.devices.length ? btn('Back', 'back', () => go('home')) : null, S.bluetooth ? btn('iPhone over Bluetooth', 'bt', () => go('iphone')) : null) : null)));
    timer = setTimeout(load, Math.max(60000, new Date(p.expires) - Date.now() - 60000));
  })();
  return me;
};

// ---- an iPhone's texts and notifications, over Bluetooth ----
// What to tell about the connection: a title, and what to do.
function radioState(r, texts) {
  const me = S.settings.name, st = texts ? r.texts : r.notes !== 'ready' ? r.notes : r.texts;
  if (st === 'off') return ['Bluetooth is off on this laptop', 'Turn it on in Windows, and the iPhone connects by itself.'];
  if (st === 'blocked') return ['The iPhone isn’t sharing them yet', `Two switches are off on it. Click to see where they are.`];
  if (st === 'missing') return ['The iPhone isn’t sharing them yet', 'It needs a switch, or to be paired again. Click to see how.'];
  if (st === 'away') return ['Looking for your iPhone', 'Keep it near this laptop with Bluetooth on. It connects by itself.'];
  return ['Connecting to your iPhone', 'This can take half a minute.'];
}
VIEWS.iphone = () => {
  const card = h('div.card.glass', { 'data-g': 'sheet', style: 'max-width:900px;width:100%' }), el = h('div.welcome', card);
  let timer = 0, found = null, sig = '', gone = false;
  const again = () => attempt(act('bt.again', { device: dev?.id }), 'Trying again');
  const use = async f => { const r = await attempt(act('bt.use', { device: iphone() ? dev.id : '', id: f.addr, text: f.name })); if (r) { if (r.device !== dev?.id) { chosen = r.device; store('device', chosen); } toast('Connecting to ' + f.name, false, null, 'bt'); } };
  const step = (title, ...more) => h('li', h('div', h('b', title), more));
  const WORDS = { ready: 'Working', waiting: 'Connecting', away: 'Looking for the iPhone', off: 'Bluetooth is off', blocked: 'Off on the iPhone', missing: 'Not shared yet' };
  function draw() {
    const r = iphone() ? dev.radio : null, now = JSON.stringify([r, found, dev?.id]); if (now === sig) return; sig = now;
    if (!r) {
      const l = found?.phones || [], phones = l.some(f => /iphone/i.test(f.name)) ? l.filter(f => /iphone/i.test(f.name)) : l;
      return fill(card, h('div.pair.one', h('div', h('h1', 'Your iPhone’s texts and notifications'), h('p.help', { style: 'margin-top:8px' }, 'They come over Bluetooth, the way a car gets them. Nothing is installed on the iPhone.'),
        h('ol', step('Open Bluetooth on the iPhone', h('p', 'Settings, then Bluetooth. Leave that screen open.')),
          step('Pair it with this laptop', h('p', found?.off ? 'Bluetooth is off on this laptop. Turn it on first.' : 'In the window that opens, choose Bluetooth and pick the iPhone. The same number shows on both: tap Pair, and allow what the iPhone asks.'), btn('Add the iPhone', 'bt', () => attempt(act('bt.add')), phones.length ? 'small' : 'go small', { style: 'margin-top:10px' })),
          step('Pick it here', phones.length ? h('div.phones', phones.map(f => btn(f.name, 'screen', () => use(f), 'go small'))) : h('p', found ? 'It shows up here once it’s paired.' : 'Looking for paired phones'))),
        h('div', { style: 'margin-top:22px' }, btn('Back', 'back', () => go('home'))))));
    }
    const all = [r.notes, r.texts, r.contacts].every(x => x === 'ready'), ask = [r.notes, r.texts, r.contacts].some(x => x === 'blocked' || x === 'missing');
    const line = (ic, title, st) => h('div.opt', h('span.st' + (st === 'ready' ? '.ok' : st === 'blocked' || st === 'missing' ? '.no' : ''), icon(st === 'ready' ? 'check' : ic)), h('div', h('h3', title), h('p', WORDS[st] || st)));
    fill(card, h('div.pair.one', h('div', h('h1', all ? 'Everything works' : r.name || 'Your iPhone'), h('p.help', { style: 'margin-top:8px' }, all ? 'Texts, notifications, calls and music from your iPhone are on this laptop now.' : ask ? 'Almost there. The iPhone still has to share a few things.' : 'Keep the iPhone near this laptop and unlocked.'),
      h('div.box', { style: 'margin-top:18px' }, line('alerts', 'Notifications, calls and music', r.notes), line('messages', 'Texts', r.texts), line('person', 'Contacts', r.contacts)),
      ask ? [h('ol', step('On the iPhone, open Settings, then Bluetooth', h('p', `Tap the small i next to ${S.settings.name}.`)), step('Turn on every switch there', h('p', 'Share System Notifications, Show Notifications and Sync Contacts.')),
        step('A switch is missing?', h('p', 'Tap Forget This Device there, remove the iPhone in Windows’ Bluetooth settings too, and pair them again while Tandem is open.'), btn('Add the iPhone', 'bt', () => attempt(act('bt.add')), 'small', { style: 'margin-top:10px' }))),
        h('p.help', 'Do you also use Microsoft’s Phone Link with this iPhone? Disconnect it there, because only one program at a time can read the texts.')] : null,
      h('div', { style: 'display:flex;gap:10px;margin-top:22px;flex-wrap:wrap' }, all ? btn('Open Messages', 'messages', () => go('messages'), 'go') : btn('Try again', 'update', again, 'go'), all ? null : btn('Copy a report', 'copy', () => attempt(act('bt.report'), 'Copied. Paste it to whoever is helping you.'), '', { title: 'What the connection did, without any messages in it' }), btn('Back', 'back', () => go('home')), btn('Stop using Bluetooth', null, () => attempt(act('bt.stop', { device: dev.id }), 'Tandem let go of the iPhone'))))));
  }
  async function look() { if (!(iphone() && dev.radio)) { try { found = await act('bt.phones'); } catch (e) { toast(e.message, true); } } if (gone) return; draw(); timer = setTimeout(look, 3000); }
  act('bt.invite').catch(() => {}); look();
  return { el, update: draw, leave() { gone = true; clearTimeout(timer); } };
};

addEventListener('keydown', e => {
  if (e.key === 'Escape' && viewName !== 'home' && dev && !document.querySelector('.viewer')) { if (document.activeElement?.tagName === 'INPUT' && document.activeElement.value) return document.activeElement.blur(); go('home'); }
});
setTimeout(connect);
