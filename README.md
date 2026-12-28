# Tandem

Your phone on your laptop, on a home screen made of glass: calls, texts, music, maps, photos, the camera, the phone's switches and its own apps.

**[Download Tandem for Windows](https://github.com/Malzu22/tandem/raw/dist/Tandem.exe)**. The Samsung app is inside it. The iPhone needs no app.

![Tandem on a laptop](docs/home.png)

![The phone's switches on the laptop](docs/controls.png)

![An iPhone, over Bluetooth](docs/iphone.png)

![The app on a Samsung](docs/phone.png)

## Setting it up

1. Open `Tandem.exe` on Windows 10 or 11. It isn't signed, so Windows shows a blue warning the first time: click **More info**, then **Run anyway**. When Windows asks about the network, click **Allow**.
2. Put the phone on the same Wi‑Fi, and point its normal camera at the code on the screen.
3. Follow the page that opens.

**Samsung and other Android phones (Android 8 or newer).** Tap Download Tandem and open the file, then come back to the page and tap Connect this phone. In the app, turn on the parts you want.

- If Samsung blocks the install: Settings, Security and privacy, **Auto Blocker**, off. You can turn it on again afterwards.
- If Texts, Notifications or Screen control won't turn on: Android holds them back for apps that aren't from a store. Tap the switch once, then the app shows the steps: open the app info, tap the three dots, choose **Allow restricted settings**, and allow it.

**Turning it off.** The app has a switch called **Connection**. While it's off, nothing of Tandem runs on the phone and there's no notification. **Turn off** on the notification does the same. On Android 13 or newer the app can also add the switch to the phone's pull-down panel. With the switch on, the phone looks for the computer for a minute after losing it, then stops and takes its notification away. It checks again for a few seconds when you unlock the phone or join a Wi‑Fi (this needs Notifications to be on), and when you open the app.

**iPhone.** Tap Connect this iPhone. To keep it, tap Share in Safari and Add to Home Screen. This part is for photos, files and copying.

**The iPhone's texts, notifications, calls and music** come over Bluetooth, the way a car gets them, with nothing installed on the iPhone. On Tandem's home screen click **Get its texts and notifications**:

1. On the iPhone open Settings, Bluetooth, and leave that screen open.
2. In Tandem click **Add the iPhone**, pick it in the window that opens, and tap Pair on both. Allow what the iPhone asks.
3. Pick the iPhone in Tandem. If it says that something is off, go back to Settings, Bluetooth on the iPhone, tap the small **i** next to the laptop's name, and turn on Share System Notifications, Show Notifications and Sync Contacts.

If those switches are missing, or the iPhone was paired before Tandem was open, forget it on both sides and pair it again while Tandem is running. Only one program can read the texts at a time, so disconnect the iPhone in Microsoft's Phone Link first if you use that.

**Updating.** Download `Tandem.exe` again and open it: it closes the older one and takes its place, with your phones still connected. Then click **Update Tandem on your phone** on the home screen and scan the code.

## What works on which phone

| | Samsung / Android | iPhone |
|---|---|---|
| Photos and files, both ways | Yes | Yes |
| Copy on one, paste on the other | Yes | Yes, on Tandem's page |
| Notifications | Yes, with answers | Yes, over Bluetooth. Texts can be answered |
| Texts | Yes | Yes, over Bluetooth: iMessage and SMS, without pictures. Groups can be read, not answered |
| Chats from other apps (WhatsApp and so on) in Messages | Yes, from their notifications | As notifications |
| Calls | Start, answer and end them; you talk on the phone | See who calls, answer or decline |
| Music controls | Yes | Yes, over Bluetooth |
| Directions | Yes | No |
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
- Chats sent as RCS (the "chat features" in Google Messages) aren't in the phone's text message store, so Messages shows them from the moment they appear in a notification. For all of them, use **Use Google Messages**, which opens Google's own page.
- An iPhone hands over its newest texts and everything that comes in while it's connected, not its whole history.
- Android asks on the phone every time the screen is shared. Apps such as banks can hide themselves; they show up black.
- Typing on the phone's screen works best on Android 13 and newer. On older ones the Backspace key sometimes misses.
- What you copy on the phone goes to the laptop when you tap **Copy to laptop** on Tandem's notification. Android doesn't let apps read the clipboard in the background.

## Privacy

The phone and the computer talk directly over your own network or Bluetooth. Nothing goes through the internet, and there is no account.

- **Android:** every connection uses TLS, and the phone only accepts the certificate whose fingerprint was in the code it scanned. Each phone has its own key, and removing it in Settings ends its access.
- **iPhone:** Safari opens a plain web page on your computer with a secret address, without encryption of its own. Use it on Wi‑Fi you trust, such as at home.
- Messages that Tandem keeps (an iPhone's texts, and chats from notifications) are stored on the computer encrypted for your Windows account, and deleted when you remove the phone.
- The window on the computer can only be opened from that computer, with a token that changes each time.
- Passwords copied from a password manager are left out of the shared clipboard.

## How it's made

| Folder | What it is |
|---|---|
| `engine/` | Pairing, the link to the phone, files and the two web servers (Go) |
| `iphone/` | An iPhone over Bluetooth: Apple's notification and media services, and the MAP and PBAP profiles for texts and contacts |
| `bluetooth/` | Windows' Bluetooth, called directly |
| `desktop/`, `cmd/tandem/` | The Windows program: icon, pop-ups, clipboard, window |
| `web/ui/` | The laptop's screen. `glass.js` draws the wallpaper and the glass with WebGL |
| `web/join/` | The page after the code, and the iPhone page |
| `android/` | The Android app (Kotlin) |
| `cmd/simphone/`, `cmd/simtandem/` | A stand-in Android phone, and Tandem with a stand-in iPhone, for testing |

Every push builds both apps, runs the program on Windows, and installs the app on emulated phones with Android 12, 14 and 16, where a script pairs the two and tries each feature (`android/test/device_test.py`).

```
go test ./...
go run ./cmd/tandem
```

The signed app that ends up inside `Tandem.exe` is `web/apk/Tandem.apk`. Its signing key isn't in this repository.

The order of calls that keeps an iPhone's notifications coming on Windows was learned from [AncsBridge](https://github.com/ldzero/AncsBridge) (MIT) and [PulseBridge](https://github.com/ArgentNova/PulseBridge).

The glass follows the recipe of the liquid glass block in [HyperFrames](https://github.com/heygen-com/hyperframes) by HeyGen (Apache 2.0). Uses [gorilla/websocket](https://github.com/gorilla/websocket) (BSD), [go-qrcode](https://github.com/skip2/go-qrcode) (MIT), [Phosphor icons](https://phosphoricons.com) (MIT) and the [Inter](https://github.com/rsms/inter) typeface (OFL).
