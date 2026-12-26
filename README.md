# Tandem

Your phone on your laptop, on a screen that works like a car's: big signs for calls, texts, music, maps, photos and the phone's own apps.

**[Download Tandem for Windows](https://github.com/Malzu22/tandem/raw/dist/Tandem.exe)**. The Samsung app is inside it. The iPhone needs no app.

![Tandem on a laptop](docs/home.png)

![Using the phone's screen on the laptop](docs/screen.png)

## Setting it up

1. Open `Tandem.exe` on Windows 10 or 11. It isn't signed, so Windows shows a blue warning the first time: click **More info**, then **Run anyway**. When Windows asks about the network, click **Allow**.
2. Put the phone on the same Wi‑Fi, and point its normal camera at the code on the screen.
3. Follow the page that opens.

**Samsung and other Android phones (Android 8 or newer).** Tap Download Tandem and open the file, then come back to the page and tap Connect this phone. In the app, turn on the parts you want.

- If Samsung blocks the install: Settings, Security and privacy, **Auto Blocker**, off. You can turn it on again afterwards.
- If a switch is grey: open the app info from Tandem, tap the three dots, and choose **Allow restricted settings**. Android asks for this with every app that isn't from a store.

**iPhone.** Tap Connect this iPhone. To keep it, tap Share in Safari and Add to Home Screen.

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

Apple doesn't let other companies' apps do the rest.

Good to know:

- Chats sent as RCS (the "chat features" in Google Messages) aren't in the phone's text message store, so they show up as notifications you can answer, not in Messages.
- Android asks on the phone every time the screen is shared. Apps such as banks can hide themselves; they show up black.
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
| `web/ui/` | The laptop's screen |
| `web/join/` | The page after the code, and the iPhone page |
| `android/` | The Android app (Kotlin) |
| `cmd/simphone/` | A stand-in phone for testing |

Every push builds both apps, runs the program on Windows, and installs the app on emulated phones with Android 12, 14 and 16, where a script pairs the two and tries each feature (`android/test/device_test.py`).

```
go test ./engine
go run ./cmd/tandem
```

The signed app that ends up inside `Tandem.exe` is `web/apk/Tandem.apk`. Its signing key isn't in this repository.

Uses [gorilla/websocket](https://github.com/gorilla/websocket) (BSD), [go-qrcode](https://github.com/skip2/go-qrcode) (MIT), [Phosphor icons](https://phosphoricons.com) (MIT) and the [Overpass](https://github.com/RedHatOfficial/Overpass) typeface (OFL).
