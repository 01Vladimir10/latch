// Desktop test: global shortcut, keyboard focus and tray menu, with real key
// presses and clicks. Do not use the mouse or keyboard while it runs (about
// half a minute). An installed Latch may stay open; it is not touched.
//
//   pwsh scripts/test.ps1 -Desktop
import assert from 'node:assert/strict';
import { execFileSync, spawn } from 'node:child_process';
import fs from 'node:fs';
import { createRequire } from 'node:module';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const { chromium } = createRequire(path.join(root, 'frontend/'))('playwright-core');
const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'latch-desktop-'));
const env = { ...process.env, LATCH_TEST_DIR: dir };
const PW = 'violet anchor monsoon ledger';
const helper = ['-NoProfile', '-File', path.join(root, 'e2e/desktop.ps1')];
const win = (...args) => execFileSync('pwsh', [...helper, ...args.map(String)], { env, encoding: 'utf8' }).trim();
const step = async (name, fn) => {
  await fn();
  console.log(`ok  ${name}`);
};
const SHORTCUT = '17,16,123'; // Ctrl+Shift+F12; an installed Latch owns the default
const typed = () => fs.readFileSync(path.join(dir, 'typed.txt'), 'utf8');

const app = spawn(path.join(root, 'build/bin/Latch-test.exe'), ['--edge-webview-switches=--remote-debugging-port=9336'], { env, stdio: 'ignore' });
let browser, target;
try {
  for (let i = 0; !browser; i++) {
    try {
      browser = await chromium.connectOverCDP('http://127.0.0.1:9336');
    } catch (e) {
      if (i > 50) throw e;
      await new Promise((r) => setTimeout(r, 200));
    }
  }
  const page = browser.contexts()[0].pages()[0];
  page.setDefaultTimeout(8000);
  const go = (fn, ...args) => page.evaluate(([f, a]) => window.go.main.App[f](...a), [fn, args]);
  await page.getByLabel('Master password').fill(PW);
  await page.getByLabel('Repeat password').fill(PW);
  await page.getByRole('button', { name: 'Create vault', exact: true }).click();
  await page.getByText('Add your first account').waitFor();
  for (const [issuer, secret] of [['GitHub', 'JBSWY3DPEHPK3PXP'], ['Discord', 'KRSXG5CTMVRXEZLU']])
    await go('AddManual', { issuer, account: '', secret, type: 'totp', algorithm: 'SHA1', digits: 6, period: 30, counter: 0 });
  await go('SetPrefs', { ...(await go('GetPrefs')), hotkey: 'ctrl+shift+f12' });
  // Reload the UI, which did not take part in the changes above.
  await go('Lock');
  await page.getByLabel('Master password').fill(PW);
  await page.getByRole('button', { name: 'Unlock', exact: true }).click();
  await page.getByRole('listitem').first().waitFor();

  target = spawn('pwsh', [...helper, 'target'], { env, stdio: 'ignore' });
  for (let i = 0; !fs.existsSync(path.join(dir, 'typed.txt')); i++) {
    assert(i < 50, 'the target window did not open');
    await new Promise((r) => setTimeout(r, 200));
  }

  await step('the shortcut opens and hides Latch, every time', () => {
    win('focus');
    for (let i = 0; i < 3; i++) {
      assert.equal(win('keys', app.pid, SHORTCUT), 'visible=True front=True min=False', `opening, round ${i}`);
      assert.equal(win('keys', app.pid, SHORTCUT), 'visible=False front=False min=False', `hiding, round ${i}`);
      assert.match(win('front'), new RegExp(` ${target.pid} `), 'the previous program must get the keyboard back');
    }
  });

  await step('shortcut, search, Enter, paste', async () => {
    const { accounts } = await go('GetOverview');
    const { id } = accounts.find((a) => a.issuer === 'Discord');
    const discord = async () => (await go('GetCodes'))[id].code;
    const before = await discord();
    win('keys', app.pid, SHORTCUT);
    win('type', app.pid, '68 73 83 67 13'); // d i s c Enter
    await new Promise((r) => setTimeout(r, 1200)); // it hides by itself
    assert.match(win('state', app.pid), /^visible=False front=False/);
    win('type', target.pid, '17,86'); // Ctrl+V
    await new Promise((r) => setTimeout(r, 300));
    assert.match(typed(), /^\d{6}$/);
    assert([before, await discord()].includes(typed()), 'a wrong code was pasted');
  });

  await step('closing the window keeps Latch in the tray; a click reopens it', () => {
    win('click', app.pid, 'left');
    assert.match(win('close', app.pid), /^visible=False front=False/);
    assert.match(win('click', app.pid, 'left').split('\n').at(-1), /^visible=True front=True/);
  });

  const pick = (item) => {
    win('click', app.pid, 'right');
    assert.equal(win('menu', app.pid, item), `clicked ${item}`);
  };
  await step('tray menu: contents', () => {
    win('click', app.pid, 'right');
    assert.deepEqual(win('menu', app.pid).split(/\r?\n/), ['[Open Latch]', '[Lock vault]', '[]', '[Quit]']);
    win('focus'); // clicking elsewhere closes it
    assert.equal(win('menu', app.pid), 'no menu');
  });
  await step('tray menu: Open', () => {
    win('close', app.pid);
    pick('Open Latch');
    assert.match(win('state', app.pid), /^visible=True front=True/);
  });
  await step('tray menu: Lock vault', async () => {
    pick('Lock vault');
    await page.getByText('Latch is locked').waitFor();
    await assert.rejects(go('GetOverview'), /locked/);
  });
  await step('tray menu: Quit', async () => {
    const gone = new Promise((r) => app.once('exit', r));
    pick('Quit');
    const code = await Promise.race([gone, new Promise((r) => setTimeout(r, 5000, 'still running'))]);
    assert.equal(code, 0);
  });
  console.log('all good');
} catch (e) {
  console.error(e);
  process.exitCode = 1;
} finally {
  await browser?.close().catch(() => {});
  target?.kill();
  if (app.exitCode === null && app.signalCode === null) app.kill();
  await new Promise((r) => setTimeout(r, 1000));
  try {
    fs.rmSync(dir, { recursive: true, force: true, maxRetries: 10, retryDelay: 300 });
  } catch (e) {
    console.warn(`could not remove ${dir}: ${e.message}`);
  }
}
