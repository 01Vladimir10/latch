// End-to-end test of the Android app together with the desktop app.
//
//   pwsh scripts/build-android.ps1 -TestHooks; pwsh scripts/build.ps1 -TestHooks
//   node e2e/android.mjs
//
// Needs an emulator whose screen lock is the PIN 1234. LATCH_PHONE is its name
// in `adb devices`; Latch's data on it is erased.
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { control, Device, google, googleProcess, PW, root, shots, step } from './devices.mjs';

const APP = 'io.github.x01vladimir10.latch';
const PHONE_PW = 'crimson tundra velvet accordion';
const serial = process.env.LATCH_PHONE ?? 'emulator-5590';
if (!serial.startsWith('emulator-')) throw new Error('This test erases Latch on the phone, so it only runs on emulators');
const adb = path.join(process.env.ANDROID_HOME ?? path.join(process.env.LOCALAPPDATA, 'Android/Sdk'), 'platform-tools/adb.exe');
const run = (...args) => execFileSync(adb, ['-s', serial, ...args], { maxBuffer: 1 << 26, stdio: ['ignore', 'pipe', 'pipe'] });
const sh = (command) => run('shell', command).toString().trim();
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

const unescape = (s) => s.replace(/&(quot|apos|lt|gt|amp|#(\d+));/g, (_, n, d) => (d ? String.fromCodePoint(d) : { quot: '"', apos: "'", lt: '<', gt: '>', amp: '&' }[n]));
/** Everything on the screen: text, kind and centre. */
function screen() {
  const xml = run('exec-out', 'uiautomator', 'dump', '/dev/tty').toString();
  return [...xml.matchAll(/<node [^>]*>/g)].map(([node]) => {
    const get = (k) => unescape(node.match(new RegExp(` ${k}="([^"]*)"`))[1]);
    const [x1, y1, x2, y2] = get('bounds').match(/\d+/g).map(Number);
    return { text: get('text') || get('content-desc'), field: get('class').endsWith('EditText'), x: (x1 + x2) >> 1, y: (y1 + y2) >> 1 };
  });
}
const KEYPAD = /^Delete$/; // the PIN pad has no other text to go by
const matches = (n, what) => (what instanceof RegExp ? what.test(n.text) : n.text === what);
async function see(what, ms = 15_000) {
  for (const end = Date.now() + ms; ; await sleep(150)) {
    let all = [];
    try {
      all = screen();
    } catch {} // the screen was changing
    const node = all.find((n) => !n.field && matches(n, what));
    if (node) return node;
    if (Date.now() > end) throw new Error(`the phone does not show ${what}, but: ${all.map((n) => n.text).filter(Boolean).join(' | ')}`);
  }
}
async function tap(what) {
  const { x, y } = await see(what);
  sh(`input tap ${x} ${y}`);
  await sleep(350);
}
const type = async (label, text) => {
  await tap(label);
  sh(`input text '${text.replaceAll(' ', '%s')}'`);
};
const key = (name) => sh(`input keyevent KEYCODE_${name}`);
async function pin() {
  await see(KEYPAD);
  await sleep(500);
  sh('input text 1234');
  key('ENTER');
}
const shot = async (name) => {
  await sleep(400);
  if (shots) fs.writeFileSync(path.join(shots, `phone-${name}.png`), run('exec-out', 'screencap', '-p'));
};
const open = () => sh(`am start -W -n ${APP}/app.latch.MainActivity`);
/** Syncs from the list and comes back. */
async function syncPhone() {
  await tap('Settings');
  await tap('Sync now');
  await see(/Synced just now/);
  await tap('Back');
}

const pc = new Device('pc', 9343, google);
try {
  run('install', '-r', path.join(root, 'build/bin/Latch-test.apk'));
  const { port } = new URL(google);
  run('reverse', `tcp:${port}`, `tcp:${port}`);
  sh(`am force-stop ${APP}; pm clear ${APP}`);
  sh(`run-as ${APP} sh -c 'mkdir -p files && echo ${google} > files/test-google'`);
  run('logcat', '-c');
  sh('settings put global animator_duration_scale 0'); // the test tool waits for animations
  key('WAKEUP');
  sh('wm dismiss-keyguard');
  const launching = pc.launch();

  await step('the phone works without an account', async () => {
    open();
    await shot('1-welcome');
    await tap('Use only on this phone');
    await pin();
    await see('No accounts yet');
    await tap('Add account');
    await tap('Enter a setup key');
    await type('Service', 'GitHub');
    await type('Setup key', 'not a key!');
    key('ENTER');
    await see(/setup key|letters/i);
    for (let i = 0; i < 12; i++) key('DEL');
    sh('input text KRSXG5CTMVRXEZLU');
    key('ENTER');
    await see('GitHub');
    await shot('2-alone');
    assert.equal((await control('')).length, 0);
  });

  await step('turning on sync asks for a new master password', async () => {
    await tap(/Turn on sync$/);
    await tap('Continue with Google');
    await see('Choose a master password');
    await type('Master password', 'password1234');
    await see(/Too easy to guess/);
    for (let i = 0; i < 12; i++) key('DEL');
    sh(`input text '${PHONE_PW.replaceAll(' ', '%s')}'`);
    await see(/Good password|Excellent password/);
    key('TAB');
    key('TAB');
    sh(`input text '${PHONE_PW.replaceAll(' ', '%s')}'`);
    await shot('3-new-password');
    key('ENTER');
    await see(/Synced just now/);
    await shot('4-settings');
    await tap('Back');
    assert.equal((await control('')).length, 2);
  });

  await step('the PC joins with that master password', async () => {
    await launching;
    await pc.create();
    await pc.add('Discord', 'JBSWY3DPEHPK3PXP');
    await pc.openSync();
    await pc.button('Connect Google Drive…').click();
    await pc.page.getByLabel('Master password').fill(PHONE_PW);
    await pc.button('Get my accounts').click();
    await pc.page.getByText('This computer', { exact: true }).waitFor();
    await pc.closeSettings();
    await pc.row('GitHub').waitFor();
  });

  await step('both show the same codes', async () => {
    await syncPhone();
    await see('Discord');
    await shot('5-list');
    for (let i = 0; ; i++) {
      const theirs = Object.values(await pc.go('GetCodes')).map((c) => c.code).sort();
      const ours = screen().map((n) => n.text.replaceAll(' ', '')).filter((t) => /^\d{6}$/.test(t)).sort();
      if (JSON.stringify(theirs) === JSON.stringify(ours)) break;
      assert(i < 3, `${ours} instead of ${theirs}`); // the codes may just have changed
      await sleep(1500);
    }
    await tap('GitHub');
    await see('GitHub code copied');
  });

  await step('edits travel both ways', async () => {
    await tap('Details of GitHub');
    await type(/^Recovery codes, hints/, 'typed on the phone');
    await sleep(1200);
    await shot('6-details');
    key('BACK'); // the keyboard
    await tap('Back');
    await syncPhone();
    await pc.go('SyncNow');
    const { accounts } = await pc.go('GetOverview');
    const gh = accounts.find((a) => a.issuer === 'GitHub');
    assert.equal(await pc.go('GetNotes', gh.id), 'typed on the phone');
    await pc.go('SetFavorite', accounts.find((a) => a.issuer === 'Discord').id, true);
    await pc.go('SyncNow');
    await syncPhone();
    await see('Favorites');
  });

  // Needs an emulator started with -camera-back imagefile:<LATCH_CAMERA>.
  const camera = process.env.LATCH_CAMERA;
  const holdUp = async (query, body) => fs.writeFileSync(camera, Buffer.from(await (await fetch(`${google}/camera?${query}`, { method: 'POST', body })).arrayBuffer()));
  if (camera)
    await step('scan a QR code', async () => {
      await holdUp(new URLSearchParams({ text: 'otpauth://totp/Reddit:me?secret=GEZDGNBVGY3TQOJQ&issuer=Reddit' }));
      await tap('Add account');
      await tap('Scan a QR code');
      await tap(/while using the app/i);
      await see('Reddit added');
      await shot('6b-scanned');
      await see('Reddit');
    });
  else console.log('--  scan a QR code: skipped, LATCH_CAMERA is not set');

  await step('locks with the screen and after a restart', async () => {
    key('SLEEP');
    await sleep(1000);
    key('WAKEUP');
    sh('wm dismiss-keyguard');
    await pin(); // Android's
    await sleep(1500);
    await pin(); // Latch's
    await see('Discord');
    sh(`am force-stop ${APP}`);
    open();
    await see(KEYPAD);
    key('BACK');
    await see('Latch is locked');
    await shot('7-locked');
    await tap('Unlock');
    await pin();
    await see('Discord');
  });

  await step('no internet is no problem', async () => {
    await control('break');
    await tap('Settings');
    await tap('Sync now');
    await see(/Latch will try again by itself/);
    await tap('Back');
    await see('Discord');
    assert(!screen().some((n) => n.text.startsWith('Sync')));
    await control('fix');
  });

  await step('nothing readable on the phone', async () => {
    const files = sh(`run-as ${APP} find . -type f`).split('\n').map((f) => f.trim());
    assert(files.some((f) => f.endsWith('vault.latch')));
    for (const f of files) {
      const data = run('exec-out', 'run-as', APP, 'cat', f);
      for (const word of ['KRSXG5CTMVRXEZLU', 'typed on the phone', 'crimson', 'someone@example.com', 'Discord'])
        for (const encoding of ['latin1', 'utf16le']) if (!f.includes('/code_cache/') && !f.endsWith('.apk')) assert(!data.includes(Buffer.from(word, encoding)), `${f} contains ${word}`);
    }
  });

  await step('a new phone needs Google and the master password, nothing else', async () => {
    // The PC offers its own master password when it is next unlocked.
    await pc.page.keyboard.press('Control+l');
    await pc.page.getByLabel('Master password').fill(PW);
    await pc.button('Unlock').click();
    await pc.row('GitHub').waitFor();
    for (let i = 0; (await control('')).filter((f) => f.Name.endsWith('.latchkey')).length < 2; i++) {
      assert(i < 50, 'the PC did not offer its master password');
      await sleep(300);
    }
    await tap('Settings');
    await tap('Remove from this phone…');
    await tap('Remove');
    await tap('Continue with Google');
    await see('Welcome back');
    await type('Master password', 'wrong');
    key('ENTER');
    await see('That is not your master password', 40_000);
    await shot('8-master-password');
    for (let i = 0; i < 5; i++) key('DEL');
    sh(`input text '${PW.replaceAll(' ', '%s')}'`);
    key('ENTER');
    await see(KEYPAD, 40_000);
    await pin();
    await see('GitHub');
    await see('Discord');
    await shot('9-back');
  });

  if (camera)
    await step('or a QR code from the PC', async () => {
      await tap('Settings');
      await tap('Remove from this phone…');
      await tap('Remove');
      await tap('Continue with Google');
      await tap('Open them another way');
      await pc.openSync();
      await pc.button('Add…').click();
      await pc.page.getByLabel('Master password').fill(PW);
      await pc.button('Show QR code').click();
      const code = await pc.page.getByAltText('QR code that connects a phone').getAttribute('src');
      await holdUp('', Buffer.from(code.split(',')[1], 'base64'));
      await tap('Scan a QR code');
      await pin();
      await see('Reddit');
      await pc.page.getByText('Your phone is connected').waitFor();
      await pc.button('Done').click();
      await pc.closeSettings();
    });

  await step('dark mode', async () => {
    sh('cmd uimode night yes');
    await see('Discord');
    await shot('10-dark');
    await tap('Details of GitHub');
    await shot('11-dark-details');
    await tap('Back');
    sh('cmd uimode night no');
  });

  assert.equal(run('logcat', '-d', '-b', 'crash').toString().includes(APP), false, 'the app crashed');
  assert.deepEqual(pc.problems, [], 'console errors');
  console.log('all good');
} catch (e) {
  await shot('failure').catch(() => {});
  console.error(e, '\nconsole:', pc.problems, run('logcat', '-d', '-b', 'crash').toString().slice(-3000));
  process.exitCode = 1;
} finally {
  sh('cmd uimode night no');
  await pc.quit().catch(() => {});
  googleProcess.kill();
}
