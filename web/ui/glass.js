// The wallpaper, and the glass that lies on it.
//
// Every element with the class "glass" is drawn here as a real piece of glass:
// the wallpaper behind it is blurred, bent at the rounded edges, split a little
// into colours, and lit from where the pointer is. The recipe for the glass
// (bevel, refraction, dispersion and highlights) comes from the liquid glass
// block of HyperFrames by HeyGen, Apache License 2.0,
// https://github.com/heygen-com/hyperframes, rewritten here for WebGL 2 and for
// an interface that moves.
'use strict';
const Glass = (() => {
  const canvas = document.getElementById('scene');
  const root = document.documentElement;
  const still = matchMedia('(prefers-reduced-motion: reduce)');

  // Five colours each: deep, body, second body, glow, highlight.
  const LOOKS = {
    dusk: ['Dusk', '#0b1140', '#3a3fd0', '#ff5f7e', '#ffb15c', '#ffe9d2'],
    lagoon: ['Lagoon', '#03283d', '#0b7fb8', '#17c3b2', '#8ff0d0', '#effff8'],
    ember: ['Ember', '#1f0810', '#a3122f', '#ff5a1f', '#ffc04a', '#fff3cf'],
    orchid: ['Orchid', '#1d0d47', '#7b3ff2', '#ff66c4', '#8fd0ff', '#fdf0ff'],
    palm: ['Palm', '#04231d', '#0a7a55', '#7cc243', '#ffe27a', '#f9ffe3'],
    graphite: ['Graphite', '#0a0c11', '#3b4350', '#8a94a6', '#cdd6e4', '#ffffff'],
  };
  const rgb = h => [1, 3, 5].map(i => (parseInt(h.slice(i, i + 2), 16) / 255) ** 2.2);

  let mode = 'auto', look = 'dusk', night = true;
  function dark() {
    if (mode !== 'auto') return mode === 'night';
    const t = new Date().getHours() + new Date().getMinutes() / 60;
    return t < 7 || t >= 18.5;
  }

  // Without a graphics card everything is still drawn, but only when something changes.
  const want = { alpha: false, antialias: false, depth: false, powerPreference: 'high-performance' };
  let gl = canvas.getContext('webgl2', { ...want, failIfMajorPerformanceCaveat: true }); const weak = !gl;
  if (weak) gl = canvas.getContext('webgl2', want);
  if (!gl) return plain();

  const QUAD = `#version 300 es
  in vec2 a; out vec2 uv; void main(){ uv = a*.5+.5; gl_Position = vec4(a,0.,1.); }`;

  // ---- the wallpaper: sheets of satin, lying over each other ----
  const PAPER = `#version 300 es
  precision highp float; in vec2 uv; out vec4 o;
  uniform float t, aspect, px, night; uniform vec3 c[5];
  float curve(float x, float i){
    return sin(x*(1.05+.21*i)+i*1.9+t*(.11+.012*i))*(.2-.012*i) + sin(x*(2.5-.16*i)-i*2.4+t*.08)*.055 + sin(x*.55+i*.8-t*.05)*.12;
  }
  vec3 ramp(float k){
    k = clamp(k,0.,1.)*3.;
    return k<1. ? mix(c[0],c[1],smoothstep(0.,1.,k)) : k<2. ? mix(c[1],c[2],smoothstep(0.,1.,k-1.)) : mix(c[2],c[3],smoothstep(0.,1.,k-2.));
  }
  float hash(vec2 p){ return fract(sin(dot(p,vec2(12.9898,78.233)))*43758.5453); }
  void main(){
    vec2 p = (uv-.5)*vec2(aspect,1.)*1.55;
    float s = sin(-.5), k = cos(-.5); p = mat2(k,s,-s,k)*p;
    vec3 col = mix(c[0]*.9, ramp(.62), smoothstep(-.4,1.35,p.y+p.x*.25));
    col += c[3]*.28*exp(-2.2*length(p-vec2(.75,.85)));
    for (int n=0;n<7;n++){
      float i = float(n), y = mix(.95,-1.02,i/6.)+curve(p.x,i), e = .012;
      float slope = (curve(p.x+e,i)-curve(p.x-e,i))/(2.*e);
      float d = (y-p.y)/sqrt(1.+slope*slope);            // depth below this sheet's crest
      col *= 1.-.5*exp(-max(-d,0.)*(5.5+i))*step(d,0.);  // its shadow on the one behind
      float along = .5+.5*sin(p.x*.9+i*1.35+slope*.9);
      vec3 near = ramp(.36+.62*along), far = ramp(.1+.34*along);
      vec3 body = mix(near,far,smoothstep(0.,.62,d));
      float fold = pow(.5+.5*sin(d*7.5-slope*3.2+i*1.7+t*.1),5.);
      body += mix(c[2],c[4],.35)*fold*.2*exp(-d*1.6);
      body += c[4]*exp(-max(d,0.)*46.)*(.25+.75*smoothstep(-.9,.75,slope+along*.5))*.85;  // light along the crest
      body += c[3]*exp(-max(d,0.)*9.)*.2;
      col = mix(col, body, smoothstep(-px,px,d));
    }
    col = mix(mix(col, vec3(dot(col,vec3(.3,.6,.1))), -.06)*1.12+.05*c[4], col*.56, night);
    col *= 1.-.22*night*dot(uv-.5,uv-.5)*2.;
    col = pow(max(col,0.), vec3(1./2.2));
    o = vec4(col+(hash(uv*913.)-.5)/200., 1.);
  }`;
  const PHOTO = `#version 300 es
  precision highp float; in vec2 uv; out vec4 o; uniform sampler2D s; uniform vec2 fit; uniform float night;
  void main(){ vec3 c = texture(s, (vec2(uv.x,1.-uv.y)-.5)*fit+.5).rgb; o = vec4(c*mix(1.,.78,night),1.); }`;
  const SMALL = `#version 300 es
  precision highp float; in vec2 uv; out vec4 o; uniform sampler2D s; uniform vec2 d;
  void main(){ o = .25*(texture(s,uv+d)+texture(s,uv-d)+texture(s,uv+vec2(d.x,-d.y))+texture(s,uv+vec2(-d.x,d.y))); }`;
  const BLUR = `#version 300 es
  precision highp float; in vec2 uv; out vec4 o; uniform sampler2D s; uniform vec2 d;
  void main(){
    vec4 c = texture(s,uv)*.227027;
    c += (texture(s,uv+d*1.3846)+texture(s,uv-d*1.3846))*.316216;
    c += (texture(s,uv+d*3.2308)+texture(s,uv-d*3.2308))*.070270;
    o = c; }`;
  const SHOW = `#version 300 es
  precision highp float; in vec2 uv; out vec4 o; uniform sampler2D s, b; uniform float far, night;
  void main(){
    vec3 c = mix(texture(s,uv).rgb, textureLod(b,uv,1.6).rgb, smoothstep(0.,1.,far));
    o = vec4(mix(c, c*mix(.93,.72,night), far), 1.); }`;

  // ---- one piece of glass ----
  const PANE_V = `#version 300 es
  in vec2 a; uniform vec4 box; uniform vec2 res; out vec2 p, uv;
  void main(){ vec2 h = box.zw*.5+1.; p = a*h; vec2 at = box.xy+box.zw*.5+p; uv = vec2(at.x/res.x,1.-at.y/res.y); gl_Position = vec4(uv*2.-1.,0.,1.); }`;
  const PANE = `#version 300 es
  precision highp float; in vec2 p, uv; out vec4 o;
  uniform sampler2D s, b; uniform vec4 box, tint; uniform vec2 res, lamp;
  uniform float r, bevel, bend, frost, shine, alpha, unit, night;
  float sd(vec2 q){ vec2 k = abs(q)-box.zw*.5+r; return min(max(k.x,k.y),0.)+length(max(k,0.))-r; }
  float rise(float d){ d = clamp(d,0.,bevel); return sqrt(d*(2.*bevel-d)); }
  vec3 look(vec2 at){ return frost < .001 ? texture(s,at).rgb : mix(texture(s,at).rgb, textureLod(b,at,max(frost-1.,0.)).rgb, min(frost,1.)); }
  void main(){
    float d = sd(p); if (d > 1.) discard;
    float in_ = -d, e = 1.2*unit;
    vec2 g = vec2(rise(-sd(p+vec2(e,0.)))-rise(-sd(p-vec2(e,0.))), rise(-sd(p+vec2(0.,e)))-rise(-sd(p-vec2(0.,e))))/(2.*e);
    g = clamp(g,-6.,6.);
    vec3 N = normalize(vec3(-g,1.));
    float edge = smoothstep(bevel,0.,in_);
    vec2 toUV = vec2(1.,-1.)/res;
    vec2 q = g*bend*unit*(.5+.5*edge);                 // light bends most where the glass curves away
    vec2 at = uv + q*toUV;
    vec2 split = N.xy*edge*bend*.16*unit*toUV;          // and a little differently for each colour
    vec3 c = vec3(look(at+split).r, look(at).g, look(at-split).b);
    float l = dot(c,vec3(.3,.59,.11));
    c = mix(vec3(l),c,frost > 4. ? 1.1 : 1.32);
    c = mix(c, tint.rgb, tint.a);
    c *= 1.+.05*smoothstep(0.,box.w,box.w*.5-p.y);
    // light: one lamp that follows the pointer, a soft one opposite
    vec2 to = normalize(lamp-(box.xy+box.zw*.5)-p*.35+1e-3);
    vec3 V = vec3(0.,0.,1.);
    float up = max(dot(normalize(N.xy+1e-5),to),0.), back = max(-dot(normalize(N.xy+1e-5),to),0.);
    float rim = smoothstep(-2.1*unit,-.9*unit,d)*(1.-smoothstep(-.9*unit,.3*unit,d));
    float glow = pow(edge,3.);
    float sp = pow(max(dot(N,normalize(vec3(to*.8,1.))),0.),40.)*edge;
    c += shine*(rim*(.2+.95*pow(up,1.6)+.5*pow(back,2.4)) + glow*(.05+.16*up+.07*back) + sp*.14);
    c -= (1.-night)*rim*.10*(1.-up)*(1.-back);
    float m = 1.-smoothstep(-.6*unit,.6*unit,d);
    o = vec4(c, m*alpha);
  }`;

  const make = (v, f) => {
    const p = gl.createProgram();
    for (const [t, s] of [[gl.VERTEX_SHADER, v], [gl.FRAGMENT_SHADER, f]]) {
      const x = gl.createShader(t); gl.shaderSource(x, s); gl.compileShader(x);
      if (!gl.getShaderParameter(x, gl.COMPILE_STATUS) && !gl.isContextLost()) throw new Error(gl.getShaderInfoLog(x));
      gl.attachShader(p, x);
    }
    gl.bindAttribLocation(p, 0, 'a'); gl.linkProgram(p);
    const u = {}, n = gl.getProgramParameter(p, gl.ACTIVE_UNIFORMS) || 0;
    for (let i = 0; i < n; i++) { const name = gl.getActiveUniform(p, i).name; u[name.replace('[0]', '')] = gl.getUniformLocation(p, name); }
    return { p, u };
  };

  let P, sharp, small, tmp, photoTex, photoSize = null, W = 0, H = 0, scale = 1;
  function target(w, h, mips) {
    const t = gl.createTexture(); gl.bindTexture(gl.TEXTURE_2D, t);
    gl.texStorage2D(gl.TEXTURE_2D, mips ? 5 : 1, gl.RGBA8, w, h);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, mips ? gl.LINEAR_MIPMAP_LINEAR : gl.LINEAR);
    for (const [k, v] of [[gl.TEXTURE_MAG_FILTER, gl.LINEAR], [gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE], [gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE]]) gl.texParameteri(gl.TEXTURE_2D, k, v);
    const f = gl.createFramebuffer(); gl.bindFramebuffer(gl.FRAMEBUFFER, f);
    gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, t, 0);
    return { t, f, w, h };
  }
  const drop = x => { if (x) { gl.deleteTexture(x.t); gl.deleteFramebuffer(x.f); } };
  function setup() {
    P = { paper: make(QUAD, PAPER), photo: make(QUAD, PHOTO), small: make(QUAD, SMALL), blur: make(QUAD, BLUR), show: make(QUAD, SHOW), pane: make(PANE_V, PANE) };
    const b = gl.createBuffer(); gl.bindBuffer(gl.ARRAY_BUFFER, b);
    gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 1, -1, -1, 1, 1, 1]), gl.STATIC_DRAW);
    gl.enableVertexAttribArray(0); gl.vertexAttribPointer(0, 2, gl.FLOAT, false, 0, 0);
    gl.blendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA);
    W = H = 0; sharp = small = tmp = null; photoTex = null;
  }
  function size() {
    scale = Math.min(devicePixelRatio || 1, 2);
    const w = Math.max(2, Math.round(innerWidth * scale)), h = Math.max(2, Math.round(innerHeight * scale));
    if (w === W && h === H) return false;
    W = canvas.width = w; H = canvas.height = h;
    [sharp, small, tmp].forEach(drop);
    const q = 1 / Math.max(1, scale / 1.25); // the wallpaper is soft, it doesn't need every pixel
    sharp = target(Math.round(w * q), Math.round(h * q));
    const sw = Math.max(16, Math.round(innerWidth / 4)), sh = Math.max(16, Math.round(innerHeight / 4));
    small = target(sw, sh, true); tmp = target(sw, sh);
    return true;
  }
  const use = (x, to, vals) => {
    gl.useProgram(x.p); gl.bindFramebuffer(gl.FRAMEBUFFER, to ? to.f : null); gl.viewport(0, 0, to ? to.w : W, to ? to.h : H);
    for (const [k, v] of Object.entries(vals)) if (x.u[k]) Array.isArray(v) || ArrayBuffer.isView(v) ? gl[k === 'c' ? 'uniform3fv' : `uniform${v.length}fv`](x.u[k], v) : gl.uniform1f(x.u[k], v);
  };
  const bind = (n, t, x, name) => { gl.activeTexture(gl.TEXTURE0 + n); gl.bindTexture(gl.TEXTURE_2D, t); gl.uniform1i(x.u[name], n); };
  const draw = () => gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);

  let time = 40 + (Date.now() / 1000) % 900, paperDirty = true;
  function paper() {
    gl.disable(gl.BLEND);
    if (look === 'photo' && photoTex) {
      const a = W / H, b = photoSize[0] / photoSize[1];
      use(P.photo, sharp, { fit: a > b ? [1, b / a] : [a / b, 1], night: +night }); bind(0, photoTex, P.photo, 's');
    } else {
      const l = LOOKS[look] || LOOKS.dusk;
      use(P.paper, sharp, { t: time, aspect: W / H, px: 1.6 / sharp.h, night: +night, c: new Float32Array(l.slice(1).flatMap(rgb)) });
    }
    draw();
    use(P.small, small, { d: [.75 / sharp.w, .75 / sharp.h] }); bind(0, sharp.t, P.small, 's'); draw();
    for (let i = 0; i < 2; i++) {
      use(P.blur, tmp, { d: [(1 + i * .9) / small.w, 0] }); bind(0, small.t, P.blur, 's'); draw();
      use(P.blur, small, { d: [0, (1 + i * .9) / small.h] }); bind(0, tmp.t, P.blur, 's'); draw();
    }
    gl.bindTexture(gl.TEXTURE_2D, small.t); gl.generateMipmap(gl.TEXTURE_2D);
  }

  // frost: 0 clear, 1 frosted, up to 4 for reading long text on it
  const KINDS = {
    sheet: { bevel: 22, bend: 22, frost: 4.6, shine: .8, night: [.07, .072, .15, .7], day: [.965, .972, .99, .7] },
    panel: { bevel: 26, bend: 30, frost: 1.5, shine: 1, night: [.08, .09, .16, .4], day: [1, 1, 1, .46] },
    dock: { bevel: 28, bend: 34, frost: .85, shine: 1.1, night: [.6, .66, .85, .13], day: [1, 1, 1, .3] },
    clear: { bevel: 20, bend: 34, frost: .35, shine: 1.15, night: [.7, .76, .95, .1], day: [1, 1, 1, .24] },
    lit: { bevel: 24, bend: 26, frost: 1.4, shine: 1, night: [1, 1, 1, .84], day: [1, 1, 1, .9] },
    knob: { bevel: 16, bend: 26, frost: .7, shine: 1.2, night: [.7, .76, .95, .13], day: [1, 1, 1, .34] },
  };
  const memo = new WeakMap();
  const lamp = [innerWidth * .28, -80], aim = [...lamp];
  if (!weak) addEventListener('pointermove', e => { aim[0] = e.clientX; aim[1] = e.clientY - 120; }, { passive: true });

  function panes() {
    const l = [];
    for (const el of document.getElementsByClassName('glass')) {
      const b = el.getBoundingClientRect();
      if (b.width < 2 || b.height < 2 || b.right < 0 || b.bottom < 0 || b.left > innerWidth || b.top > innerHeight) continue;
      const st = getComputedStyle(el), a = +st.opacity; if (a < .01 || st.visibility === 'hidden') continue;
      let m = memo.get(el); const k = el.offsetWidth, key = k + '|' + el.offsetHeight + '|' + el.dataset.g + '|' + st.borderTopLeftRadius;
      if (!m || m.key !== key) { memo.set(el, m = { key, r: Math.min(parseFloat(st.borderTopLeftRadius) || 0, k / 2, el.offsetHeight / 2), k }); }
      const zoom = b.width / (m.k || b.width);
      let tint = null; if (el.dataset.tint) { const x = el.dataset.tint.split(','); tint = x.map(Number); }
      l.push([b.left, b.top, b.width, b.height, Math.min(m.r * zoom, b.width / 2, b.height / 2), a, el.dataset.g || 'panel', tint]);
    }
    return l;
  }

  let far = 0, farGoal = 0, last = '', lastPaper = 0, before = 0, slow = 0, calm = weak;
  function frame(now) {
    requestAnimationFrame(frame);
    if (document.hidden || gl.isContextLost()) return;
    const dt = Math.min(.1, (now - before) / 1000); before = now;
    const moving = !still.matches && !calm && document.hasFocus() && look !== 'photo';
    const resized = size();
    const nightNow = dark(); if (nightNow !== night) { night = nightNow; paperDirty = true; root.dataset.theme = night ? 'night' : 'day'; }
    far += (farGoal - far) * Math.min(1, dt * 9); if (Math.abs(far - farGoal) < .002) far = farGoal;
    for (const i of [0, 1]) { lamp[i] += (aim[i] - lamp[i]) * Math.min(1, dt * 5); if (Math.abs(lamp[i] - aim[i]) < .5) lamp[i] = aim[i]; }
    const l = panes();
    const sig = l.map(p => p.join()).join(';') + far.toFixed(3) + lamp.map(Math.round) + night;
    const tick = moving && now - lastPaper > (far > .99 ? 64 : 30); // behind an open app it's blurred, and fewer steps will do
    if (!tick && !resized && !paperDirty && sig === last) return;
    if (tick) { time += Math.min(.12, (now - lastPaper) / 1000); if (dt > .045) slow++; else slow = Math.max(0, slow - 1); if (slow > 90) calm = true; } // a slow computer gets a wallpaper that stands still
    if (tick || resized || paperDirty) { paper(); lastPaper = now; paperDirty = false; }
    last = sig;
    gl.disable(gl.BLEND);
    use(P.show, null, { far, night: +night }); bind(0, sharp.t, P.show, 's'); bind(1, small.t, P.show, 'b'); draw();
    if (!l.length) return;
    gl.enable(gl.BLEND);
    use(P.pane, null, { res: [W, H], lamp: lamp.map(v => v * scale), unit: scale, night: +night });
    bind(0, sharp.t, P.pane, 's'); bind(1, small.t, P.pane, 'b');
    const u = P.pane.u;
    for (const [x, y, w, h, r, a, g, tint] of l) {
      const k = KINDS[g] || KINDS.panel, m = Math.min(w, h) / 2;
      gl.uniform4f(u.box, x * scale, y * scale, w * scale, h * scale); gl.uniform1f(u.r, r * scale);
      gl.uniform1f(u.bevel, Math.min(k.bevel, m * .8) * scale); gl.uniform1f(u.bend, Math.min(k.bend, m * .9)); gl.uniform1f(u.frost, k.frost + far * .6); gl.uniform1f(u.shine, k.shine * (night ? .8 : 1));
      gl.uniform4fv(u.tint, tint || (night ? k.night : k.day)); gl.uniform1f(u.alpha, a); draw();
    }
  }

  canvas.addEventListener('webglcontextlost', e => e.preventDefault());
  canvas.addEventListener('webglcontextrestored', () => { setup(); paperDirty = true; if (look === 'photo') photo(); });
  try { setup(); } catch (e) { console.warn('glass', e.message); return plain(); }
  root.classList.add('gl');
  night = dark(); root.dataset.theme = night ? 'night' : 'day';
  requestAnimationFrame(frame);

  let photoURL = '';
  function photo(url = photoURL) {
    photoURL = url; if (!url) return;
    const i = new Image(); i.onload = () => {
      photoTex ||= gl.createTexture(); gl.bindTexture(gl.TEXTURE_2D, photoTex);
      gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, i);
      for (const [k, v] of [[gl.TEXTURE_MIN_FILTER, gl.LINEAR], [gl.TEXTURE_MAG_FILTER, gl.LINEAR], [gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE], [gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE]]) gl.texParameteri(gl.TEXTURE_2D, k, v);
      photoSize = [i.naturalWidth, i.naturalHeight]; paperDirty = true;
    };
    i.src = url;
  }

  return {
    looks: LOOKS,
    set(m, name, photoAt) {
      if (m !== mode) { mode = m; paperDirty = true; }
      if (name === 'photo' && photoAt !== photoURL) photo(photoAt);
      if ((name || 'dusk') !== look) { look = name || 'dusk'; paperDirty = true; }
    },
    back(on) { farGoal = on ? 1 : 0; },
    at(t) { time = t; paperDirty = true; }, // for pictures that must look the same each time
    get night() { return night; },
  };

  // Without WebGL: colours and the browser's own blur.
  function plain() {
    const paint = () => {
      night = dark(); root.dataset.theme = night ? 'night' : 'day';
      const l = LOOKS[look] || LOOKS.dusk;
      document.body.style.background = look === 'photo' ? `center/cover url(${plain.url})` : `radial-gradient(120% 90% at 80% 0%, ${l[4]}, transparent 55%), linear-gradient(160deg, ${l[2]}, ${l[3]} 55%, ${l[1]})`;
    };
    setTimeout(paint); setInterval(paint, 60000);
    return { looks: LOOKS, set(m, name, url) { mode = m; look = name || 'dusk'; plain.url = url; paint(); }, back() {}, at() {}, get night() { return night; } };
  }
})();
