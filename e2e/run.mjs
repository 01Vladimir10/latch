// End-to-end test: drives the real executable through its WebView.
//
//   pwsh scripts/test.ps1 -E2E
//
// Needs a build with `-tags latchtest`. Uses a throwaway data folder. It opens
// a window for about a minute and overwrites the clipboard.
import assert from 'node:assert/strict';
import { execFileSync, spawn } from 'node:child_process';
import { createHmac } from 'node:crypto';
import fs from 'node:fs';
import { createRequire } from 'node:module';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const { chromium } = createRequire(path.join(root, 'frontend/'))('playwright-core');
const exe = path.join(root, 'build/bin/Latch-test.exe');
const shots = process.env.LATCH_SHOTS;
const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'latch-e2e-'));
const port = 9333;
const camera = path.join(dir, 'camera.mjpeg');
const PW = 'violet anchor monsoon ledger';
const PW2 = 'copper lantern orbit thistle';
const SECRET = 'JBSWY3DPEHPK3PXP';

const problems = [];
let app, browser, page;

async function launch() {
  // Release builds refuse to start with this switch.
  const switches = `--remote-debugging-port=${port} --use-fake-device-for-media-stream --use-file-for-fake-video-capture=${camera}`;
  app = spawn(exe, [`--edge-webview-switches=${switches}`], {
    env: { ...process.env, LATCH_TEST_DIR: dir },
    stdio: 'inherit',
  });
  for (let i = 0; ; i++) {
    try {
      browser = await chromium.connectOverCDP(`http://127.0.0.1:${port}`);
      break;
    } catch (e) {
      if (i > 50) throw e;
      await new Promise((r) => setTimeout(r, 200));
    }
  }
  page = browser.contexts()[0].pages()[0];
  page.setDefaultTimeout(8000);
  page.on('console', (m) => m.type() === 'error' && problems.push(m.text()));
  page.on('pageerror', (e) => problems.push(String(e)));
  await page.waitForSelector('#root > *');
}

async function quit() {
  if (app.exitCode !== null || app.signalCode !== null) return;
  const gone = new Promise((r) => app.once('exit', r));
  await browser.close().catch(() => {});
  app.kill();
  await gone;
  await new Promise((r) => setTimeout(r, 800)); // let the WebView processes go
}

const shot = async (name) => {
  if (!shots) return;
  await page.waitForTimeout(250);
  await page.screenshot({ path: path.join(shots, `${name}.png`) });
};
const step = async (name, fn) => {
  const t = Date.now();
  await fn();
  console.log(`ok  ${name} (${Date.now() - t} ms)`);
};
const go = (fn, ...args) => page.evaluate(([f, a]) => window.go.main.App[f](...a), [fn, args]);
const rejects = async (fn, ...args) => {
  const text = await page.evaluate(
    ([f, a]) => window.go.main.App[f](...a).then(() => null, (e) => e.message),
    [fn, args],
  );
  if (text === null) return null;
  const [code, message] = text.split('|');
  return { code, message };
};
const clipboard = () =>
  execFileSync('powershell', ['-NoProfile', '-Command', 'Get-Clipboard -Raw'], { encoding: 'utf8' }).trim();
// Windows denies all clipboard access while the session is locked.
const clipboardWorks = (() => {
  const probe = `Add-Type 'using System;using System.Runtime.InteropServices;public class C{[DllImport("user32.dll")]public static extern bool OpenClipboard(IntPtr h);[DllImport("user32.dll")]public static extern bool CloseClipboard();}'; [C]::OpenClipboard(0); [void][C]::CloseClipboard()`;
  return execFileSync('pwsh', ['-NoProfile', '-Command', probe], { encoding: 'utf8' }).includes('True');
})();
const skipped = [];
const clipboardStep = (name, fn) =>
  clipboardWorks ? step(name, fn) : (skipped.push(name), console.log(`SKIPPED  ${name} (clipboard unavailable: is Windows locked?)`));
const button = (name, scope = page) => scope.getByRole('button', { name, exact: true });

// An independent TOTP implementation to check the app against.
function totp(secretB32, { digits = 6, period = 30, alg = 'sha1', t = Date.now() } = {}) {
  let bits = '';
  for (const c of secretB32) bits += 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'.indexOf(c).toString(2).padStart(5, '0');
  const key = Buffer.from(bits.match(/.{8}/g).map((b) => parseInt(b, 2)));
  const msg = Buffer.alloc(8);
  msg.writeBigUInt64BE(BigInt(Math.floor(t / 1000 / period)));
  const h = createHmac(alg, key).update(msg).digest();
  const o = h[h.length - 1] & 15;
  return String((h.readUInt32BE(o) & 0x7fffffff) % 10 ** digits).padStart(digits, '0');
}
const codeOf = async (name) =>
  (await page.getByRole('listitem').filter({ hasText: name }).locator('.code').innerText()).replace(/\s/g, '');

async function unlock(password = PW) {
  await page.getByLabel('Master password').fill(password);
  await button('Unlock').click();
  await page.getByRole('heading', { level: 1, name: 'All accounts' }).waitFor();
}

try {
  await launch();

  await step('setup rejects weak passwords', async () => {
    await shot('01-setup');
    await page.getByLabel('Master password').fill('password1234');
    await page.getByLabel('Repeat password').fill('password1234');
    await page.getByText('Too easy to guess').waitFor();
    assert(await button('Create vault').isDisabled());
    assert.match((await rejects('CreateVault', 'password1234')).message, /stronger/);
    await page.getByLabel('Master password').fill(PW);
    await page.getByLabel('Repeat password').fill(`${PW}x`);
    await page.getByText('don’t match').waitFor();
    assert(await button('Create vault').isDisabled());
  });

  await step('create vault', async () => {
    await page.getByLabel('Repeat password').fill(PW);
    await button('Create vault').click();
    await page.getByText('Add your first account').waitFor();
    await shot('02-empty');
  });

  await step('add by setup key', async () => {
    await button('New account').click();
    await shot('03-add');
    await page.getByRole('button', { name: /Enter setup key/ }).click();
    await page.getByLabel('Service', { exact: true }).fill('GitHub');
    await page.getByLabel('Account', { exact: true }).fill('octocat@example.com');
    await page.getByRole('textbox', { name: 'Setup key' }).fill('not a key 1');
    await button('Add account').click();
    await page.getByText('can only contain letters').waitFor();
    await page.getByRole('textbox', { name: 'Setup key' }).fill('jbsw y3dp ehpk 3pxp');
    await shot('04-manual');
    await button('Add account').click();
    await page.getByLabel('Details for GitHub').waitFor();
    assert.equal(await codeOf('GitHub'), totp(SECRET));
  });

  await step('edit details, tags, icon and notes', async () => {
    const peek = page.getByLabel('Details for GitHub');
    await peek.getByLabel('Add tag').fill('Work');
    await page.keyboard.press('Enter');
    await peek.getByLabel('Add tag').fill('Dev');
    await page.keyboard.press('Enter');
    await peek.getByLabel('Notes').fill('recovery: 1111-2222');
    await shot('05-peek');
    await button('Close details').click();
    await page.getByRole('listitem').getByText('Work').waitFor();
    await page.getByRole('listitem').getByText('Dev').waitFor();
    // Every name must map to a colour.
    assert.equal(await page.locator('[class*="undefined"]').count(), 0);
  });

  await step('duplicate keys are refused', async () => {
    const err = await rejects('AddManual', {
      issuer: 'Again', account: '', secret: SECRET, type: 'totp', algorithm: 'SHA1', digits: 6, period: 30, counter: 0,
    });
    assert.match(err.message, /already have/);
  });

  await step('add by pasting links', async () => {
    const links = [
      'otpauth://totp/Google:ana%40gmail.com?secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ&issuer=Google',
      'otpauth://totp/Contoso%20VPN:ana?secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQGEZA&issuer=Contoso%20VPN&algorithm=SHA256&digits=8&period=60',
      'otpauth://totp/Discord:ana%231?secret=KRSXG5CTMVRXEZLU&issuer=Discord',
      'otpauth://hotp/Old%20Bank:12345?secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ&issuer=Old%20Bank&counter=0',
      `otpauth://totp/GitHub:octocat?secret=${SECRET}&issuer=GitHub`,
      'otpauth-migration://offline?data=CjEKCkhlbGxvId6tvu8SGEV4YW1wbGU6YWxpY2VAZ29vZ2xlLmNvbRoHRXhhbXBsZTAC',
    ].join('\n');
    await page.keyboard.press('Control+n');
    await page.evaluate((text) => {
      const data = new DataTransfer();
      data.setData('text/plain', text);
      window.dispatchEvent(new ClipboardEvent('paste', { clipboardData: data, cancelable: true }));
    }, links);
    await page.getByText('Contoso VPN').waitFor();
    await shot('06-review');
    assert.equal(await page.getByText('Already added').count(), 2); // same key as GitHub
    await button('Add 4 accounts').click();
    await page.getByRole('listitem').filter({ hasText: 'Discord' }).waitFor();
    assert.equal(await page.getByRole('listitem').count(), 5);
  });

  await step('codes match an independent implementation', async () => {
    const left = 30_000 - (Date.now() % 30_000);
    if (left < 2500) await page.waitForTimeout(left + 1200);
    assert.equal(await page.locator('[class*="undefined"]').count(), 0);
    assert.equal(await codeOf('GitHub'), totp(SECRET));
    assert.equal(await codeOf('Google'), totp('GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ'));
    assert.equal(
      await codeOf('Contoso'),
      totp('GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQGEZA', { digits: 8, period: 60, alg: 'sha256' }),
    );
    assert.equal(await codeOf('Old Bank'), '755224'); // RFC 4226, counter 0
    await page.getByRole('listitem').filter({ hasText: 'Old Bank' }).getByRole('button', { name: 'Next code' }).click();
    await page.getByText('287 082').waitFor(); // counter 1
    await shot('07-list');
  });

  await step('keyboard search', async () => {
    await page.keyboard.press('Control+k');
    await page.keyboard.type('disc');
    assert.equal(await page.getByRole('listitem').count(), 1);
  });

  await clipboardStep('Enter copies the selected code', async () => {
    await page.keyboard.press('Enter');
    await page.getByText('Discord code copied').waitFor();
    const got = clipboard();
    assert([totp('KRSXG5CTMVRXEZLU'), totp('KRSXG5CTMVRXEZLU', { t: Date.now() - 4000 })].includes(got), got);
  });

  await step('Escape clears the search', async () => {
    await page.keyboard.press('Escape');
    assert.equal(await page.getByRole('listitem').count(), 5);
  });

  await clipboardStep('clipboard clears itself', async () => {
    const s = await go('GetSettings');
    await go('SetSettings', { ...s, clipboardClearSeconds: 1 });
    await page.getByRole('button', { name: /Copy code for Google/ }).click();
    await page.getByText('Google code copied').waitFor();
    await page.waitForTimeout(1800);
    assert.equal(clipboard(), '');
    await go('SetSettings', s);
  });

  await step('favorites, tags, gallery and sorting', async () => {
    const google = page.getByRole('listitem').filter({ hasText: 'Google' });
    await google.hover();
    await google.getByRole('button', { name: 'Add to favorites' }).click();
    await page.waitForFunction(() => document.querySelector('[role=listitem] strong')?.textContent === 'Google');
    await page.getByRole('navigation', { name: 'Main' }).getByRole('button', { name: /Favorites/ }).click();
    assert.equal(await page.getByRole('listitem').count(), 1);
    await page.getByRole('navigation', { name: 'Tags' }).getByRole('button', { name: /Work/ }).click();
    assert.equal(await page.getByRole('listitem').count(), 1);
    await page.getByRole('button', { name: /All accounts/ }).click();
    await button('Gallery').click();
    await shot('08-gallery');
    await button('List').click();
  });

  await step('trash and restore', async () => {
    const row = page.getByRole('listitem').filter({ hasText: 'Discord' });
    await row.hover();
    await row.getByRole('button', { name: 'Open details' }).click();
    await button('Move to trash').click();
    await page.getByText('Discord moved to trash').waitFor();
    assert.equal(await page.getByRole('listitem').count(), 4);
    await button('Undo').click();
    await row.waitFor();
    assert.match((await rejects('DeleteAccount', (await go('GetOverview')).accounts[0].id)).message, /trash first/);
  });

  await step('setup key needs the password; its QR code scans back', async () => {
    const id = (await go('GetOverview')).accounts.find((a) => a.issuer === 'GitHub').id;
    const denied = await rejects('RevealSecret', id, 'wrong password here');
    assert.equal(denied.code, 'wrong-password');
    const row = page.getByRole('listitem').filter({ hasText: 'GitHub' });
    await row.hover();
    await row.getByRole('button', { name: 'Open details' }).click();
    await page.getByRole('button', { name: /Show key and QR code/ }).click();
    await page.getByRole('dialog').getByLabel('Master password').fill(PW);
    await button('Show setup key').click();
    await page.getByText('JBSW Y3DP EHPK 3PXP').waitFor();
    await shot('09-secret');
    const src = await page.getByAltText('QR code with the setup key').getAttribute('src');
    const r = await go('ScanImage', src.split(',')[1]);
    assert.equal(r.accounts[0].issuer, 'GitHub');
    assert.equal(r.accounts[0].duplicate, true);
    assert(!JSON.stringify(r).includes(SECRET), 'scan results must not contain secrets');
    await go('DiscardScanned');
    // Film the code for the camera test further down.
    const jpeg = await page.evaluate(async () => {
      const img = document.querySelector('.secret img');
      const c = Object.assign(document.createElement('canvas'), { width: 640, height: 480 });
      const g = c.getContext('2d');
      g.fillStyle = '#556';
      g.fillRect(0, 0, 640, 480);
      g.translate(320, 240);
      g.rotate(0.06);
      g.drawImage(img, -190, -190, 380, 380);
      return c.toDataURL('image/jpeg', 0.85).split(',')[1];
    });
    fs.writeFileSync(camera, Buffer.concat(Array(10).fill(Buffer.from(jpeg, 'base64'))));
    await page.getByRole('dialog').getByRole('button', { name: 'Close' }).click();
    await button('Close details').click();
  });

  await step('hidden codes never reach the UI', async () => {
    const s = await go('GetSettings');
    await page.keyboard.press('Control+,');
    await shot('10-settings');
    await page.getByRole('tab', { name: 'Security' }).click();
    await shot('11-security');
    await page.getByRole('switch', { name: 'Hide codes' }).click();
    await page.getByRole('dialog').getByRole('button', { name: 'Close' }).click();
    await page.waitForFunction(() => document.querySelectorAll('.code:not(.code-hidden)').length === 0);
    assert.deepEqual(await go('GetCodes'), {});
    await page.getByRole('listitem').filter({ hasText: 'Google' }).getByRole('button', { name: 'Show code' }).click();
    await page.waitForFunction(() => document.querySelectorAll('.code:not(.code-hidden)').length === 1);
    await go('SetSettings', s);
  });

  await step('dark theme', async () => {
    await page.keyboard.press('Control+,');
    await page.getByLabel('Appearance').selectOption('dark');
    await page.waitForFunction(() => getComputedStyle(document.body).backgroundColor === 'rgb(25, 25, 25)');
    await page.getByRole('dialog').getByRole('button', { name: 'Close' }).click();
    await shot('12-dark');
    await page.keyboard.press('Control+n');
    await shot('13-dark-add');
    await page.keyboard.press('Escape');
    await page.setViewportSize({ width: 600, height: 560 }).catch(() => {});
    await shot('14-narrow');
  });

  await step('locking clears the UI and closes the API', async () => {
    await page.keyboard.press('Control+l');
    await page.getByText('Latch is locked').waitFor();
    await shot('15-locked');
    const html = await page.content();
    for (const s of ['GitHub', 'octocat', 'Google', 'Contoso']) assert(!html.includes(s), `${s} is still in the page`);
    const calls = [
      ['GetOverview'], ['GetCodes'], ['GetSettings'], ['CopyCode', 'x'], ['ScanScreen'], ['ScanText', 'x'],
      ['RevealSecret', 'x', PW], ['GetNotes', 'x'], ['RevealCode', 'x'], ['ExportBackup', PW],
    ];
    for (const c of calls) assert.equal((await rejects(...c))?.code, 'locked', c[0]);
  });

  await step('wrong passwords are refused and slowed down', async () => {
    await page.getByLabel('Master password').fill('definitely not it');
    await button('Unlock').click();
    await page.getByText('Incorrect password').waitFor();
    for (let i = 0; i < 4; i++) await rejects('Unlock', 'nope');
    assert.match((await rejects('Unlock', PW)).message, /too many attempts/i);
    await page.waitForTimeout(2200);
    await unlock();
  });

  await step('change password', async () => {
    await page.evaluate(([a, b]) => window.go.main.App.ChangePassword(a, b), [PW, PW2]);
    await quit();
  });

  await step('data survives a restart under the new password only', async () => {
    await launch();
    assert.equal((await rejects('Unlock', PW)).code, 'wrong-password');
    await unlock(PW2);
    const o = await go('GetOverview');
    assert.equal(o.accounts.length, 5);
    const gh = o.accounts.find((a) => a.issuer === 'GitHub');
    assert.deepEqual(gh.tags, ['Work', 'Dev']);
    assert.equal(await go('GetNotes', gh.id), 'recovery: 1111-2222');
    assert.equal(await codeOf('Old Bank'), '287082'); // the counter persisted
  });

  await step('backup, lose an account, import it back', async () => {
    await page.getByRole('button', { name: /Back up your codes/ }).click();
    await page.getByRole('button', { name: /Back up…/ }).click();
    const dialog = page.getByRole('dialog');
    await dialog.getByLabel('Master password').fill('wrong password here');
    await dialog.getByRole('button', { name: /Choose where to save/ }).click();
    await dialog.getByText('Incorrect password').waitFor();
    await dialog.getByLabel('Master password').fill(PW2);
    await dialog.getByRole('button', { name: /Choose where to save/ }).click();
    await page.getByText('Backup saved').waitFor();
    await shot('16-backup');
    assert.equal((await go('GetOverview')).needsBackup, false);
    const id = (await go('GetOverview')).accounts.find((a) => a.issuer === 'GitHub').id;
    await go('TrashAccount', id);
    await go('DeleteAccount', id);
    await dialog.getByRole('button', { name: /Import…/ }).click();
    await dialog.getByLabel('Master password').fill(PW2);
    await dialog.getByRole('button', { name: 'Import', exact: true }).click();
    await page.getByText('1 account added, 4 already here').waitFor();
    await dialog.getByRole('button', { name: 'Close' }).click();
    assert.equal(await codeOf('GitHub'), totp(SECRET));
  });

  await step('scan a QR code with the camera', async () => {
    const id = (await go('GetOverview')).accounts.find((a) => a.issuer === 'GitHub').id;
    await go('TrashAccount', id);
    await go('DeleteAccount', id);
    await page.keyboard.press('Control+n');
    await page.getByRole('button', { name: /Scan with camera/ }).click();
    await page.getByRole('heading', { name: 'Add accounts' }).waitFor();
    await button('Add account').click();
    await page.getByLabel('Details for GitHub').waitFor();
    assert.equal(await codeOf('GitHub'), totp(SECRET));
    await button('Close details').click();
  });

  await step('the page may use the camera and nothing else', async () => {
    const denied = await page.evaluate(async () => {
      const ask = (p) => p.then(() => 'granted', (e) => e.name);
      return [
        await ask(navigator.mediaDevices.getUserMedia({ audio: true })),
        await ask(navigator.clipboard.readText()),
        await ask(fetch('https://example.com', { mode: 'no-cors' })),
      ];
    });
    assert.deepEqual(denied, ['NotAllowedError', 'NotAllowedError', 'TypeError']);
    problems.length = 0; // the blocked request is reported on the console
  });

  await step('browser autofill is off at the engine level', async () => {
    // A form that explicitly invites the browser to remember it.
    await page.evaluate(() => {
      const f = document.createElement('form');
      f.id = 'bait';
      f.onsubmit = (e) => (e.preventDefault(), f.remove());
      for (const name of ['email', 'username', 'nickname']) {
        const i = document.createElement('input');
        i.name = i.autocomplete = name;
        f.append(i);
      }
      f.append(Object.assign(document.createElement('button'), { textContent: 'bait' }));
      document.body.prepend(f);
    });
    for (const i of await page.locator('#bait input').all()) await i.pressSequentially('autofill-bait');
    await page.locator('#bait button').click();
    await page.waitForTimeout(500);
  });

  await step('nothing readable on disk', async () => {
    await quit(); // flushes the browser's databases and releases its files
    const needles = ['octocat', 'Contoso', 'recovery: 1111', SECRET, PW, PW2, 'ana@gmail', 'autofill-bait'];
    const encodings = needles.flatMap((n) => [Buffer.from(n), Buffer.from(n, 'utf16le')]);
    let files = 0;
    for (const f of fs.readdirSync(dir, { recursive: true, withFileTypes: true })) {
      if (!f.isFile()) continue;
      const p = path.join(f.parentPath, f.name);
      const b = fs.readFileSync(p);
      files++;
      for (const n of encodings) assert(!b.includes(n), `${p} contains ${n}`);
    }
    assert(files > 5);
  });

  assert.deepEqual(problems, [], 'console errors');
  console.log(skipped.length ? `passed, but ${skipped.length} steps were SKIPPED` : 'all good');
} catch (e) {
  if (shots && page) await page.screenshot({ path: path.join(shots, 'failure.png') }).catch(() => {});
  console.error(e, '\nconsole:', problems);
  process.exitCode = 1;
} finally {
  await quit().catch(() => {});
  try {
    fs.rmSync(dir, { recursive: true, force: true, maxRetries: 10, retryDelay: 300 });
  } catch (e) {
    console.warn(`could not remove ${dir}: ${e.message}`);
  }
}
