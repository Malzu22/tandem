"""Collects the Phosphor icons (MIT) that Tandem uses into one sprite.
usage: python tools/icons.py path/to/@phosphor-icons/core/assets"""
import re, sys
src = sys.argv[1]
want = {'phone': 'phone-fill', 'messages': 'chat-centered-text-fill', 'music': 'music-notes-fill', 'maps': 'navigation-arrow-fill',
 'photos': 'image-fill', 'alerts': 'bell-fill', 'apps': 'squares-four-fill', 'screen': 'device-mobile-fill', 'files': 'folder-fill',
 'clipboard': 'clipboard-text-fill', 'ring': 'bell-ringing-fill', 'settings': 'gear-six-fill', 'home': 'house-fill', 'play': 'play-fill',
 'pause': 'pause-fill', 'next': 'skip-forward-fill', 'prev': 'skip-back-fill', 'volume': 'speaker-high-fill', 'down': 'phone-disconnect-fill',
 'send': 'paper-plane-right-fill', 'search': 'magnifying-glass-bold', 'x': 'x-bold', 'back': 'caret-left-bold', 'recents': 'stack-bold',
 'circle': 'circle-bold', 'lock': 'lock-simple-fill', 'plus': 'plus-bold', 'save': 'download-simple-bold', 'upload': 'upload-simple-bold',
 'missed': 'phone-x-fill', 'in': 'phone-incoming-fill', 'out': 'phone-outgoing-fill', 'bolt': 'lightning-fill', 'full': 'corners-out-bold',
 'copy': 'copy-bold', 'erase': 'backspace-fill', 'check': 'check-bold', 'right': 'caret-right-bold', 'folder': 'folder-open-bold',
 'warning': 'warning-circle-fill', 'person': 'user-fill', 'compose': 'note-pencil-bold', 'video': 'video-camera-fill', 'shade': 'caret-double-down-bold',
 'keyboard': 'keyboard-fill', 'laptop': 'laptop-fill', 'qr': 'qr-code-bold', 'star': 'star-fill', 'wifi': 'wifi-high-bold', 'share': 'share-fat-fill',
 'flash': 'flashlight-fill', 'moon': 'moon-fill', 'sun': 'sun-fill', 'autosun': 'sun-dim-fill', 'rotate': 'device-rotate-fill', 'camera': 'camera-fill',
 'flip': 'camera-rotate-fill', 'calendar': 'calendar-dots-fill', 'alarm': 'alarm-fill', 'timer': 'timer-fill', 'bt': 'bluetooth-bold', 'hotspot': 'broadcast-fill',
 'cell': 'cell-signal-full-fill', 'plane': 'airplane-tilt-fill', 'vibrate': 'vibrate-fill', 'silent': 'bell-slash-fill', 'shot': 'frame-corners-fill', 'storage': 'hard-drive-fill',
 'link': 'link-bold', 'controls': 'sliders-horizontal-fill', 'trash': 'trash-fill', 'pencil': 'pencil-simple-fill', 'file': 'file-fill', 'pdf': 'file-pdf-fill', 'zip': 'file-zip-fill',
 'sheet': 'file-xls-fill', 'audio': 'file-audio-fill', 'doc': 'file-doc-fill', 'palette': 'palette-fill', 'newfolder': 'folder-plus-fill', 'dir': 'folder-fill', 'clock': 'clock-fill',
 'open': 'caret-up-down-bold', 'talk': 'phone-call-fill', 'update': 'arrow-circle-up-fill', 'pin': 'map-pin-fill', 'power': 'power-bold', 'heat': 'thermometer-simple-fill',
 'chip': 'cpu-fill', 'crop': 'crop-bold', 'user': 'user-circle-fill', 'plug': 'plugs-connected-fill', 'left': 'caret-left-bold'}
out = ['<svg xmlns="http://www.w3.org/2000/svg">']
for k, f in want.items():
    w = f.rsplit('-', 1)[1]
    s = open(f'{src}/{w}/{f}.svg').read()
    out.append(f'<symbol id="{k}" viewBox="0 0 256 256">' + re.search(r'<svg[^>]*>(.*)</svg>', s, re.S).group(1) + '</symbol>')
out.append('</svg>')
for d in ('web/ui', 'web/join', 'android/app/src/main/assets/ui'):
    import os
    os.makedirs(d, exist_ok=True)
    open(f'{d}/icons.svg', 'w').write('\n'.join(out))
