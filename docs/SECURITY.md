# Security design

## Reporting a vulnerability

Please report it privately with [Report a vulnerability](https://github.com/01Vladimir10/latch/security/advisories/new), not in a public issue. Never include real setup keys, vault files or recovery codes.

## What it protects against

| Threat | Protection |
| --- | --- |
| Someone copies the vault or a backup | Argon2id and XChaCha20-Poly1305; strong password enforced |
| Someone modifies the vault | Every byte is authenticated; changes are rejected |
| Someone uses the computer while you are away | Locks when idle, with Windows, on sleep, and on user switch |
| Other programs reading the clipboard later | Codes are kept out of clipboard history and cloud sync, and cleared after 30 s |
| Screen sharing, recordings, screenshots, Recall | The window is excluded from capture |
| Non-administrator programs reading the app's memory | The process denies memory access, thread injection and handle duplication to other processes of the same user |
| Losing data in a crash or power cut | Atomic, flushed and verified writes, and one previous version |

## What it does not protect against

- **Malware that is already running as you, or as administrator.** It can log the master password as you type it. The process protections raise the bar but do not remove this risk. No desktop authenticator can.
- **Memory remnants.** Keys and secrets are overwritten on lock, but Go's garbage collector and the browser engine may leave copies (the typed password passes through both). Memory can also reach the page file or hibernation file. Use BitLocker.
- **The browser engine's own process.** While unlocked, codes on screen exist in WebView2 processes, which are not covered by the memory protections above. Setup keys only get there if you type them in or choose to reveal them. *Hide codes* keeps codes out as well.
- **Losing the second factor's independence.** If your passwords live on the same computer, someone who fully controls it has both. Consider a hardware key for your most important accounts, such as email.
- **Old copies.** After a password change, earlier backups still open with the old password.

Latch has not been audited by a third party.

## Cryptography

- **Key derivation:** Argon2id, 256 MiB, 3 passes, 4 lanes, 32-byte random salt. The OWASP minimum is 19 MiB with 2 passes.
- **Encryption:** XChaCha20-Poly1305 with random 24-byte nonces.
- **Key hierarchy:** the password-derived key wraps a random 256-bit vault key, which encrypts the content. Changing the password replaces both keys and overwrites the previous version.
- **Password rules:** at least 12 characters and a zxcvbn score of 3 or more; no composition rules (NIST SP 800-63B). Input is normalised to NFKC.
- **Codes:** RFC 4226 and RFC 6238, tested against the published vectors.

Primitives come from Go's standard library and `golang.org/x/crypto`. Nothing is home-made except the file layout.

## Vault file

`%APPDATA%\Latch\vault.latch`; backups use the same format with their own salt and key. Integers are little-endian.

| Offset | Size | Field |
| --- | --- | --- |
| 0 | 8 | `LATCHVLT` |
| 8 | 2 | Format version (1) |
| 10 | 1 | KDF (1 = Argon2id) |
| 11 | 4 | Argon2 passes |
| 15 | 4 | Argon2 memory, KiB |
| 19 | 1 | Argon2 lanes |
| 20 | 32 | Salt |
| 52 | 24 | Nonce for the wrapped key |
| 76 | 48 | Wrapped vault key (authenticates bytes 0–51) |
| 124 | 24 | Nonce for the content |
| 148 | n | Content (authenticates bytes 0–123) |
| end | 32 | SHA-256 of everything above |

The content is JSON padded to a multiple of 4 KiB, which hides the number of accounts. The checksum only distinguishes damage from a wrong password; integrity comes from Poly1305.

`preferences.json` next to it is not encrypted. It holds the theme, shortcut and window behaviour. Anything that affects security is stored in the vault, so other programs cannot quietly change it.

## Sync

Off unless you turn it on. Devices exchange files through storage that is not trusted: your Google Drive. There is no server that could decide who is right or limit password guesses, which shapes the design:

- **A random key.** The accounts are encrypted with a random 256-bit key that all devices share. It is stored inside the encrypted vault, shown only after entering the master password, and can be handed out as 24 words ([BIP-39](https://github.com/bitcoin/bips/blob/master/bip-0039.mediawiki) encoding, including its checksum). **Anyone with the 24 words and access to the storage can read all accounts.** Copying the words uses the same protected clipboard as codes. Saving them writes an unencrypted text file where the user chooses, so it belongs somewhere other than the same Google account.
- **The master password opens it on a new device.** For that, each device may also store the sync key encrypted with its own master password: Argon2id with 256 MiB, 3 passes and 4 lanes, then XChaCha20-Poly1305, like the vault. **Someone who gets into the Google account can take that file and try passwords without limit**, so the strength of the master password is what protects the accounts then. Weak ones are refused. After a password change the file is replaced, but Google may keep the previous version for a while.
- **One file per device.** A device only writes its own file, containing its complete state, and merges those of the others. Devices therefore cannot overwrite each other's changes.
- **Merging.** Every field (name, icon, tags, notes, favorite, trash) carries the time of its last change, from a hybrid logical clock that tolerates wrong system clocks; the latest change wins. HOTP counters only increase. Two devices that show HOTP codes for the same account while offline may show the same one.
- **Deleting.** Permanent deletion leaves a tombstone, so old files cannot bring an account back. If another device restored the account in the meantime, it is kept.
- **Not synced:** settings, which belong to a device. Backups do not contain the sync key.

What the storage provider can see is the number of devices, a random ID for each, when they save, and the file size in 4 KiB steps. It also sees which devices offer a master password. It can withhold updates or serve old files, which delays changes but cannot undo them on a device that already has them. It cannot read, alter or swap files unnoticed.

### Google

- **Signing in** happens in your own browser, with the authorization code flow, PKCE and a random state (RFC 8252). The answer comes back to a port on `127.0.0.1` that is open only while you sign in, and that ignores everything but the expected request.
- **Permission** is limited to `drive.appdata`: a hidden folder that belongs to Latch. Latch cannot see your other files, and you can delete the folder or withdraw access in your Google account at any time. Devices upload their data again when they next sync.
- **The refresh token** is stored inside the encrypted vault, never in sync files or backups. Someone who steals it can delete or withhold the encrypted files but not read them. Access tokens exist only in memory.
- **Turning sync off** forgets the token on that device only. Withdrawing it at Google would sign out all devices.
- The OAuth client secret ships inside the app. Google does not treat it as confidential for desktop apps, and neither does this design.
- **Lockout.** If the second factor of your Google account exists only in Latch, losing all devices means losing access to the synced copy too. Keep Google's backup codes on paper.

A lost device keeps the sync key and its copy of the accounts, protected by its own lock. Removing it means starting sync again with a new key.

| Offset | Size | Field |
| --- | --- | --- |
| 0 | 8 | `LATCHSYN` |
| 8 | 2 | Format version (1) |
| 10 | 16 | Device ID |
| 26 | 24 | Nonce |
| 50 | n | JSON padded to a multiple of 4 KiB, XChaCha20-Poly1305 (authenticates bytes 0–25) |

The file with the encrypted sync key:

| Offset | Size | Field |
| --- | --- | --- |
| 0 | 8 | `LATCHKEY` |
| 8 | 2 | Format version (1) |
| 10 | 16 | Device ID |
| 26 | 4 | Argon2 passes |
| 30 | 4 | Argon2 memory, KiB |
| 34 | 1 | Argon2 lanes |
| 35 | 32 | Salt |
| 67 | 24 | Nonce |
| 91 | 48 | Sync key, XChaCha20-Poly1305 (authenticates bytes 0–66) |

The file key and the file name prefix are derived from the sync key with HKDF-SHA256, using separate labels. A file is only accepted under the name that matches its device ID.

## Android

- **Opening the vault** takes a fingerprint, face (class 3) or the screen lock. The vault uses the same format as on the PC, but its password is a random 256-bit secret. That secret is encrypted with a key inside the phone's secure hardware (StrongBox where available), which the hardware only uses right after such a check. Removing the screen lock destroys the key; the accounts then have to come from sync.
- **The master password** is only used to add devices. The phone does not store it, only the file described above.
- **Google sign-in** is done by Google Play services. Latch asks for the same single permission and receives short-lived tokens, which it does not store.
- **Pairing by QR code** is an alternative to typing the master password. The code contains the sync key, so the PC asks for the master password first and hides it after three minutes.
- **Screenshots and the list of recent apps** do not show Latch, unless you allow it. Android's backups and device transfers leave the vault out. Copied codes are marked as sensitive. Latch cannot clear them later, because Android does not let apps in the background see the clipboard, but they expire by themselves.
- **Camera pictures** are decoded inside the app and never stored.
- **A rooted phone, or one with malware that has such rights,** is not protected against, as on the PC.

## Application (Windows)

- **Setup keys stay in the Go process.** Scanned codes are decoded there, and the UI only receives names. Copying a code does not pass through the UI either. Showing a key again requires the master password.
- **Strict content security policy.** Only bundled scripts, styles and fonts; no inline code; Trusted Types enforced.
- **Browser autofill is off at engine level.** WebView2 otherwise saves typed text to an unencrypted database, ignoring `autocomplete="off"`. The app refuses to start if this cannot be applied, and the end-to-end test checks the disk for leaks.
- **The page may use the camera and nothing else.** Wails grants all permissions by default.
- **No debugger access.** WebView2 accepts debugging switches from environment variables, the registry and the host's command line. Release builds block all of them.
- **Network.** The app only talks to Google (`accounts.google.com`, `oauth2.googleapis.com`, `www.googleapis.com`), only for sync, and only from the Go process; the UI has no network access. Without sync it makes no connections. The WebView2 runtime is a Microsoft component that Windows keeps up to date and may contact Microsoft on its own.
- **Repeated wrong passwords** are delayed by up to a minute. This only slows down guessing in the app; Argon2id is what protects a stolen file.

## Dependencies

Versions are pinned with checksums in `go.sum` and `pnpm-lock.yaml`. `scripts/test.ps1` checks them against the Go and npm vulnerability databases.
