"""Pairs the real Android app, on an emulator, with the real computer program and tries everything.
usage: python device_test.py Tandem.apk ./tandem log-folder"""
import hashlib, json, os, re, shutil, struct, subprocess, sys, time, urllib.error, urllib.request

apk, prog, logs = map(os.path.abspath, sys.argv[1:4])
PKG, W = 'com.malzu.tandem', '/tmp/tandem-test'
shutil.rmtree(W, ignore_errors=True); os.makedirs(W); os.makedirs(logs, exist_ok=True)
failed = []


def adb(*a, timeout=120):
    return subprocess.run(['adb', *a], capture_output=True, text=True, errors='replace', timeout=timeout).stdout


sh = lambda c, **k: adb('shell', c, **k)
API = sh('getprop ro.build.version.sdk').strip()


def check(name, ok, extra=''):
    print(('PASS  ' if ok else 'FAIL  ') + name, str(extra)[:1500] if extra != '' else '', flush=True)
    if not ok: failed.append(name)
    return ok


def until(f, secs=30):
    end = time.time() + secs
    while True:
        try: r = f()
        except Exception as e: r = None; until.why = e
        if r or time.time() > end: return r
        time.sleep(.4)


def nodes():
    sh('rm -f /sdcard/ui.xml; uiautomator dump /sdcard/ui.xml'); x = sh('cat /sdcard/ui.xml'); out = []
    for n in re.findall(r'<node [^>]*>', x):
        t = re.search(r' text="([^"]*)"', n).group(1) or re.search(r' content-desc="([^"]*)"', n).group(1)
        b = list(map(int, re.findall(r'\d+', re.search(r'bounds="([^"]*)"', n).group(1))))
        if t: out.append((t.replace('&apos;', "'").replace('&#10;', '\n'), (b[0] + b[2]) // 2, (b[1] + b[3]) // 2))
    return out


def tap(*words, secs=30):
    def f():
        l = nodes(); f.seen = [t for t, _, _ in l]
        for t, x, y in l:
            if "isn't responding" in t:
                for t2, x2, y2 in l:
                    if t2 == 'Wait': sh(f'input tap {x2} {y2}')
        for w in words:
            for t, x, y in l:
                if t.lower() == w.lower(): sh(f'input tap {x} {y}'); return t
    r = until(f, secs)
    if not r: print('info  on the screen:', f.seen[:40], flush=True)
    return r


def shot(name):
    open(f'{logs}/android{API}-{name}.png', 'wb').write(subprocess.run(['adb', 'exec-out', 'screencap', '-p'], capture_output=True).stdout)


# ---- the computer ----
def start_pc():
    global pc, I, URL
    try: os.remove(W + '/data/running.json')
    except OSError: pass
    pc = subprocess.Popen([prog, '-background', '-data', W + '/data', '-hosts', '10.0.2.2'], env=dict(os.environ, HOME=W + '/home'), stderr=open(f'{logs}/computer{API}.log', 'a'))
    until(lambda: os.path.getsize(W + '/data/running.json') > 5, 10)
    I = json.load(open(W + '/data/running.json')); URL = f"http://127.0.0.1:{I['port']}/"


def call(path, body=None, raw=None, get=False):
    r = urllib.request.Request(URL + path, data=None if get else raw if raw is not None else json.dumps(body or {}).encode(), headers={'X-Tandem-Token': I['token']})
    try: return json.loads(urllib.request.urlopen(r, timeout=60).read())
    except urllib.error.HTTPError as e: raise Exception(path + ': ' + e.read().decode()[:300])


def dev():
    d = call('state', get=True)['devices']; return d[0] if d else {'online': False, 'notifs': []}
def ask(m, **p): return call(f"phone/{dev()['id']}/{m}", p)
def do(m, **p): # an action whose effect is checked right after it
    try: return ask(m, **p)
    except Exception as e: print('info ', e, flush=True)
def img(kind, id, s=200):
    r = urllib.request.Request(URL + f"img/{kind}?d={dev()['id']}&id={urllib.request.quote(str(id))}&s={s}", headers={'X-Tandem-Token': I['token']})
    try: return urllib.request.urlopen(r, timeout=30).read()
    except urllib.error.HTTPError as e: print('info  picture', kind, id, e, e.read()[:200], flush=True); return b''


def broke(t, e, tb): # say what the phone was doing
    import traceback; traceback.print_exception(t, e, tb); print(adb('logcat', '-d', '-s', 'Tandem:*', 'AndroidRuntime:*')[-6000:], flush=True)
sys.excepthook = broke
print('Android API', API)
sh('settings put global hide_error_dialogs 1'); sh('settings put system screen_off_timeout 1800000'); sh('input keyevent KEYCODE_WAKEUP'); sh('wm dismiss-keyguard')
check('installs', 'Success' in adb('install', '-r', '-g', apk, timeout=300))
adb('logcat', '-c')
check('the emulator has a network', until(lambda: '1 received' in sh('ping -c 1 -W 2 10.0.2.2'), 120))
start_pc()

# pairing, through the same link that the page after the code opens
sh(f'am start -W -n {PKG}/app.tandem.MainActivity'); time.sleep(4); shot('1-first')
u = call('do/pair')['addresses'][0]['url']; code, fp = u.split('/j/')[1].split('#')
sh(f"am start -a android.intent.action.VIEW -d 'tandem://pair?h=10.0.2.2&p=47820&c={code}&f={fp}' {PKG}")
if not check('pairs and connects', until(lambda: dev()['online'], 40)): print(adb('logcat', '-d', '-s', 'Tandem:*', 'AndroidRuntime:*')[-3000:]); sys.exit(1)
until(lambda: dev().get('info'), 10); print('info ', dev().get('name'), dev().get('info'))
time.sleep(2); shot('2-connected')
sh('input keyevent HOME')

# notifications
sh(f'cmd notification allow_listener {PKG}/app.tandem.NotifService')
check('notification access', until(lambda: dev()['info']['caps']['notifs'], 20))
sh("cmd notification post -S bigtext -t 'Delivery today' box 'The package arrives at four'")
n = until(lambda: [n for n in dev()['notifs'] if n['title'] == 'Delivery today'], 20)
check('a notification reaches the computer', n and n[0]['text'] == 'The package arrives at four', n and n[0])
if n:
    check('its app icon', until(lambda: len(img('icon', n[0]['pkg'], 96)) > 200, 12))
    do('notif.dismiss', key=n[0]['key']); check('dismissing it on the computer', until(lambda: not [x for x in dev()['notifs'] if x['title'] == 'Delivery today'], 10))

# contacts and texts
sh('content insert --uri content://com.android.contacts/raw_contacts --bind account_type:n: --bind account_name:n:')
rid = re.findall(r'_id=(\d+)', sh('content query --uri content://com.android.contacts/raw_contacts --projection _id'))[-1]
D = 'content insert --uri content://com.android.contacts/data --bind raw_contact_id:i:%s ' % rid
sh(D + "--bind mimetype:s:vnd.android.cursor.item/name --bind data1:s:'Lena Ortiz'"); sh(D + '--bind mimetype:s:vnd.android.cursor.item/phone_v2 --bind data1:s:2105550144 --bind data2:i:2')
check('contacts', until(lambda: [c for c in ask('contacts') if c['name'] == 'Lena Ortiz' and c['number'].endswith('0144')], 10), getattr(until, 'why', ''))
adb('emu', 'sms', 'send', '2105550144', 'Hello from the emulator')
t = until(lambda: [t for t in ask('sms.threads') if 'emulator' in t['snippet']], 25)
if check('a text arrives, with the name', t and t[0]['name'] == 'Lena Ortiz', t or getattr(until, 'why', '')):
    n = until(lambda: [n for n in dev()['notifs'] if ('emulator' in n['text'] or n['title'] == 'Lena Ortiz') and any(a.get('reply') for a in n.get('actions', []))], 20)
    if check('the text also shows as a notification that can be answered', n, [(x['pkg'], x['title'], x['text'][:60], len(x.get('actions') or [])) for x in dev()['notifs']]):
        do('notif.action', key=n[0]['key'], i=[a['i'] for a in n[0]['actions'] if a.get('reply')][0], text='Answered from the notification')
        check('answering the notification', until(lambda: [m for m in ask('sms.messages', thread=t[0]['id']) if m['me'] and m['text'] == 'Answered from the notification'], 20))
    do('sms.send', number=t[0]['numbers'][0], text='Answer from the computer صباح الخير')
    m = until(lambda: [m for m in ask('sms.messages', thread=t[0]['id']) if m['text'].startswith('Answer from')], 15)
    check('answering from the computer', m and [x for x in m if x['text'] == 'Answer from the computer صباح الخير'], m)

# the Messages screen: the phone's own texts, and chats that are only notifications
r = until(lambda: ask('msg.threads'), 15) or {}
lena = [x for x in r.get('threads', []) if x['name'] == 'Lena Ortiz']
check('the Messages screen shows her once', len(lena) == 1 and not r.get('problem') and not isinstance(lena[0]['id'], str), r)
l = [m['text'] for m in ask('msg.messages', id=lena[0]['id'])] if lena else []; check('every text shows once', l.count('Hello from the emulator') == 1 and l.count('Answered from the notification') == 1, l)
print('info ', sh("cmd notification post -S messaging --conversation 'Weekend plan' --message 'Ali:Who is driving?' --message 'Sara:I can' chat1 'x'").strip()[:200])
c = until(lambda: [x for x in ask('msg.threads')['threads'] if x['name'] == 'Weekend plan'], 15)
check('a chat from a notification', c and c[0]['snippet'] == 'I can' and c[0]['app'], c or [x for x in dev()['notifs']][:3])
if c: l = ask('msg.messages', id=c[0]['id']); check('what was said in it', [m['text'] for m in l] == ['Who is driving?', 'I can'], l)


# calls
adb('emu', 'gsm', 'call', '2105550144')
c = until(lambda: (dev().get('call') or {}).get('number') and dev()['call'], 20)
check('an incoming call shows who it is', c and c['state'] == 'ringing' and c['name'] == 'Lena Ortiz', c)
do('call.answer'); check('answering', until(lambda: (dev().get('call') or {}).get('state') == 'active', 15), dev().get('call'))
do('call.end'); check('hanging up', until(lambda: not dev().get('call'), 15), dev().get('call'))
l = until(lambda: ask('calls.log'), 15); check('recent calls', l and l[0]['name'] == 'Lena Ortiz', l and l[0])
do('call.dial', number='8305550190'); c = until(lambda: dev().get('call'), 15); check('starting a call', c and c['state'] == 'active' and '0190' in c['number'], c)
time.sleep(2); do('call.end'); until(lambda: not dev().get('call'), 15); sh('input keyevent HOME')

# files and photos
photo = open(os.path.join(os.path.dirname(__file__), 'photo.jpg'), 'rb').read(); blob = os.urandom(30_000_000)
i = dev()['id']
t0 = time.time(); r = call(f'send?d={i}&name=big%20file.bin&size={len(blob)}&mime=application/octet-stream', raw=blob); print('info  30 MB in %.1f s' % (time.time() - t0))
r2 = call(f'send?d={i}&name=lot.jpg&size={len(photo)}&mime=image/jpeg', raw=photo)
check('sending files to the phone', r['state'] == 'done' and r2['state'] == 'done')
adb('pull', '/sdcard/Download/Tandem/big file.bin', W + '/back.bin'); adb('pull', '/sdcard/Pictures/Tandem/lot.jpg', W + '/back.jpg')
check('they arrive identical', open(W + '/back.bin', 'rb').read() == blob and open(W + '/back.jpg', 'rb').read() == photo)
p = until(lambda: [p for p in ask('photos', offset=0, limit=20) if p['name'] == 'lot.jpg'], 20)
if check('the photo is in the list', p, getattr(until, 'why', '')):
    check('its small and large picture', img('thumb', p[0]['id'])[:2] == b'\xff\xd8' and img('photo', p[0]['id'], 1200)[:2] == b'\xff\xd8')
    do('photo.get', id=p[0]['id']); f = W + '/home/Downloads/Tandem/lot.jpg'
    check('saving it on the computer', until(lambda: os.path.exists(f) and open(f, 'rb').read() == photo, 30))

# sharing from another app
sh("am start -a android.intent.action.SEND -t text/plain --es android.intent.extra.TEXT 'shared from an app' -n %s/app.tandem.ShareActivity" % PKG)
check('sharing text', until(lambda: call('state', get=True)['clips'] and call('state', get=True)['clips'][0]['text'] == 'shared from an app', 15))
if p:
    sh('am start -a android.intent.action.SEND -t image/jpeg --eu android.intent.extra.STREAM content://media/external/images/media/%s --grant-read-uri-permission -n %s/app.tandem.ShareActivity' % (p[0]['id'][1:], PKG))
    f2 = W + '/home/Downloads/Tandem/lot (2).jpg'; check('sharing a photo', until(lambda: os.path.exists(f2) and open(f2, 'rb').read() == photo, 25))

# clipboard, there and back
adb('root'); time.sleep(3); adb('wait-for-device')
call('do/clip', {'text': 'copied on the computer ١٢٣', 'device': i}); time.sleep(1)
before = len([c for c in call('state', get=True)['clips'] if c['from'] != 'pc'])
sh(f'am start -n {PKG}/app.tandem.ClipActivity')
check('copying both ways', until(lambda: [c for c in call('state', get=True)['clips'] if c['from'] != 'pc' and c['text'] == 'copied on the computer ١٢٣'], 15), call('state', get=True)['clips'])

# music: a web page that plays a sound stands in for a music app
import http.server, threading, wave, math, functools
os.makedirs(W + '/web'); wv = wave.open(W + '/web/t.wav', 'wb'); wv.setnchannels(1); wv.setsampwidth(2); wv.setframerate(8000)
wv.writeframes(b''.join(struct.pack('<h', int(3000 * math.sin(i / 6))) for i in range(8000 * 60))); wv.close()
open(W + '/web/index.html', 'w').write("<title>Song</title><audio id=a src=t.wav autoplay loop></audio><script>navigator.mediaSession.metadata=new MediaMetadata({title:'Paper Lanterns',artist:'The Long Drive'});a.play();document.onclick=()=>a.play()</script>")
class Q(http.server.SimpleHTTPRequestHandler):
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(('127.0.0.1', 8077), functools.partial(Q, directory=W + '/web')).serve_forever, daemon=True).start()
sh("echo 'chrome --disable-fre --no-default-browser-check --no-first-run --autoplay-policy=no-user-gesture-required' > /data/local/tmp/chrome-command-line; chmod 644 /data/local/tmp/chrome-command-line"); sh('am set-debug-app --persistent com.android.chrome')
sh('am start -a android.intent.action.VIEW -d http://10.0.2.2:8077/index.html com.android.chrome')
tap('No thanks', secs=9)
play = lambda s: until(lambda: (dev().get('media') or {}).get('playing') and dev()['media'], s)
m = play(20)
if not m: sh('am force-stop com.android.chrome'); time.sleep(2); sh('am start -a android.intent.action.VIEW -d http://10.0.2.2:8077/index.html?2 com.android.chrome'); tap('No thanks', secs=6); sh('input tap 500 1300'); m = play(40)
if not m: print('info ', sh('dumpsys media_session')[:2500]); check('what is playing', m and m['title'] == 'Paper Lanterns', m or dev().get('media'))
if not m: shot('music')
else:
    do('media.cmd', cmd='pause'); check('pausing it', until(lambda: not dev()['media']['playing'], 10)); do('media.cmd', cmd='play'); check('playing it', until(lambda: dev()['media']['playing'], 10)); do('media.cmd', cmd='pause')
do('volume.set', v=11); check('volume', until(lambda: dev()['info']['volume'] == 11, 10), dev()['info']['volume'])
do('ring', on=True); check('find my phone rings', until(lambda: 'state:started' in sh('dumpsys audio | grep USAGE_ALARM'), 20), adb('logcat', '-d', '-s', 'Tandem:*')[-800:] if failed else ''); do('ring', on=False)

# apps, the screen, clicking and typing
a = ask('apps'); check('the list of apps', any(x['name'] == 'Settings' for x in a), len(a))
sh(f'settings put secure enabled_accessibility_services {PKG}/app.tandem.TouchService'); sh('settings put secure accessibility_enabled 1')
check('screen control', until(lambda: dev()['info']['caps']['access'], 20))
sh('input keyevent HOME'); time.sleep(1)
do('app.open', pkg='com.android.settings')
check('opening an app from the computer', until(lambda: 'com.android.settings' in sh('dumpsys activity activities | grep -E "ResumedActivity"'), 20))

# the phone's own switches
sh(f'appops set {PKG} WRITE_SETTINGS allow'); sh(f'cmd notification allow_dnd {PKG}'); sh(f'appops set --uid {PKG} MANAGE_EXTERNAL_STORAGE allow'); sh(f'am start -n {PKG}/app.tandem.MainActivity'); time.sleep(3); shot('2b-switches'); sh('input keyevent HOME')
inf = lambda: dev()['info']
check('the new permissions', until(lambda: all(inf()['caps'].get(k) for k in ('settings', 'dnd', 'camera', 'calendar', 'files')), 20), inf()['caps']); print('info ', {k: v for k, v in inf().items() if k != 'caps'})
do('ctl.set', k='bright', v=.5); check('brightness', until(lambda: abs(inf()['bright'] - .5) < .02, 10) and 50 < int(sh('settings get system screen_brightness')) < 62, (inf()['bright'], sh('settings get system screen_brightness').strip()))
do('ctl.set', k='rotate', v=True); a1 = until(lambda: inf()['rotate'], 10); do('ctl.set', k='rotate', v=False); check('auto-rotate', a1 and until(lambda: not inf()['rotate'], 10))
do('ctl.set', k='vol.alarm', v=3); check('alarm volume', until(lambda: inf()['volumes']['alarm'][0] == 3, 10), inf()['volumes'])
do('ctl.set', k='ringer', v='vibrate'); a1 = until(lambda: inf()['ringer'] == 'vibrate', 10); do('ctl.set', k='ringer', v='silent'); a2 = until(lambda: inf()['ringer'] == 'silent', 10); do('ctl.set', k='ringer', v='normal'); a3 = until(lambda: inf()['ringer'] == 'normal' and not inf()['dnd'], 10)
check('vibrate, silent and sound', a1 and a2 and a3, (a1, a2, a3, inf()['ringer'], inf()['dnd']))
do('ctl.set', k='dnd', v=True); a1 = until(lambda: inf()['dnd'], 10); do('ctl.set', k='dnd', v=False); check('do not disturb', a1 and until(lambda: not inf()['dnd'], 10), inf()['dnd'])
if 'torch' in inf(): do('ctl.set', k='torch', v=True); a1 = until(lambda: inf()['torch'], 10); do('ctl.set', k='torch', v=False); check('flashlight', a1 and until(lambda: not inf()['torch'], 10))
else: print('info  this phone has no flashlight')
here = W + '/home/Downloads/Tandem/'; got = lambda n: until(lambda: os.path.exists(here + n) and os.path.getsize(here + n) > 0 and open(here + n, 'rb').read(), 25)
try: r = ask('screenshot')
except Exception as e: r = {'name': 'none', 'why': str(e)}
b = got(r['name']); check('a screenshot arrives on the computer', b and b[:4] == b'\x89PNG' and struct.unpack('>I', b[16:20])[0] > 900, r)
do('ctl.set', k='lock', v=True); a1 = until(lambda: 'mWakefulness=Awake' not in sh('dumpsys power | grep mWakefulness='), 12); do('wake'); check('locking and waking', a1 and until(lambda: 'mWakefulness=Awake' in sh('dumpsys power | grep mWakefulness='), 12)); sh('wm dismiss-keyguard'); time.sleep(2)
do('url.open', url='http://10.0.2.2:8077/index.html?link'); check('opening a link', until(lambda: 'chrome' in sh('dumpsys activity activities | grep -E "ResumedActivity"'), 20)); sh('am force-stop com.android.chrome'); sh('input keyevent HOME')
call(f"phone/{dev()['id']}/alarm.set", {'h': 6, 'm': 45, 'name': 'Early'}); print('info  alarm:', until(lambda: inf().get('nextAlarm'), 12), sh('dumpsys activity activities | grep -E "ResumedActivity"').strip()[:200]); do('timer.set', secs=600, name='Tea'); time.sleep(2); sh('input keyevent HOME')
do('ctl.panel', what='bluetooth'); check('opening the Bluetooth page', until(lambda: 'settings' in sh('dumpsys activity activities | grep -E "ResumedActivity"').lower(), 15)); time.sleep(3); sh('input keyevent HOME'); time.sleep(2)
do('setup.open', what='camera'); check('opening Tandem from the computer', until(lambda: PKG in sh('dumpsys activity activities | grep -E "ResumedActivity"'), 15)); time.sleep(3); shot('2c-pointed'); sh('input keyevent HOME')

# calendar
sh("content insert --uri 'content://com.android.calendar/calendars?caller_is_syncadapter=true&account_name=me&account_type=LOCAL' --bind account_name:s:me --bind account_type:s:LOCAL --bind name:s:mine --bind calendar_displayName:s:Mine --bind calendar_color:i:-49023 --bind calendar_access_level:i:700 --bind ownerAccount:s:me --bind visible:i:1 --bind sync_events:i:1 --bind isPrimary:i:1")
t0 = int(time.time() // 3600 + 2) * 3600000; do('cal.add', title='Walkthrough صباحا', where='5515 Main St', start=t0, end=t0 + 3600000)
e = until(lambda: [x for x in ask('cal.list', **{'from': t0 - 86400000, 'to': t0 + 86400000}) if x['title'] == 'Walkthrough صباحا'], 15); check('adding an event and seeing it', e and e[0]['start'] == t0 and e[0]['where'] == '5515 Main St', e or getattr(until, 'why', ''))

# the phone's storage
do('fs.mkdir', path='Documents/Deals'); r = call(f'send?d={i}&name=note.txt&size=5&mime=text/plain&dir=Documents/Deals', raw=b'hello')
l = until(lambda: ask('fs.list', path='Documents/Deals')['items'], 10); check('a folder, and a file copied into it', r['state'] == 'done' and l and l[0]['name'] == 'note.txt' and l[0]['size'] == 5, l or getattr(until, 'why', ''))
do('fs.get', path='Documents/Deals/note.txt'); check('getting it back', got('note.txt') == b'hello')
check('its picture', len(img('file', 'Pictures/Tandem/lot.jpg', 96)) > 300)
def refused(m, **p):
    try: ask(m, **p); return False
    except Exception: return True
check('nothing outside the storage', refused('fs.list', path='../../../data') and refused('fs.get', path='../../../system/build.prop') and refused('fs.delete', path='') and refused('fs.delete', path='DCIM'))
do('fs.rename', path='Documents/Deals/note.txt', to='renamed.txt'); do('fs.delete', path='Documents/Deals/renamed.txt'); check('renaming and deleting', until(lambda: ask('fs.list', path='Documents/Deals')['items'] == [], 10)); do('fs.delete', path='Documents/Deals')
do('app.open', pkg='com.android.settings'); time.sleep(3)

do('mirror.start', size=1280, fps=30); time.sleep(2); shot('3-ask')
tap('Start', 'Start now', 'Share screen', 'Start recording', 'Share entire screen'); on = until(lambda: (dev().get('mirror') or {}).get('state') == 'on', 20)
check('sharing the screen', on, dev().get('mirror'))
time.sleep(4); until(lambda: dev()['info']['caps']['access'], 20)

from playwright.sync_api import sync_playwright
with sync_playwright() as p:
    b = p.chromium.launch(executable_path=shutil.which('google-chrome'), args=['--no-sandbox', '--disable-gpu'])
    g = b.new_context(viewport={'width': 1240, 'height': 800}).new_page(); con = []
    g.on('console', lambda m: con.append(m.text)); g.on('pageerror', lambda e: con.append('ERROR ' + str(e)))
    g.goto(URL + '?k=' + I['token']); g.wait_for_timeout(1500); g.screenshot(path=f'{logs}/android{API}-computer-home.png')
    g.evaluate("go('messages')"); g.wait_for_timeout(1500); g.locator('.row').first.click(); g.wait_for_timeout(1500); g.screenshot(path=f'{logs}/android{API}-computer-texts.png')
    g.evaluate("go('apps')"); g.wait_for_timeout(4000); g.screenshot(path=f'{logs}/android{API}-computer-apps.png')
    g.evaluate("go('screen')"); ok = until(lambda: g.evaluate('view.frames') > 0, 20); g.wait_for_timeout(1500)
    check('the phone’s screen appears in the window', ok, con[-3:]); g.screenshot(path=f'{logs}/android{API}-computer-screen.png')
    lit = g.evaluate("(()=>{const c=document.querySelector('.device canvas');if(!c)return 0;const d=c.getContext('2d').getImageData(0,0,c.width,c.height).data;let s=new Set();for(let i=0;i<d.length;i+=4004)s.add(d[i]>>4<<8|d[i+1]>>4<<4|d[i+2]>>4);return s.size})()")
    check('it is a real picture', lit > 3, f'{lit} colours')
    if ok:
        q = g.locator('.device canvas').bounding_box()
        f0 = g.evaluate('view.frames'); g.mouse.move(q['x'] + q['width'] / 2, q['y'] + q['height'] * .75); g.mouse.down()
        for k in range(12): g.mouse.move(q['x'] + q['width'] / 2, q['y'] + q['height'] * (.75 - k * .035)); g.wait_for_timeout(25)
        g.mouse.up(); g.wait_for_timeout(1500); check('dragging scrolls the phone', g.evaluate('view.frames') - f0 > 5, g.evaluate('view.frames') - f0)
        g.screenshot(path=f'{logs}/android{API}-computer-scrolled.png')
        # Android's own search box, to click and type in
        sh('am start -W -a android.settings.APP_SEARCH_SETTINGS'); g.wait_for_timeout(5000); g.locator('.device canvas').focus(); g.keyboard.type('battery', delay=60); g.wait_for_timeout(5000)
        g.keyboard.press('Backspace'); g.wait_for_timeout(3000 if int(API) > 32 else 9000); g.screenshot(path=f'{logs}/android{API}-computer-typed.png')
        typed = until(lambda: [t for t, _, _ in nodes()], 40) or re.findall(r'mText="?([^"\n]*)|text=([a-z]+)', sh('dumpsys activity top | grep -iE "search_src_text|open_search_view_edit_text"')) or []; check('typing on the phone', 'batter' in typed, typed[:12]) if typed else print('info  this screen could not be read; see the picture of the typed text', flush=True); time.sleep(4); until(lambda: dev()['info']['caps']['access'], 20)
        g.evaluate("view.leave && 0"); g.locator('.tools button').nth(1).click(); g.wait_for_timeout(2500)
        check('the home button', 'launcher' in sh('dumpsys activity activities | grep -E "ResumedActivity"').lower())
        do('app.open', pkg='com.android.settings'); g.wait_for_timeout(1500); sh('settings put system accelerometer_rotation 0'); sh('settings put system user_rotation 1'); sh('cmd window user-rotation lock 1'); g.wait_for_timeout(5000)
        w = g.evaluate("[document.querySelector('.device canvas').width,document.querySelector('.device canvas').height]"); check('turning the phone', w[0] > w[1], w); g.screenshot(path=f'{logs}/android{API}-computer-turned.png')
        sh('settings put system user_rotation 0'); sh('cmd window user-rotation lock 0'); g.wait_for_timeout(2500)
    for v in ('controls', 'calendar', 'clock', 'files'): g.evaluate(f"go('{v}')"); g.wait_for_timeout(1800); g.screenshot(path=f'{logs}/android{API}-computer-{v}.png')
    do('mirror.stop'); time.sleep(2)
    g.evaluate("go('camera')"); ok = until(lambda: g.evaluate('view.frames') > 5, 30); g.wait_for_timeout(1500); check('the camera shows in the window', ok, (dev().get('camera'), con[-3:])); g.screenshot(path=f'{logs}/android{API}-computer-camera.png'); shot('6-camera')
    if ok:
        r = {}
        try: r = ask('cam.shoot')
        except Exception as e: print('info ', e)
        ph = r and got(r['name']); check('taking a photo', ph and ph[:2] == b'\xff\xd8' and len(ph) > 5000, (r, ph and len(ph)))
        do('cam.set', zoom=2); check('zoom', until(lambda: abs(dev()['camera']['zoom'] - min(2, dev()['camera']['max'])) < .1, 8), dev().get('camera'))
        do('cam.flip'); check('the front camera', until(lambda: dev()['camera'].get('facing') == 'front', 15), dev().get('camera')); f0 = g.evaluate('view.frames'); g.wait_for_timeout(2500); check('it keeps going', g.evaluate('view.frames') > f0 + 3); g.screenshot(path=f'{logs}/android{API}-computer-camera2.png')
        g.evaluate("go('home')"); check('leaving turns it off', until(lambda: (dev().get('camera') or {}).get('state') != 'on', 12), dev().get('camera'))
    bad = [c for c in con if 'ERROR' in c or 'Failed to load' not in c and 'video' not in c and 'GL Driver Message' not in c]; check('no errors in the window', not bad, bad[:4])
    b.close()
do('mirror.stop'); check('stopping', until(lambda: (dev().get('mirror') or {}).get('state') == 'off', 15))

# staying connected
adb('unroot'); time.sleep(4); adb('wait-for-device'); sh('input keyevent KEYCODE_SLEEP'); sh('dumpsys battery unplug'); time.sleep(2); print('info ', sh('dumpsys deviceidle force-idle').strip()); time.sleep(75)
print('info  posted:', sh("cmd notification post -S bigtext -t 'While asleep' box2 'still here'").strip()[:200]); check('stays connected while the phone sleeps', until(lambda: [n for n in dev()['notifs'] if n['title'] == 'While asleep'], 15) and dev()['online'])
sh('dumpsys deviceidle unforce'); sh('dumpsys battery reset'); sh('input keyevent KEYCODE_WAKEUP'); sh('wm dismiss-keyguard')
pc.kill(); pc.wait(); time.sleep(4); start_pc(); check('reconnects after the computer restarts', until(lambda: dev()['online'], 45))
sh('svc wifi disable'); sh('svc data disable'); time.sleep(3); sh('svc wifi enable'); sh('svc data enable')
time.sleep(6); check('reconnects after the network drops', until(lambda: dev()['online'] and ask('apps'), 90), getattr(until, 'why', ''))

# the switch, and what happens when the computer is gone
shown = lambda: bool(re.search(r'NotificationRecord\([^\n]*pkg=' + re.escape(PKG) + r'[^\n]*id=1 ', sh('dumpsys notification --noredact')))
running = lambda: 'LinkService' in sh(f'dumpsys activity services {PKG}')
screen = lambda: (sh('input keyevent KEYCODE_SLEEP'), time.sleep(3), sh('input keyevent KEYCODE_WAKEUP'), sh('wm dismiss-keyguard'))
def app():
    sh(f'am start -n {PKG}/app.tandem.MainActivity'); time.sleep(2)
    w, h = map(int, re.findall(r'(\d+)x(\d+)', sh('wm size'))[-1])
    for _ in range(8): # back to the top, along the edge where there's nothing to press
        if [1 for t, _, y in nodes() if t == 'Connection' and y > h * .2]: break
        sh(f'input swipe {w - 14} {int(h * .3)} {w - 14} {int(h * .8)} 350'); time.sleep(.6)
home = lambda: sh('input keyevent HOME')
app(); time.sleep(3); shot('3-switch'); check('connected, with its notification', until(lambda: dev()['online'] and shown() and running(), 20), (shown(), running()))
check('the switch is there', tap('Connection', secs=20)); check('turning it off disconnects', until(lambda: not dev()['online'], 10)); check('and takes the notification away', until(lambda: not shown() and not running(), 10), (shown(), running()))
time.sleep(1); shot('3-off'); check('the app says so', 'Turned off' in [t for t, _, _ in nodes()], [t for t, _, _ in nodes()][:8])
home(); screen(); time.sleep(4); app(); time.sleep(20); shot('3-still-off'); check('it stays off', not dev()['online'] and not shown() and not running(), (dev()['online'], shown(), running()))
tap('Connection', secs=20); check('turning it on connects', until(lambda: dev()['online'], 20)); check('and the notification is back', until(shown, 10)); home(); time.sleep(1)
pc.kill(); pc.wait(); check('looks for a computer that is gone', until(lambda: 'Looking for' in sh('dumpsys notification --noredact'), 8)); t0 = time.time(); shot('3-looking')
gone = until(lambda: not shown() and not running(), 90); check('and stops after a minute', gone and 40 < time.time() - t0 < 80, (round(time.time() - t0), shown(), running()))
time.sleep(25); screen(); time.sleep(2); check('without showing it when the screen comes on', not shown() and not running(), (shown(), running())); time.sleep(25)
app(); time.sleep(3); home(); time.sleep(1); check('nor when the app was just open', not shown() and not running(), (shown(), running())); time.sleep(62); app(); time.sleep(3); shot('3-idle'); print('info ', [t for t, _, _ in nodes()][:8]); home(); time.sleep(65)
start_pc(); time.sleep(3); check('the computer sees it as away', not dev()['online']); screen(); check('connects when the phone is unlocked', until(lambda: dev()['online'], 25)); print('info  with the notification:', shown(), running())
check('and works', until(lambda: ask('apps'), 15)); app(); check('opening the app brings the notification back', until(lambda: shown() and running(), 10), (shown(), running())); home()
T = f'{PKG}/app.tandem.LinkTile'; sh(f'cmd statusbar add-tile {T}'); time.sleep(3); sh('cmd statusbar expand-settings'); time.sleep(3); shot('3-tile'); sh(f'cmd statusbar click-tile {T}')
check('the switch in the panel turns it off', until(lambda: not dev()['online'] and not shown(), 15), (dev()['online'], shown())); time.sleep(2); shot('3-tile-off'); sh(f'cmd statusbar click-tile {T}'); check('and on', until(lambda: dev()['online'] and shown(), 30), (dev()['online'], shown())); sh('cmd statusbar collapse'); sh('cmd statusbar remove-tile ' + T); time.sleep(1)

# texts that Android holds back
sh(f'appops set {PKG} ACCESS_RESTRICTED_SETTINGS deny'); print('info  held back:', sh(f'appops get {PKG} ACCESS_RESTRICTED_SETTINGS').strip()[:200])
for x in ('READ_SMS', 'SEND_SMS'): sh(f'pm revoke {PKG} android.permission.{x}')
sh(f'am start -n {PKG}/app.tandem.MainActivity')
check('connects again with the texts off', until(lambda: dev()['online'] and dev()['info']['caps']['sms'] is False, 60), dev().get('info'))
adb('emu', 'sms', 'send', '2105550144', 'Only in a notification')
r = until(lambda: [x for x in [ask('msg.threads')] if any('Only in a notification' in t['snippet'] for t in x['threads'])], 30)
if check('a text shows up without the permission', r and r[0]['problem'] == 'permission:sms', r or ([(n['pkg'], n['title'], n.get('chat')) for n in dev()['notifs'] if n.get('chat')], ask('msg.threads'))):
    t = [t for t in r[0]['threads'] if 'Only in' in t['snippet']][0]; print('info ', t)
    if not t.get('no'):
        do('msg.send', id=t['id'], text='Answered without it'); check('and can be answered', until(lambda: 'Answered without it' in sh('content query --uri content://sms/sent --projection body'), 20), ask('msg.messages', id=t['id']))
do('setup.open', what='sms'); time.sleep(4); tap('Texts', secs=15); time.sleep(3); shot('4-held'); seen = [t for t, _, _ in nodes()]; print('info  after tapping Texts:', seen[:12])
g = lambda: [t for t, _, _ in nodes() if 'Android is holding this one back' in t or 'Android said no' in t]
if not g(): tap('OK', 'Close', 'Don’t allow', "Don't allow", 'Dismiss', secs=8); time.sleep(2)
ok = until(g, 15); shot('4-guide'); check('the app shows what to do', ok, [t for t, _, _ in nodes()][:30])
tap('Open the app info', secs=10); check('and opens the right page', until(lambda: 'settings' in sh('dumpsys activity activities | grep -E "ResumedActivity"').lower(), 10)); time.sleep(2); shot('4-info')
sh(f'appops set {PKG} ACCESS_RESTRICTED_SETTINGS allow')
for x in ('READ_SMS', 'SEND_SMS'): sh(f'pm grant {PKG} android.permission.{x}')
sh('input keyevent BACK'); time.sleep(2); check('once allowed, the guide goes and the texts come', until(lambda: dev()['info']['caps']['sms'] and not ask('msg.threads').get('problem'), 30) and not g(), dev()['info']['caps'])
sh(f'am start -n {PKG}/app.tandem.MainActivity'); time.sleep(3); shot('4-end')
call('do/forget', {'device': dev()['id']}); time.sleep(3); shot('5-removed'); check('removing the phone disconnects it', until(lambda: 'Scan the code' in [t for t, _, _ in nodes()], 20))

log = adb('logcat', '-d'); open(f'{logs}/android{API}-logcat.txt', 'w').write('\n'.join(l for l in log.splitlines() if 'Tandem' in l or 'AndroidRuntime' in l or 'tandem' in l)[-300000:])
crash = [l for l in log.splitlines() if f'Process: {PKG}' in l]; check('never crashed', not crash, crash)
pc.kill()
print(f'\n{len(failed)} failed: {failed}' if failed else '\nEverything passed')
sys.exit(1 if failed else 0)
