"""Runs Tandem.exe on real Windows with a stand-in phone.
usage: python test.py Tandem.exe simphone.exe logs"""
import ctypes, json, os, shutil, subprocess, sys, time, urllib.request
from ctypes import wintypes
exe, sim, logs = map(os.path.abspath, sys.argv[1:4]); os.makedirs(logs, exist_ok=True)
W = os.path.join(os.environ['TEMP'], 'tandem-test'); shutil.rmtree(W, ignore_errors=True); os.makedirs(W)
os.environ['LOCALAPPDATA_REAL'] = os.environ['LOCALAPPDATA']; failed = []
def check(n, ok, x=''):
    print(('PASS  ' if ok else 'FAIL  ') + n, x, flush=True)
    if not ok: failed.append(n)
def until(f, s=20):
    e = time.time() + s
    while time.time() < e:
        try:
            r = f()
            if r: return r
        except Exception as x: until.why = x
        time.sleep(.3)
data = os.path.join(W, 'data')
pc = subprocess.Popen([exe, '-data', data, '-hosts', '127.0.0.1'])
run = os.path.join(data, 'running.json')
check('starts', until(lambda: os.path.getsize(run) > 5)); I = json.load(open(run)); URL = f"http://127.0.0.1:{I['port']}/"
def call(p, b=None, get=False, raw=None):
    r = urllib.request.Request(URL + p, data=None if get else raw if raw is not None else json.dumps(b or {}).encode(), headers={'X-Tandem-Token': I['token']})
    return json.loads(urllib.request.urlopen(r, timeout=30).read())
state = lambda: call('state', get=True)
u32 = ctypes.windll.user32
def windows():
    out = []; P = ctypes.WINFUNCTYPE(ctypes.c_bool, wintypes.HWND, wintypes.LPARAM)
    def f(h, _):
        t = ctypes.create_unicode_buffer(200); c = ctypes.create_unicode_buffer(200); u32.GetWindowTextW(h, t, 200); u32.GetClassNameW(h, c, 200)
        out.append((t.value, c.value, bool(u32.IsWindowVisible(h)))); return True
    u32.EnumWindows(P(f), 0); return out
check('its window opens', until(lambda: any(t == 'Tandem' and c == 'Chrome_WidgetWin_1' and v for t, c, v in windows()), 40), [w for w in windows() if w[2] and w[0]][:8])
check('the icon next to the clock', any(c == 'TandemTray' for _, c, _ in windows()))
print('info  folder', state()['settings']['downloadDir'], 'name', state()['settings']['name'])
from PIL import ImageGrab
def shot(n):
    try: ImageGrab.grab().save(os.path.join(logs, f'windows-{n}.png'))
    except Exception as e: print('info  no picture:', e)
time.sleep(3); shot('1-code')
url = call('do/pair')['addresses'][0]['url']
s = subprocess.Popen([sim, '-dir', W, url], stdin=subprocess.PIPE, stdout=open(os.path.join(W, 'sim.log'), 'w'), text=True)
check('a phone pairs', until(lambda: state()['devices'][0]['online'])); time.sleep(3); shot('2-home')
say = lambda m: (s.stdin.write(json.dumps(m) + '\n'), s.stdin.flush())
def clip(text=None):
    if text is not None: subprocess.run(['powershell', '-NoProfile', '-Command', f"Set-Clipboard -Value '{text}'"], check=True)
    else: return subprocess.run(['powershell', '-NoProfile', '-Command', '[Console]::OutputEncoding=[Text.Encoding]::UTF8; Get-Clipboard -Raw'], capture_output=True).stdout.decode('utf8', 'replace').strip()
say({'t': 'clip', 'p': {'text': 'مرحبا from the phone'}}); check('phone to Windows clipboard', until(lambda: clip() == 'مرحبا from the phone'), repr(clip()))
clip('typed in Windows'); check('Windows to phone clipboard', until(lambda: 'typed in Windows' in open(os.path.join(W, 'sim.log'), encoding='utf8').read()))
big = os.path.join(W, 'report.bin'); open(big, 'wb').write(os.urandom(12_000_000)); say({'t': 'upload', 'p': {'path': big}})
t = until(lambda: [t for t in state()['transfers'] if t['state'] == 'done'], 40); check('a file from the phone', t and open(t[0]['path'], 'rb').read() == open(big, 'rb').read(), t and t[0]['path'])
if t: os.remove(t[0]['path'])
r = call(f"send?d={state()['devices'][0]['id']}&name=x.bin&size=3000000", raw=b'x' * 3000000); check('a file to the phone', r['state'] == 'done')
h = u32.FindWindowW('Chrome_WidgetWin_1', 'Tandem'); u32.ShowWindow(h, 6); time.sleep(1)
say({'t': 'notif', 'p': {'key': 'z', 'app': 'Messages', 'title': 'Sam', 'text': 'Pop-up test', 'time': int(time.time() * 1000)}}); time.sleep(2.5); shot('3-popup'); call('do/show'); time.sleep(1.5); check('comes back to the front', not u32.IsIconic(h))
import winreg
def startup():
    try: return winreg.QueryValueEx(winreg.OpenKey(winreg.HKEY_CURRENT_USER, r'Software\Microsoft\Windows\CurrentVersion\Run'), 'Tandem')[0]
    except OSError: return None
call('do/settings', {**state()['settings'], 'startWithPC': True}); check('start with Windows: on', startup() and startup().endswith('-background'), startup())
call('do/settings', {**state()['settings'], 'startWithPC': False}); check('start with Windows: off', startup() is None)
two = subprocess.Popen([exe, '-data', data]); check('a second start only shows the first one', two.wait(20) == 0 and pc.poll() is None)
call('do/quit'); until(lambda: pc.poll() is not None, 15)
if os.path.exists('older.exe'): # opening a newer download takes over from the one that is running
    old = subprocess.Popen([os.path.abspath('older.exe'), '-data', data, '-hosts', '127.0.0.1']); time.sleep(8)
    pc = subprocess.Popen([exe, '-data', data, '-hosts', '127.0.0.1']); check('an update closes the older one', until(lambda: old.poll() is not None, 20)); time.sleep(6)
    I = json.load(open(os.path.join(data, 'running.json'))); URL = f"http://127.0.0.1:{I['port']}/"; check('and takes its place, with the phone', state()['version'] != '0.9.0' and len(state()['devices']) == 1, state()['version'])
call('do/quit'); check('quits', until(lambda: pc.poll() is not None, 15)); s.kill()
log = open(os.path.join(data, 'tandem.log'), encoding='utf8').read(); check('Windows accepts the pop-ups', "didn't take" not in log and "couldn't add" not in log); print(log[-1500:])
print('failed:', failed) if failed else print('Everything passed')
sys.exit(1 if failed else 0)
