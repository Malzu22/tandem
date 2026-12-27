# Tandem

Your phone on your laptop, on a home screen made of glass: calls, texts, music, maps, photos, the camera, the phone's switches and its own apps.

**[Download Tandem for Windows](https://github.com/Malzu22/tandem/raw/dist/Tandem.exe)**. The Samsung app is inside it. The iPhone needs no app.

![Tandem on a laptop](docs/home.png)

![The phone's switches on the laptop](docs/controls.png)

![The app on a Samsung](docs/phone.png)

## Setting it up

1. Open `Tandem.exe` on Windows 10 or 11. It isn't signed, so Windows shows a blue warning the first time: click **More info**, then **Run anyway**. When Windows asks about the network, click **Allow**.
2. Put the phone on the same Wi‑Fi, and point its normal camera at the code on the screen.
3. Follow the page that opens.

**Samsung and other Android phones (Android 8 or newer).** Tap Download Tandem and open the file, then come back to the page and tap Connect this phone. In the app, turn on the parts you want.

- If Samsung blocks the install: Settings, Security and privacy, **Auto Blocker**, off. You can turn it on again afterwards.
- If a switch is grey: open the app info from Tandem, tap the three dots, and choose **Allow restricted settings**. Android asks for this with every app that isn't from a store.

**iPhone.** Tap Connect this iPhone. To keep it, tap Share in Safari and Add to Home Screen.

**Updating.** Download `Tandem.exe` again and open it: it closes the older one and takes its place, with your phones still connected. Then click **Update Tandem on your phone** on the home screen and scan the code.

## What works on which phone

| | Samsung / Android | iPhone |
|---|---|---|
| Photos and files, both ways | Yes | Yes |
| Copy on one, paste on the other | Yes | Yes, on Tandem's page |
| Notifications, with answers | Yes | No |
| Texts (SMS and MMS) | Yes | No |
| Start, answer and end calls | Yes, you talk on the phone | No |
| Music controls, directions | Yes | No |
| See and use the phone's screen | Yes | No |
| Browse photos, open apps, find my phone | Yes | No |
| Flashlight, brightness, every volume, silent, Do not disturb, auto-rotate, lock, wake | Yes | No |
| Screenshots that land on the laptop | Yes, Android 11 or newer | No |
| Use the phone's camera from the laptop, and take photos | Yes | No |
| Calendar, alarms and timers | Yes | No |
| Look through the phone's storage, copy both ways, delete | Yes | No |

Good to know:

- Android doesn't let apps switch Wi‑Fi, Bluetooth, the hotspot or airplane mode. Those buttons open the right page of the phone's settings on the laptop, one click from the switch.
- While the camera is in use it also shows on the phone, with a Stop button.
- Chats sent as RCS (the "chat features" in Google Messages) aren't in the phone's text message store, so they show up as notifications you can answer, not in Messages.
- Android asks on the phone every time the screen is shared. Apps such as banks can hide themselves; they show up black.
- Typing on the phone's screen works best on Android 13 and newer. On older ones the Backspace key sometimes misses.
- What you copy on the phone goes to the laptop when you tap **Copy to laptop** on Tandem's notification. Android doesn't let apps read the clipboard in the background.

## Privacy

The phone and the computer talk directly over your own network. Nothing goes through the internet, and there is no account.

- **Android:** every connection uses TLS, and the phone only accepts the certificate whose fingerprint was in the code it scanned. Each phone has its own key, and removing it in Settings ends its access.
- **iPhone:** Safari opens a plain web page on your computer with a secret address, without encryption of its own. Use it on Wi‑Fi you trust, such as at home.
- The window on the computer can only be opened from that computer, with a token that changes each time.
- Passwords copied from a password manager are left out of the shared clipboard.

## How it's made

| Folder | What it is |
|---|---|
| `engine/` | Pairing, the link to the phone, files and the two web servers (Go) |
| `desktop/`, `cmd/tandem/` | The Windows program: icon, pop-ups, clipboard, window |
| `web/ui/` | The laptop's screen. `glass.js` draws the wallpaper and the glass with WebGL |
| `web/join/` | The page after the code, and the iPhone page |
| `android/` | The Android app (Kotlin) |
| `cmd/simphone/` | A stand-in phone for testing |

Every push builds both apps, runs the program on Windows, and installs the app on emulated phones with Android 12, 14 and 16, where a script pairs the two and tries each feature (`android/test/device_test.py`).

```
go test ./engine
go run ./cmd/tandem
```

The signed app that ends up inside `Tandem.exe` is `web/apk/Tandem.apk`. Its signing key isn't in this repository.

The glass follows the recipe of the liquid glass block in [HyperFrames](https://github.com/heygen-com/hyperframes) by HeyGen (Apache 2.0). Uses [gorilla/websocket](https://github.com/gorilla/websocket) (BSD), [go-qrcode](https://github.com/skip2/go-qrcode) (MIT), [Phosphor icons](https://phosphoricons.com) (MIT) and the [Inter](https://github.com/rsms/inter) typeface (OFL).
