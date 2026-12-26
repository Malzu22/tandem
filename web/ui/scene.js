// The view through the windshield: hill country and a road, at the time of day
// it really is. It also decides whether the interface is light or dark, the way
// a car's screen does.
'use strict';
const Scene = (() => {
  const c = document.getElementById('scene'), g = c.getContext('2d');
  // hour: sky top, sky middle, horizon, far, middle and near hills, road
  const skies = [
    [0,    '#070d20', '#0f1a38', '#22335a', '#1a2748', '#121c38', '#0b1328', '#070c1b'],
    [5.2,  '#0d1734', '#2a3560', '#6a5a80', '#2c3560', '#1c2648', '#111a34', '#0a1024'],
    [6.6,  '#33508c', '#c0839a', '#ffc98f', '#6a6590', '#443f68', '#282a4a', '#171a30'],
    [8.2,  '#5a9bd2', '#a9cfe6', '#f3e6c8', '#9db4c0', '#6c8f92', '#476c66', '#3d4a50'],
    [13,   '#4d93cf', '#9ccae6', '#e2eff0', '#94b3c2', '#668f93', '#42705f', '#46535a'],
    [16.6, '#5b8fc4', '#c5cfd2', '#f8dca8', '#a3a7ac', '#7c8579', '#53664e', '#434a4c'],
    [18.1, '#2b2f66', '#b04f63', '#ffb469', '#6b4668', '#432f54', '#271f3e', '#151226'],
    [19.4, '#101a3c', '#38356a', '#8f5a78', '#312e58', '#1f2146', '#121632', '#0a0e22'],
    [20.8, '#070d20', '#0f1a38', '#22335a', '#1a2748', '#121c38', '#0b1328', '#070c1b'],
    [24,   '#070d20', '#0f1a38', '#22335a', '#1a2748', '#121c38', '#0b1328', '#070c1b'],
  ];
  const rgb = h => [1, 3, 5].map(i => parseInt(h.slice(i, i + 2), 16));
  const mix = (a, b, t) => { const x = rgb(a), y = rgb(b); return 'rgb(' + x.map((v, i) => Math.round(v + (y[i] - v) * t)) + ')'; };
  let mode = 'auto', last = '';

  function hour() {
    if (mode === 'day') return 13;
    if (mode === 'night') return 22;
    const d = new Date();
    return d.getHours() + d.getMinutes() / 60;
  }
  function noise(seed) { // a smooth, repeatable ridge line
    const p = [];
    for (let i = 0; i < 40; i++) { const x = Math.sin(i * 127.1 + seed * 311.7) * 43758.5453; p.push(x - Math.floor(x)); }
    return x => { const i = Math.floor(x), t = x - i, s = t * t * (3 - 2 * t); return p[i % 40] * (1 - s) + p[(i + 1) % 40] * s; };
  }
  function draw() {
    const h = hour(), W = innerWidth, H = innerHeight, r = Math.min(devicePixelRatio || 1, 2);
    const theme = h >= 7.3 && h < 17.3 ? 'day' : 'night';
    document.documentElement.dataset.theme = theme;
    const key = [Math.round(h * 20), W, H, r].join();
    if (key === last) return;
    last = key;
    c.width = W * r; c.height = H * r; g.setTransform(r, 0, 0, r, 0, 0);
    let i = 0; while (h >= skies[i + 1][0]) i++;
    const a = skies[i], b = skies[i + 1], t = (h - a[0]) / (b[0] - a[0]);
    const col = n => mix(a[n], b[n], t), hz = H * .62;
    const sky = g.createLinearGradient(0, 0, 0, hz + 30);
    sky.addColorStop(0, col(1)); sky.addColorStop(.6, col(2)); sky.addColorStop(1, col(3));
    g.fillStyle = sky; g.fillRect(0, 0, W, H);

    const night = Math.max(0, Math.min(1, h < 12 ? (6.2 - h) / 1.2 : (h - 18.8) / 1.2));
    if (night > 0) {
      const n = noise(9);
      for (let s = 0; s < 150; s++) {
        const x = (Math.sin(s * 91.7) * 43758.5 % 1 + 1) % 1 * W, y = (Math.sin(s * 47.3) * 9631.7 % 1 + 1) % 1 * hz * .85;
        g.globalAlpha = night * (.25 + .6 * n(s % 39)); g.fillStyle = '#fff';
        g.beginPath(); g.arc(x, y, s % 9 ? .7 : 1.3, 0, 7); g.fill();
      }
      g.globalAlpha = 1;
    }
    // sun or moon, crossing from left to right
    const day = h > 6 && h < 18.6, f = day ? (h - 6) / 12.6 : ((h < 12 ? h + 24 : h) - 18.6) / 11.4;
    const sx = W * (.12 + .76 * f), sy = hz - Math.sin(f * Math.PI) * hz * .78 + 14;
    const glow = g.createRadialGradient(sx, sy, 0, sx, sy, day ? H * .5 : H * .2);
    glow.addColorStop(0, day ? 'rgba(255,236,190,.55)' : 'rgba(200,215,255,.22)'); glow.addColorStop(1, 'rgba(255,230,180,0)');
    g.fillStyle = glow; g.fillRect(0, 0, W, H);
    g.fillStyle = day ? '#fff6df' : '#dfe7fb'; g.beginPath(); g.arc(sx, sy, day ? 22 : 13, 0, 7); g.fill();

    const hill = (n, seed, base, amp, scale) => {
      const f = noise(seed);
      g.fillStyle = col(n); g.beginPath(); g.moveTo(0, H);
      for (let x = 0; x <= W + 8; x += 8) { const u = x / Math.max(W, 900) * scale; g.lineTo(x, hz + base - amp * (f(u) * .75 + f(u * 2.7 + 5) * .25)); }
      g.lineTo(W, H); g.fill();
    };
    hill(4, 3, 14, H * .15, 4);
    hill(5, 11, 34, H * .12, 5);
    hill(6, 23, 58, H * .085, 3.4);

    // the road, with one car's headlights and one's tail lights side by side
    const vx = W * .56, vy = hz + 42, road = (l, r2, fill) => {
      g.fillStyle = fill; g.beginPath(); g.moveTo(vx + l * 5, vy);
      g.bezierCurveTo(vx + l * 40 + 30, vy + (H - vy) * .3, vx + l * 330 - 60, vy + (H - vy) * .55, vx + l * 900 - 120, H + 4);
      g.lineTo(vx + r2 * 900 - 120, H + 4);
      g.bezierCurveTo(vx + r2 * 330 - 60, vy + (H - vy) * .55, vx + r2 * 40 + 30, vy + (H - vy) * .3, vx + r2 * 5, vy);
      g.fill();
    };
    road(-.62, .62, col(7));
    g.globalAlpha = theme === 'day' ? .5 : .28; road(-.012, .012, '#ffe08a'); g.globalAlpha = 1;
    if (theme !== 'day') {
      g.save(); g.shadowBlur = 18;
      g.shadowColor = '#ffd98a'; g.globalAlpha = .85; road(-.33, -.3, '#ffe3a3');
      g.shadowColor = '#ff4d3d'; road(.3, .33, '#ff6a58');
      g.restore();
    }
  }
  addEventListener('resize', draw);
  setInterval(draw, 30000);
  draw();
  return { set(m) { if (m !== mode) { mode = m; draw(); } } };
})();
