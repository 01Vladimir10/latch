# Latch

Two-factor codes on your Windows PC and Android phone, in an encrypted vault on each device. Optionally kept in step through your own Google Drive.

- **Fast.** Press <kbd>Alt</kbd>+<kbd>Shift</kbd>+<kbd>O</kbd> anywhere, type a few letters, press <kbd>Enter</kbd>, paste.
- **Easy to fill.** Scan a QR code from your screen, webcam or an image, paste a link, or type a setup key. Google Authenticator exports are supported, so moving from a phone takes a minute.
- **Private.** No tracking and no Latch server. No account or cloud either, unless you turn on sync.

## Install

There is no download yet: [build it](#development) first. Then open `LatchSetup.exe` and click **Install**. It is a single file, needs no administrator password, and adds Latch to the Start menu. To update, open a newer `LatchSetup.exe`. To remove Latch, use Windows Settings → Apps; your encrypted vault is kept.

For Android 11 or later, copy `Latch.apk` to the phone and open it. The phone works with or without a PC. It opens with your fingerprint or screen lock.

Setup is not signed with a code-signing certificate, so Windows may warn about it if it was downloaded.

## Before you rely on it

1. **Write down your master password.** It cannot be reset by anyone.
2. **Make a backup** (Settings → Backup) and keep it off this computer. If the disk dies without one, you will need each service's recovery codes.
3. **Keep your phone's authenticator** until you have signed in once with a code from Latch for each account.

Time-based codes need a correct clock. If a site rejects a code, check Windows Settings → Time & language → *Sync now*.

## Sync

Settings → Sync connects Latch to your Google Drive. Accounts are encrypted before they leave the device. To add another device, sign in to the same Google account there and type your master password once.

On a PC you also get a **recovery code of 24 words**, in case you forget the master password. Copy it into a password manager or save it as a file, but don't keep it in the same Google account.

- **Don't lock yourself out.** If the code for your Google account is only in Latch, you cannot reach Google Drive without it. Keep [Google's own backup codes](https://support.google.com/accounts/answer/1187538) on paper as well.
- Sync does not replace a backup: deleting an account deletes it on every device.

## Keyboard

| Keys | Action |
| --- | --- |
| Alt+Shift+O | Open or hide Latch from anywhere (can be changed) |
| Ctrl+K or / | Search |
| ↑ ↓ Enter | Choose an account and copy its code |
| Ctrl+N | New account |
| Ctrl+L | Lock |
| Ctrl+, | Settings |

## Security

See [docs/SECURITY.md](docs/SECURITY.md) for the design, the file format and what Latch does *not* protect against.

## Development

Needs [Go](https://go.dev/dl), [Node.js](https://nodejs.org) and [pnpm](https://pnpm.io).

```powershell
.\scripts\build.ps1        # writes build\bin\LatchSetup.exe
.\scripts\test.ps1         # vet, unit tests, types, known vulnerabilities
.\scripts\test.ps1 -E2E    # also drives the real app
.\scripts\test.ps1 -Desktop    # shortcut and tray menu, with real key presses and clicks
.\scripts\build-android.ps1    # writes build\bin\Latch.apk
```

| Path | Contents |
| --- | --- |
| `internal/otp` | HOTP/TOTP, `otpauth://` links, Google Authenticator exports |
| `internal/vault` | Encryption, file format, storage |
| `internal/syncer` | Exchanging encrypted files between devices |
| `internal/gdrive` | Google sign-in, and the hidden Google Drive folder that holds those files |
| `internal/strength` | Rules for master passwords |
| `internal/pairing` | The QR code that adds a phone |
| `internal/words` | The 24-word recovery code |
| `internal/qr` | Reading and writing QR codes |
| `internal/platform` | Clipboard, tray, shortcut, screen capture, process hardening |
| `app.go`, `sync.go` | Everything the UI is allowed to call; background sync |
| `frontend` | React UI |
| `cmd/setup` | The installer and uninstaller |
| `mobile` | The same core for the Android app, bound with gomobile |
| `android` | The Android app (Kotlin, Jetpack Compose) |
| `e2e` | End-to-end tests; `android.mjs` describes the emulator it needs |
| `site` | Home page and privacy policy, which Google requires for sign-in |

Sync needs an OAuth client of type *Desktop app* from the [Google Cloud console](https://console.cloud.google.com/auth/clients), in a project with the Google Drive API enabled. Save its JSON as `google-client.json` in this folder, which Git ignores, and the build script puts it into the app. Without it, Latch builds without sync.

The Android app needs the Android SDK with an NDK, and Android Studio. The first build creates a signing key in `android/signing`, which Git ignores: **keep a backup of it**, because phones only accept updates signed with the same key. Sync on Android needs a second OAuth client, of type *Android*, in the same Google Cloud project, with the package name `io.github.x01vladimir10.latch` and the SHA-1 fingerprint of that key.

## License

[MIT](LICENSE). The software Latch builds on is listed in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
