'use strict';
/* The screens that control the phone: Controls, Camera, Calendar, Clock, Files and Settings. */

// ---- controls ----
// A thick slider that fills from the bottom. It follows the finger, and tells
// the phone a few times a second.
function tall(name, ic, colour, get, send, max = 100) {
  const fillEl = h('i'), num = h('em'), el = h('div.m.y2.vs.glass', { 'data-g': 'panel', role: 'slider', tabindex: 0, 'aria-label': name, 'aria-valuemin': 0, 'aria-valuemax': max, style: `--c:${colour}` }, fillEl, num, icon(ic));
  let v = 0, held = false, sent = 0, timer = 0;
  const show = () => { const p = v / max; el.style.setProperty('--v', p * 100 + '%'); el.style.setProperty('--t', p > .84 ? '#1a2036' : 'var(--ink)'); num.textContent = Math.round(p * 100) + '%'; el.setAttribute('aria-valuenow', Math.round(v)); };
  const tell = () => { clearTimeout(timer); const wait = Math.max(0, 110 - (Date.now() - sent)); timer = setTimeout(() => { sent = Date.now(); send(v); }, wait); };
  const at = e => { const r = el.getBoundingClientRect(); v = Math.max(0, Math.min(max, (r.bottom - e.clientY) / r.height * max)); show(); tell(); };
  let offset = 0;
  el.onpointerdown = e => { held = true; el.setPointerCapture(e.pointerId); at(e); };
  el.onpointermove = e => { if (held) at(e); };
  el.onpointerup = el.onpointercancel = () => { setTimeout(() => { held = false; }, 700); };
  el.onkeydown = e => { const d = { ArrowUp: 1, ArrowRight: 1, ArrowDown: -1, ArrowLeft: -1 }[e.key]; if (d) { e.preventDefault(); v = Math.max(0, Math.min(max, v + d * max / 15)); show(); tell(); } };
  el.addEventListener('wheel', e => { e.preventDefault(); held = true; v = Math.max(0, Math.min(max, v - Math.sign(e.deltaY) * max / 20)); show(); tell(); clearTimeout(offset); offset = setTimeout(() => { held = false; }, 900); }, { passive: false });
  return { el, update() { const x = get(); el.classList.toggle('off', x == null); if (!held && x != null) { v = x; show(); } } };
}
const volume = (k, v) => attempt(ask('ctl.set', { k: 'vol.' + k, v: Math.round(v) }));
VIEWS.controls = () => {
  const vols = () => dev.info?.volumes || {};
  const bright = tall('Brightness', 'sun', '#ffab00', () => dev.info?.bright == null ? null : dev.info.bright * 100, v => attempt(ask('ctl.set', { k: 'bright', v: v / 100 })));
  const loud = tall('Media volume', 'volume', '#1f6bff', () => vols().media ? vols().media[0] / vols().media[1] * 100 : null, v => volume('media', v / 100 * vols().media[1]));
  const net = [['Wi‑Fi', 'wifi', 'wifi', () => true, '#1f6bff'], ['Bluetooth', 'bt', 'bluetooth', i => i.bt, '#1f6bff'], ['Hotspot', 'hotspot', 'hotspot', () => false, '#12a95b'], ['Airplane', 'plane', 'airplane', i => i.airplane, '#ff8a1f']];
  const conn = h('div.m.x2.y2.conn.glass', { 'data-g': 'panel' }), now = h('div.m.x2.y2.ccnow.glass', { 'data-g': 'panel' }), ringer = h('div.m.x2.ringer.glass', { 'data-g': 'panel' });
  const stat = h('div.m.x3.stat.glass', { 'data-g': 'panel' }), other = h('div.m.x3.hs.glass', { 'data-g': 'panel' });
  const toggles = ['torch', 'dnd', 'rotate'].map(k => { const b = h('button.m.glass', { 'data-g': 'knob' }); return { k, b }; });
  const plain = (name, ic, f) => h('button.m.glass', { 'data-g': 'knob', onclick: f }, icon(ic), h('span', name));
  const sliders = [['ring', 'ring', 'Ringer'], ['alarm', 'alarm', 'Alarms'], ['call', 'talk', 'Calls']].map(([k, ic, name]) => {
    const r = h('input', { type: 'range', min: '0', 'aria-label': name + ' volume', oninput: () => { r.held = Date.now(); paint(); }, onchange: () => { r.held = Date.now(); volume(k, +r.value); } });
    const paint = () => r.style.setProperty('--v', (r.value / (r.max || 1) * 100) + '%');
    return { k, r, paint, row: h('label', icon(ic), name, r) };
  });
  fill(other, sliders.map(s => s.row));
  const url = h('input', { placeholder: 'Open a link on the phone', 'aria-label': 'Link', onkeydown: e => e.key === 'Enter' && openLink() });
  const openLink = async () => { let u = url.value.trim(); if (!u) return toast('Paste a link first.', true); if (!/^[a-z]+:/i.test(u)) u = 'https://' + u; if (await attempt(ask('url.open', { url: u }), 'Opened on your phone')) url.value = ''; };
  const el = h('div.cc', conn, now, bright.el, loud.el,
    toggles.map(t => t.b), ringer, plain('Lock', 'lock', () => attempt(ask('ctl.set', { k: 'lock', v: true }), 'Your phone is locked')),
    plain('Screenshot', 'shot', screenshot), plain('Camera', 'camera', e => go('camera')), plain('Wake up', 'power', () => attempt(ask('wake'), 'The screen is on')), h('div.m.x3.linkbox.glass', { 'data-g': 'panel' }, h('div.field', icon('link'), url), iconBtn('Open', 'send', openLink, 'go')),
    stat, other);
  let sig = '';
  return {
    el, update() {
      const i = dev.info || {}, m = dev.media; bright.update(); loud.update();
      for (const s of sliders) { const v = vols()[s.k]; s.r.disabled = !v; if (v && Date.now() - (s.r.held || 0) > 1200) { s.r.max = v[1]; s.r.value = v[0]; s.paint(); } }
      const now_ = JSON.stringify([i, m && [m.title, m.playing, m.art, m.artist], dev.online]); if (now_ === sig) return; sig = now_;
      if (!dev.online) return void toast(problems.offline, true);
      fill(conn, net.map(([name, ic, what, on, k]) => h('button', { onclick: () => startScreen({ panel: what }), title: `Open ${name} on the phone` }, h('span.kn' + (on(i) ? '.on' : ''), { style: `--k:${k}` }, icon(ic)), name)));
      for (const { k, b } of toggles) {
        const [name, ic, colour, get, put] = SWITCHES[k], on = !!get(i), missing = k === 'torch' && i.v && i.torch == null;
        b.dataset.g = on ? 'lit' : 'knob'; b.className = 'm glass' + (on ? ' lit' : ''); b.style.setProperty('--k', colour); b.disabled = missing; b.setAttribute('aria-pressed', on); b.onclick = () => put(!on);
        fill(b, icon(ic), h('span', name));
      }
      fill(ringer, [['normal', 'alerts', 'Sound'], ['vibrate', 'vibrate', 'Vibrate'], ['silent', 'silent', 'Silent']].map(([v, ic, name]) => h('button', { 'aria-pressed': String(i.ringer === v), onclick: () => set('ringer', v) }, icon(ic), name)));
      fill(now, m ? [h('div.top', cover(240), h('div', { style: 'min-width:0' }, h('h3.two', { dir: 'auto' }, m.title || m.app), h('p.cut', { dir: 'auto' }, m.artist || m.app))), controls()]
        : [h('div.top', h('div.art', { style: 'display:grid;place-items:center;font-size:30px' }, icon('music')), h('div', h('h3', 'Nothing playing'))), h('p', 'Start a song on your phone and it shows up here.')]);
      const used = i.storage ? 1 - i.storage[0] / i.storage[1] : 0;
      fill(stat, h('div', h('b', i.battery + '%'), h('span', i.charging ? i.chargeMins ? `Full in ${hoursLeft(i.chargeMins)}` : 'Charging' : 'Battery'), h('div.bar2', h('i', { style: `width:${i.battery}%` }))),
        i.storage ? h('div', h('b', bytes(i.storage[0])), h('span', 'free space'), h('div.bar2', h('i', { style: `width:${used * 100}%` }))) : null,
        i.temp ? h('div', h('b', Math.round(US ? i.temp * 1.8 + 32 : i.temp) + '°'), h('span', i.temp > 41 ? 'Hot' : i.temp > 37 ? 'Warm' : 'Temperature'), h('div.bar2', h('i', { style: `width:${Math.min(100, Math.max(8, (i.temp - 15) * 3))}%;${i.temp > 41 ? 'background:#ff4d5a' : ''}` }))) : null);
    },
  };
};
const US = /^en-(US|LR)|^my/.test(navigator.language || '');

// ---- a live picture, from the camera ----
class Live {
  constructor(from, canvas, onframe) { this.from = from; this.cv = canvas; this.cx = canvas.getContext('2d', { alpha: false }); this.onframe = onframe; this.waitKey = true; this.turn = 0; this.flip = false; this.frames = 0; this.watch(); }
  watch() {
    if (this.gone) return;
    const s = this.sock = new WebSocket(`ws://${location.host}/video?from=${this.from}&d=${encodeURIComponent(dev.id)}`); s.binaryType = 'arraybuffer';
    s.onmessage = e => { try { this.decode(e.data); } catch (x) { console.warn('video', x.message); this.waitKey = true; } };
    s.onclose = () => { if (!this.gone) setTimeout(() => this.watch(), 700); };
  }
  decode(buf) {
    const flag = new Uint8Array(buf, 0, 1)[0], data = new Uint8Array(buf, 9);
    if (flag & 1) {
      for (let i = 0; i + 7 < data.length; i++) if (!data[i] && !data[i + 1] && data[i + 2] === 1 && (data[i + 3] & 31) === 7) {
        if (this.dec && this.dec.state !== 'closed') this.dec.close();
        this.dec = new VideoDecoder({ output: f => this.paint(f), error: e => { console.warn('video', e.message); this.waitKey = true; if (this.setup) this.decode(this.setup); this.lost(); } });
        this.dec.configure({ codec: 'avc1.' + [4, 5, 6].map(k => data[i + k].toString(16).padStart(2, '0')).join(''), optimizeForLatency: true }); this.waitKey = true; this.setup = buf; return;
      }
      return;
    }
    const d = this.dec; if (!d || d.state !== 'configured' || (this.waitKey && !(flag & 2))) return;
    if (d.decodeQueueSize > 6 && !(flag & 2)) { this.waitKey = true; return this.lost(); }
    this.waitKey = false; d.decode(new EncodedVideoChunk({ type: flag & 2 ? 'key' : 'delta', timestamp: Number(new DataView(buf).getBigUint64(1)), data }));
  }
  paint(f) { // the camera's picture lies on its side; turn says how far
    const side = this.turn % 180 !== 0, w = side ? f.displayHeight : f.displayWidth, t = side ? f.displayWidth : f.displayHeight, c = this.cx;
    if (this.cv.width !== w || this.cv.height !== t) { this.cv.width = w; this.cv.height = t; }
    c.save(); c.translate(w / 2, t / 2); if (this.flip) c.scale(-1, 1); c.rotate(this.turn * Math.PI / 180); c.drawImage(f, -f.displayWidth / 2, -f.displayHeight / 2); c.restore(); f.close();
    if (!this.frames++) this.onframe?.();
  }
  lost() { if (this.sock?.readyState === 1) this.sock.send('key'); }
  close() { this.gone = true; this.sock?.close(); if (this.dec && this.dec.state !== 'closed') this.dec.close(); }
}
VIEWS.camera = () => {
  const cv = h('canvas', { width: 720, height: 960, 'aria-label': 'What your phone’s camera sees' }), white = h('div.flashw'), finder = h('div.finder'), zooms = h('div.zooms'), last = h('button.lastshot', { title: 'Open the last photo', hidden: true });
  const torch = h('button.kn', { title: 'Light', 'aria-label': 'Light', onclick: () => attempt(ask('cam.set', { torch: !dev.camera?.torch })) }, icon('flash'));
  let timed = false, busy = false, live = null, sig = '', stale = '';
  const timer = h('button.kn', { title: '3 second timer', 'aria-label': '3 second timer', onclick: () => { timed = !timed; timer.classList.toggle('on', timed); } }, icon('timer'));
  const el = page('Camera', btn('Photos', 'photos', () => go('photos')), h('div.cam', finder, h('div.shutter', timer, torch, h('button.snap', { title: 'Take a photo (Space)', 'aria-label': 'Take a photo', onclick: shoot }), h('button.kn', { title: 'Switch camera', 'aria-label': 'Switch camera', onclick: () => attempt(ask('cam.flip')) }, icon('flip')), last)));
  async function shoot() {
    if (busy || !dev.camera) return; busy = true;
    if (timed) for (const n of [3, 2, 1]) { const c = h('div.count', String(n)); finder.append(c); if (smooth) c.animate([{ scale: 1.3, opacity: 0 }, { scale: 1, opacity: 1, offset: .25 }, { opacity: 0, scale: .9 }], { duration: 1000 }); await new Promise(r => setTimeout(r, 1000)); c.remove(); }
    white.animate([{ opacity: .9 }, { opacity: 0 }], { duration: 380, easing: 'ease-out' });
    const r = await attempt(ask('cam.shoot')); busy = false;
    if (r?.name) expect(r.name, t => { last.hidden = false; last.style.backgroundImage = `url("img/saved?id=${t.id}")`; last.onclick = () => attempt(act('open', { id: t.id })); toast('Saved on your laptop and your phone'); });
  }
  const keys = e => { if (e.code === 'Space' && !/INPUT|TEXTAREA|BUTTON/.test(document.activeElement?.tagName)) { e.preventDefault(); shoot(); } };
  addEventListener('keydown', keys);
  cv.onclick = e => { const r = cv.getBoundingClientRect(), x = (e.clientX - r.left) / r.width, y = (e.clientY - r.top) / r.height, b = finder.getBoundingClientRect(); const f = h('div.focus', { style: `left:${e.clientX - b.left}px;top:${e.clientY - b.top}px` }); finder.append(f); setTimeout(() => f.remove(), 900); ask('cam.focus', { x, y }).catch(() => {}); };
  finder.addEventListener('wheel', e => { e.preventDefault(); const c = dev.camera; if (c) zoom(Math.max(c.min, Math.min(c.max, (want || c.zoom) * (e.deltaY < 0 ? 1.08 : 1 / 1.08)))); }, { passive: false });
  let want = 0, zt = 0;
  const zoom = z => { want = z; clearTimeout(zt); zt = setTimeout(() => { ask('cam.set', { zoom: want }).catch(() => {}); setTimeout(() => { want = 0; }, 800); }, 60); };
  async function open() {
    stale = JSON.stringify(dev.camera || null); fill(finder, empty('camera', 'Starting the camera', 'It opens on your phone too, so you can see what it sees.'));
    try { await ask('cam.start'); } catch (e) { fill(finder, e.code === 'tapphone' ? empty('camera', 'Tap the notification on your phone', 'Android asks for that when the phone is locked.') : failed(e, open)); }
  }
  const me = {
    el, update() {
      const c = dev.camera, now = JSON.stringify([c, dev.online]); if (now === sig) return; sig = now;
      if (!dev.online) { live?.close(); live = null; return void fill(finder, failed(new Error(problems.offline))); }
      if (c?.state !== 'on') { if (live || (c && JSON.stringify(c) !== stale)) { live?.close(); live = null; fill(finder, empty('camera', 'The camera is off', c?.why || 'It was closed on the phone.', btn('Turn it on', 'camera', open, 'go'))); } return; }
      if (!live) { live = new Live('camera', cv, () => fill(finder, cv, zooms, white)); }
      live.turn = c.turn || 0; live.flip = c.facing === 'front'; torch.disabled = !c.flash; torch.classList.toggle('on', !!c.torch); torch.style.setProperty('--k', '#ff9d0a');
      const steps = [...new Set([c.min < 1 ? c.min : 1, 1, 2, 5, 10].filter(z => z <= c.max + .01 && z >= c.min - .01))], near = steps.reduce((a, b) => Math.abs(b - c.zoom) < Math.abs(a - c.zoom) ? b : a, 1);
      zooms.hidden = steps.length < 2; fill(zooms, steps.map(z => h('button', { 'aria-pressed': String(z === near), onclick: () => zoom(z) }, (z === near ? Math.round(c.zoom * 10) / 10 : Math.round(z * 10) / 10) + (z === near ? '×' : ''))));
    },
    leave() { removeEventListener('keydown', keys); live?.close(); live = null; ask('cam.stop').catch(() => {}); },
    get frames() { return live?.frames || 0; },
  };
  setTimeout(open);
  return me;
};

// ---- calendar ----
VIEWS.calendar = () => {
  const now = new Date(), mid = (y, m, d) => new Date(y, m, d).getTime();
  let year = now.getFullYear(), month = now.getMonth(), day = midnight(now), events = [], adding = false, err = null;
  const grid = h('div.month'), list = h('div.agenda');
  const el = page('Calendar', btn('New event', 'plus', () => { adding = !adding; draw(); }, 'go'), h('div.split', { style: 'grid-template-columns:minmax(320px,42%) minmax(0,1fr)' }, grid, list));
  const firstDay = (() => { try { const w = new Intl.Locale(navigator.language); return ((w.getWeekInfo?.() || w.weekInfo)?.firstDay || 7) % 7; } catch { return 0; } })();
  const start = () => { const f = new Date(year, month, 1); return new Date(year, month, 1 - (f.getDay() - firstDay + 7) % 7); };
  const covers = (e, d) => e.start < d + 864e5 && (e.end > d || e.start >= d);
  async function load() {
    try { const s = start(); events = (await ask('cal.list', { from: s.getTime(), to: s.getTime() + 43 * 864e5 })).sort((a, b) => a.start - b.start); err = null; } catch (e) { err = e; }
    draw();
  }
  const move = n => { const d = new Date(year, month + n, 1); year = d.getFullYear(); month = d.getMonth(); load(); };
  function draw() {
    const s = start(), names = Array.from({ length: 7 }, (_, i) => new Intl.DateTimeFormat([], { weekday: 'narrow' }).format(new Date(2026, 1, 1 + firstDay + i)));
    fill(grid, h('header', h('h2', new Intl.DateTimeFormat([], { month: 'long', year: 'numeric' }).format(new Date(year, month, 1))), iconBtn('Earlier', 'left', () => move(-1)), btn('Today', null, () => { year = now.getFullYear(); month = now.getMonth(); day = midnight(Date.now()); load(); }, 'small'), iconBtn('Later', 'right', () => move(1))),
      h('div.days', names.map(n => h('span', n)), Array.from({ length: 42 }, (_, i) => {
        const d = mid(s.getFullYear(), s.getMonth(), s.getDate() + i), x = new Date(d), some = events.some(e => covers(e, d));
        return h('button', { class: (x.getMonth() !== month ? 'out ' : '') + (d === midnight(Date.now()) ? 'today' : ''), 'aria-pressed': String(d === day), 'aria-label': FULL.format(x), onclick: () => { day = d; draw(); } }, String(x.getDate()), some ? h('i') : null);
      })));
    if (err) return void fill(list, failed(err, load));
    const out = [];
    if (adding) out.push(form());
    const of = events.filter(e => covers(e, day)); out.push(h('h2', dayAhead(day) + (day - midnight(Date.now()) < 7 * 864e5 && day >= midnight(Date.now()) ? ', ' + DATE.format(day) : '')));
    out.push(...of.map(card)); if (!of.length) out.push(h('p', { style: 'color:var(--ink2)' }, 'Nothing planned.'));
    const later = events.filter(e => e.start >= day + 864e5).slice(0, 8); let h2 = '';
    for (const e of later) { const n = dayAhead(e.start) + (e.start - Date.now() < 6 * 864e5 ? ', ' + DATE.format(e.start) : ''); if (n !== h2) out.push(h('h2', h2 = n)); out.push(card(e)); }
    fill(list, out);
  }
  const card = e => h('button.ev', { style: `--e:${e.color || '#1f6bff'};width:100%`, onclick: () => startScreen({ cal: e.id, at: e.start }), title: 'Open on the phone' }, h('i'), h('div', { style: 'min-width:0' }, h('h3.cut', { dir: 'auto' }, e.title || 'Busy'), h('p.cut', span(e) + (e.where ? ', ' + e.where : ''))));
  function form() {
    const d = new Date(day), pad = n => String(n).padStart(2, '0'), next = new Date().getHours() + 1;
    const title = h('input', { placeholder: 'What’s happening', dir: 'auto', 'data-focus': true }), where = h('input', { placeholder: 'Place (optional)', dir: 'auto' }), date = h('input', { type: 'date' }), from = h('input', { type: 'time' }), to = h('input', { type: 'time' });
    date.value = `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`; from.value = pad(Math.min(next, 22)) + ':00'; to.value = pad(Math.min(next, 22) + 1) + ':00';
    const save = async () => {
      if (!title.value.trim()) return toast('Give it a name first.', true);
      const a = new Date(`${date.value}T${from.value}`).getTime(); let b = new Date(`${date.value}T${to.value}`).getTime(); if (!a) return toast('Pick a day and a time.', true); if (!(b > a)) b = a + 36e5;
      if (await attempt(ask('cal.add', { title: title.value.trim(), where: where.value.trim(), start: a, end: b }), 'It’s in your phone’s calendar')) { adding = false; day = midnight(a); agendaAt = 0; load(); }
    };
    setTimeout(() => title.focus());
    return h('div.form', h('div.field', icon('calendar'), title), h('div.field', icon('pin'), where), h('div', h('div.field', date), h('div.field', from), h('div.field', to)), h('div', { style: 'justify-content:flex-end' }, btn('Cancel', null, () => { adding = false; draw(); }), btn('Add it', 'check', save, 'go')));
  }
  draw(); load();
  return { el, event(m) { if (m.t === 'cal' && m.device === dev.id && !adding) load(); } };
};

// ---- clock ----
VIEWS.clock = () => {
  const spin = (max, step, value, label, min = 0) => {
    const i = h('input', { inputMode: 'numeric', maxLength: 2, 'aria-label': label, onfocus: () => i.select(), oninput: () => { i.value = i.value.replace(/\D/g, ''); me.onset?.(); }, onblur: () => put(+i.value || min) });
    const put = v => { i.value = String(v > max ? min : v < min ? max : v).padStart(2, '0'); me.onset?.(); };
    i.onkeydown = e => { const d = { ArrowUp: step, ArrowDown: -step }[e.key]; if (d) { e.preventDefault(); put(+i.value + d); } };
    i.addEventListener('wheel', e => { e.preventDefault(); put(+i.value - Math.sign(e.deltaY) * step); }, { passive: false });
    const me = { put, get v() { return +i.value || 0; }, el: h('div', h('button', { 'aria-label': label + ' up', onclick: () => put(+i.value + step) }, icon('left')), i, h('button', { 'aria-label': label + ' down', onclick: () => put(+i.value - step) }, icon('left'))) };
    me.el.firstChild.firstChild.style.transform = 'rotate(90deg)'; me.el.lastChild.firstChild.style.transform = 'rotate(-90deg)'; put(value);
    return me;
  };
  const h12 = !!new Intl.DateTimeFormat([], { hour: 'numeric' }).resolvedOptions().hour12;
  const hour = spin(h12 ? 12 : 23, 1, 7, 'Hour', h12 ? 1 : 0), min = spin(55, 5, 0, 'Minutes'); let pm = false;
  const half = h('div.seg'), label = h('input', { placeholder: 'Name (optional)', dir: 'auto' }), next = h('p');
  const drawHalf = () => fill(half, ['AM', 'PM'].map(x => h('button', { 'aria-pressed': String((x === 'PM') === pm), onclick: () => { pm = x === 'PM'; drawHalf(); } }, x))); drawHalf();
  const mins = spin(99, 1, 10, 'Minutes'), secs = spin(55, 5, 0, 'Seconds'), tname = h('input', { placeholder: 'Name (optional)', dir: 'auto' });
  const alarm = () => { const hh = h12 ? hour.v % 12 + (pm ? 12 : 0) : hour.v; attempt(ask('alarm.set', { h: hh, m: min.v, name: label.value.trim() }), `Alarm set for ${T.format(new Date().setHours(hh, min.v))}`); };
  const timer = () => { const s = mins.v * 60 + secs.v; if (!s) return toast('Choose how long first.', true); attempt(ask('timer.set', { secs: s, name: tname.value.trim() }), `Timer started for ${clock(s * 1000)}`); };
  return {
    el: h('div.clocks', h('div.glass', { 'data-g': 'panel' }, h('h2', 'Alarm'), next, h('div.spin', hour.el, ':', min.el), h12 ? half : null, h('div.field', label), btn('Set it on the phone', 'alarm', alarm, 'go')),
      h('div.glass', { 'data-g': 'panel' }, h('h2', 'Timer'), h('p', 'It counts down and rings on your phone.'), h('div.spin', mins.el, ':', secs.el), h('div.chips', [1, 5, 10, 15, 30, 60].map(m => btn(m + ' min', null, () => { mins.put(m); secs.put(0); }, 'small'))), h('div.field', tname), btn('Start the timer', 'timer', timer, 'go'))),
    update() { const n = dev.info?.nextAlarm; next.textContent = n ? `The next one rings ${midnight(n) === midnight(Date.now()) ? 'today' : dayAhead(n).toLowerCase() === 'tomorrow' ? 'tomorrow' : dayAhead(n)} at ${T.format(n)}.` : 'No alarm is set.'; },
  };
};

// ---- files ----
const kindOf = n => { const e = n.split('.').pop().toLowerCase(); return { pdf: ['pdf', '#f0344a'], zip: ['zip', '#8d6bff'], rar: ['zip', '#8d6bff'], '7z': ['zip', '#8d6bff'], xls: ['sheet', '#12a05a'], xlsx: ['sheet', '#12a05a'], csv: ['sheet', '#12a05a'], doc: ['doc', '#2f7bff'], docx: ['doc', '#2f7bff'], apk: ['apps', '#25b26a'] }[e] || (/^(mp3|m4a|wav|ogg|flac|aac|opus|amr)$/.test(e) ? ['audio', '#ff5f8a'] : /^(mp4|mov|mkv|webm|avi|3gp)$/.test(e) ? ['video', '#7a5cff'] : /^(jpe?g|png|webp|heic|gif|bmp)$/.test(e) ? ['photos', '#ff9a2e'] : ['file', '#7b879e']); };
let filesTab = 'sent';
VIEWS.files = () => {
  const iph = dev.kind === 'iphone', body = h('div.body'), tools = h('div', { style: 'display:flex;gap:10px' }), seg = h('div.seg'); let sig = '', path = '', items = null, sure = '';
  if (iph) filesTab = 'sent';
  const el = page('Files', [iph ? null : seg, tools], body);
  const tab = t => { filesTab = t; sig = ''; items = null; draw(); if (t === 'phone') open(''); };
  function draw() {
    fill(seg, [['sent', 'Sent and received'], ['phone', 'On the phone']].map(([k, n]) => h('button', { 'aria-pressed': String(filesTab === k), onclick: () => tab(k) }, n)));
    fill(tools, filesTab === 'sent' ? btn('Open the folder', 'folder', () => attempt(act('folder'))) : [btn('New folder', 'newfolder', mkdir), btn('Copy files here', 'upload', () => picker.click(), 'go')]);
  }
  // ---- what's on the phone ----
  async function open(p) { path = p; sure = ''; fill(body, items ? list() : loading()); try { const r = await ask('fs.list', { path: p }); if (path !== p || filesTab !== 'phone') return; items = r.items; path = r.path ?? p; fill(body, list()); } catch (e) { fill(body, failed(e, () => open(p))); } }
  const join = n => path ? path + '/' + n : n;
  async function mkdir() { const n = h('input', { placeholder: 'Name of the folder', dir: 'auto', onkeydown: async e => { if (e.key === 'Enter' && n.value.trim() && await attempt(ask('fs.mkdir', { path: join(n.value.trim()) }))) open(path); if (e.key === 'Escape') { e.stopPropagation(); open(path); } } }); body.prepend(h('div.field', { style: 'margin-bottom:10px' }, icon('newfolder'), n)); n.focus(); }
  function list() {
    const parts = path ? path.split('/') : [];
    const crumbs = h('div.crumbs', h('button', { onclick: () => open('') }, dev.name), parts.map((p, i) => [icon('right'), h('button', { dir: 'auto', onclick: () => open(parts.slice(0, i + 1).join('/')) }, p)]));
    const l = [...items].sort((a, b) => (b.dir ? 1 : 0) - (a.dir ? 1 : 0) || a.name.localeCompare(b.name, undefined, { numeric: true }));
    return [crumbs, l.length ? l.map(f => {
      const p = join(f.name), pic = /\.(jpe?g|png|webp|heic|gif|mp4|mov)$/i.test(f.name), [ic, colour] = f.dir ? ['dir', '#18a5e8'] : kindOf(f.name);
      const get = () => { expect(f.name, t => toast(`${f.name} is on your laptop`, false, ['Open', () => attempt(act('open', { id: t.id }))])); attempt(ask('fs.get', { path: p }), 'Getting ' + f.name); };
      const del = () => { if (sure !== p) { sure = p; fill(body, list()); setTimeout(() => { if (sure === p) { sure = ''; if (filesTab === 'phone' && items) fill(body, list()); } }, 5000); return; } attempt(ask('fs.delete', { path: p }), f.name + ' was deleted from your phone').then(r => r && open(path)); };
      return h('div.row.hover.fsrow', pic ? h('div.face', { style: 'border-radius:14px;--f:' + colour }, picture('', img('file', p, 96, f.date))) : h('div.face', { style: `border-radius:14px;--f:${colour}` }, icon(ic)),
        h('button', { style: 'flex:1;min-width:0', onclick: () => f.dir ? open(p) : get(), title: f.dir ? 'Open' : 'Save to the laptop' }, h('h3.cut', { dir: 'auto' }, f.name), h('p.cut', f.dir ? f.count === 1 ? '1 item' : `${f.count ?? 0} items` : `${bytes(f.size)}, ${when(f.date)}`)),
        sure === p ? btn('Delete for good', 'trash', del, 'stop small') : iconBtn('Delete from the phone', 'trash', del), f.dir ? null : btn('Save', 'save', get, 'small'));
    }) : empty('dir', 'This folder is empty', '')];
  }
  // ---- what was sent ----
  const sent = h('div', { style: 'margin-top:12px' });
  const zone = h('button.zone', { onclick: () => picker.click() }, appIcon('files'), h('div', h('h2', 'Drop photos or files here, or click to choose'), h('p', iph ? 'They wait on this computer until you download them on the iPhone.' : `They’re saved on ${dev.name}: photos and videos in the Gallery, everything else in Downloads.`)));
  draw(); if (filesTab === 'phone') open('');
  return {
    el, folder: () => filesTab === 'phone' && path ? path : '', update() {
      if (filesTab !== 'sent') { const l = S.transfers.filter(t => t.device === dev.id && t.dir === 'out').map(t => t.state).join(); if (sig && sig !== l && !l.includes('active') && items && !sure) open(path); sig = l || ' '; return; }
      const l = S.transfers.filter(t => t.device === dev.id), now = JSON.stringify([l, dev.shared]); if (now === sig) return; sig = now;
      const shared = new Map((dev.shared || []).map(f => [f.id, f]));
      if (zone.parentNode !== body || body.children.length !== 2) fill(body, zone, sent);
      fill(sent, l.length ? l.map(t => {
        const busy = t.state === 'active' || t.state === 'waiting', isIn = t.dir === 'in', sh = shared.get(t.id);
        const text = t.state === 'failed' ? explain(t.error) : t.state === 'cancelled' ? 'Cancelled' : busy ? `${isIn ? 'Receiving' : 'Sending'}, ${bytes(t.done)} of ${bytes(t.size)}` : `${isIn ? 'Saved here' : iph ? (sh ? (sh.taken ? 'Downloaded on the iPhone' : 'Waiting for the iPhone') : 'No longer offered') : 'Sent'}, ${bytes(t.size)}`;
        return h('div.row.hover', h('div.face', { style: '--f:' + (t.state === 'failed' ? '#f0344a' : isIn ? '#14b35f' : '#2f7bff') }, icon(t.state === 'failed' ? 'warning' : isIn ? 'save' : 'upload')),
          h('div', h('h3.cut', { dir: 'auto' }, t.name), h('p.cut', text), busy ? h('div.bar2', h('i', { style: `width:${t.size ? t.done / t.size * 100 : 0}%` })) : null),
          busy ? btn('Cancel', null, () => act('cancel', { id: t.id }), 'small') : t.path ? [btn('Open', null, () => attempt(act('open', { id: t.id })), 'small'), iconBtn('Show in folder', 'folder', () => attempt(act('reveal', { id: t.id })))] : sh ? btn('Remove', null, () => attempt(act('unshare', { device: dev.id, id: t.id })), 'small') : null);
      }) : h('div', { style: 'padding-top:20px' }, empty('files', 'Nothing sent yet', iph ? 'Photos and files you send from the iPhone show up here too.' : 'On your phone, tap Share on any photo or file and pick Tandem to send it here.')));
    },
  };
};

// ---- settings ----
const photoPicker = h('input', { type: 'file', accept: 'image/jpeg,image/png,image/webp', hidden: true, onchange: async () => {
  const f = photoPicker.files[0]; photoPicker.value = ''; if (!f) return;
  const r = await fetch('wallpaper', { method: 'POST', headers: { 'Content-Type': 'application/octet-stream' }, body: f }).catch(() => null), j = await r?.json().catch(() => ({}));
  if (r?.ok) toast('That’s your wallpaper now'); else toast(explain(j?.error), true);
} });
document.body.append(photoPicker);
VIEWS.settings = () => {
  const body = h('div.set'); let sig = '';
  const save = x => attempt(act('settings', { ...S.settings, ...x }));
  const toggle = (key, title, text) => h('div.opt', h('div', h('h3', title), h('p', text)), h('button.switch', { role: 'switch', 'aria-checked': String(!!S.settings[key]), 'aria-label': title, onclick: () => save({ [key]: !S.settings[key] }) }));
  return {
    el: page('Settings', null, h('div.body', body)), update() {
      const now = JSON.stringify([S.settings, S.devices.map(d => [d.id, d.name, d.online, d.info?.caps, d.info?.v, d.radio])]); if (now === sig) return; sig = now;
      const paper = (S.settings.wallpaper || 'dusk').split(':');
      const papers = Object.entries(Glass.looks).map(([k, c]) => h('button.paper', { 'aria-pressed': String(paper[0] === k), onclick: () => save({ wallpaper: k }) }, h('i', { style: `background-image:radial-gradient(90% 70% at 85% 0,${c[4]},transparent 60%),radial-gradient(80% 60% at 10% 100%,${c[1]},transparent 70%),linear-gradient(150deg,${c[2]},${c[3]})` }), c[0]));
      papers.push(h('button.paper', { 'aria-pressed': String(paper[0] === 'photo'), onclick: () => photoPicker.click() }, h('i', { style: paper[0] === 'photo' ? `background-image:url("wallpaper?${paper[1]}")` : 'background:var(--fill2)' }, paper[0] === 'photo' ? null : icon('photos')), 'My photo'));
      fill(body, h('h2', 'Look'), h('div.box', h('div.papers', papers),
          h('div.opt', h('div', h('h3', 'Light or dark'), h('p', 'Automatic turns dark in the evening.')), h('div.seg', [['auto', 'Automatic'], ['day', 'Light'], ['night', 'Dark']].map(([v, t]) => h('button', { 'aria-pressed': String(S.settings.appearance === v), onclick: () => save({ appearance: v }) }, t))))),
        h('h2', 'Phones'), h('div.box', S.devices.map(d => {
          const off = d.online && d.info?.caps ? Object.keys(d.info.caps).filter(k => !d.info.caps[k] && NAMES[k]).map(k => NAMES[k]) : [];
          const rm = btn('Remove', null, () => { if (rm.dataset.sure) attempt(act('forget', { device: d.id }), d.name + ' was removed'); else { rm.dataset.sure = 1; rm.textContent = 'Remove it?'; rm.classList.add('stop'); setTimeout(() => { delete rm.dataset.sure; rm.textContent = 'Remove'; rm.classList.remove('stop'); }, 4000); } }, 'small');
          return h('div.opt', h('i.dot' + (d.online ? '.on' : '')), h('div', h('h3', { dir: 'auto' }, d.name), h('p', d.kind === 'iphone' ? (d.radio ? d.radio.notes === 'ready' && d.radio.texts === 'ready' ? 'Texts and notifications work' : radioState(d.radio)[0] : d.online ? 'Photos, files and copying' : 'Not connected') : !d.online ? 'Not connected' : oldApp(d) ? 'The app on this phone needs an update' : off.length ? 'Still off on the phone: ' + off.join(', ') : 'Connected')), oldApp(d) ? btn('Update', 'update', () => go('update'), 'go small') : null, d.kind === 'iphone' && S.bluetooth ? btn('Bluetooth', 'bt', () => { chosen = d.id; store('device', d.id); update(); go('iphone'); }, 'small') : null, rm);
        }), h('div.opt', h('div', h('h3', 'Connect another phone'), h('p', 'Samsung and other Android phones, or an iPhone')), btn('Show the code', 'qr', () => go('pair'), 'go small'))),
        h('h2', 'This computer'), h('div.box',
          toggle('startWithPC', 'Start with Windows', 'Tandem waits next to the clock, so your phone connects by itself.'),
          toggle('toasts', 'Show phone notifications in Windows', 'They pop up in the corner when Tandem isn’t in front.'),
          toggle('autoClip', 'Copy here, paste on your phone', 'Sends the text you copy on this computer. Passwords copied from a password manager are left out.'),
          h('div.opt', h('div', h('h3', 'Files from your phone'), h('p', S.settings.downloadDir)), btn('Change', null, () => attempt(act('pickfolder')), 'small'))),
        h('p', { style: 'color:var(--ink2);padding:20px 4px;font-size:14.5px' }, `Tandem ${S.version}. Your phone and this computer talk directly over your own network. Nothing goes through the internet.`),
        btn('Quit Tandem', null, () => { act('quit').catch(() => {}); window.close(); }, 'small'));
    },
  };
};

// ---- a newer app for the phone ----
VIEWS.update = () => {
  const card = h('div.card.glass', { 'data-g': 'sheet' }); let n = 0;
  (async function load() {
    let p; try { p = await act('update'); } catch (e) { return void fill(card, failed(e, load)); }
    const a = p.addresses[n % p.addresses.length];
    fill(card, h('div.pair', h('div.qr', { 'data-url': a.url }, drawCode(a.qr)), h('div', h('h1', 'Update Tandem on your phone'),
      h('ol', h('li', h('div', h('b', 'Scan this with the phone’s camera'), h('p', 'It downloads the new app from this computer.'))), h('li', h('div', h('b', 'Open the download and tap Update'), h('p', 'Your phone stays connected to this laptop.'))), h('li', h('div', h('b', 'Open Tandem and look at the switches'), h('p', 'Turn on Texts and Notifications to see your messages. If Android blocks one, the app shows what to tap.')))),
      h('p.help', 'If Samsung blocks it, turn off Auto Blocker in Settings, Security and privacy, while you update.', p.addresses.length > 1 ? [' If the page doesn’t open, ', h('button.link', { onclick: () => { n++; load(); } }, 'try a different code'), '.'] : null),
      h('div', { style: 'margin-top:20px' }, btn('Back', 'back', () => go('home'))))));
  })();
  return { el: h('div.welcome', card), update() { if (dev?.online && dev.info && !oldApp(dev)) { toast('Tandem on your phone is up to date'); go('home'); } } };
};
