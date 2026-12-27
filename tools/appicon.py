"""Draws the app icon for Windows, the phone pages and Android.
usage: python tools/appicon.py $PWD/tools/appicon.html   (needs playwright and pillow)"""
import io, sys
from PIL import Image, ImageDraw, ImageChops
from playwright.sync_api import sync_playwright
N = 1024
def squircle(n, k=5):  # the soft square that phones use for icons
    m = Image.new('L', (n * 2, n * 2), 0); d = ImageDraw.Draw(m); import math
    pts = []
    for i in range(720):
        t = i * math.pi / 360; c, s = math.cos(t), math.sin(t)
        pts.append((n + n * .995 * math.copysign(abs(c) ** (2 / k), c), n + n * .995 * math.copysign(abs(s) ** (2 / k), s)))
    d.polygon(pts, fill=255)
    return m.resize((n, n), Image.LANCZOS)
with sync_playwright() as p:
    b = p.chromium.launch(executable_path='/usr/bin/google-chrome', args=['--no-sandbox', '--allow-file-access-from-files', '--use-angle=swiftshader', '--enable-unsafe-swiftshader'])
    g = b.new_page(viewport={'width': N, 'height': N}); g.goto('file://' + sys.argv[1])
    g.evaluate("Glass.set('day','dusk');Glass.at(163)"); g.wait_for_timeout(1500)
    full = Image.open(io.BytesIO(g.screenshot())).convert('RGB')
    g.evaluate("document.body.className='noshape'"); g.wait_for_timeout(200); back = Image.open(io.BytesIO(g.screenshot())).convert('RGB')
    g.evaluate("document.body.className='nobg';document.body.style.background='transparent'"); g.wait_for_timeout(200); shapes = Image.open(io.BytesIO(g.screenshot(omit_background=True))).convert('RGBA')
    b.close()
icon = full.convert('RGBA'); icon.putalpha(squircle(N))
# a light edge, like the icons inside the app
icon.resize((256, 256), Image.LANCZOS).save('web/ui/icon.png'); icon.resize((256, 256), Image.LANCZOS).save('web/join/icon.png')
full.resize((180, 180), Image.LANCZOS).save('web/join/touch.png')
icon.resize((256, 256), Image.LANCZOS).save('packaging/windows/tandem.ico', sizes=[(s, s) for s in (16, 20, 24, 32, 40, 48, 64, 128, 256)])
R = 'android/app/src/main/res/'
icon.resize((192, 192), Image.LANCZOS).save(R + 'mipmap-xxxhdpi/ic_launcher.png')
back.resize((432, 432), Image.LANCZOS).save(R + 'mipmap-xxxhdpi/ic_back.png')
f = Image.new('RGBA', (432, 432)); s = shapes.resize((290, 290), Image.LANCZOS); f.alpha_composite(s, (71, 71)); f.save(R + 'mipmap-xxxhdpi/ic_front.png')
