// End-to-end test of sync: two real copies of the app and a fake Google.
//
//   pwsh scripts/test.ps1 -E2E
//
// Needs a build with `-tags latchtest`. Opens two windows for about a minute.
import assert from 'node:assert/strict';
import { execFileSync, spawn } from 'node:child_process';
import fs from 'node:fs';
import { createRequire } from 'node:module';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const { chromium } = createRequire(path.join(root, 'frontend/'))('playwright-core');
const shots = process.env.LATCH_SHOTS;
const temp = fs.mkdtempSync(path.join(os.tmpdir(), 'latch-sync-'));
const PW = 'violet anchor monsoon ledger';

class Device {
  problems = [];
  constructor(name, port, google) {
    Object.assign(this, { name, port, google, dir: path.join(temp, name) });
    fs.mkdirSync(this.dir);
  }
  async launch() {
    this.app = spawn(path.join(root, 'build/bin/Latch-test.exe'), [`--edge-webview-switches=--remote-debugging-port=${this.port}`], {
      env: { ...process.env, LATCH_TEST_DIR: this.dir, LATCH_TEST_GOOGLE: this.google },
      stdio: 'ignore',
    });
    for (let i = 0; ; i++) {
      try {
        this.browser = await chromium.connectOverCDP(`http://127.0.0.1:${this.port}`);
        break;
      } catch (e) {
        if (i > 50) throw e;
        await new Promise((r) => setTimeout(r, 200));
      }
    }
    this.page = this.browser.contexts()[0].pages()[0];
    this.page.setDefaultTimeout(10_000);
    this.page.on('console', (m) => m.type() === 'error' && this.problems.push(m.text()));
    this.page.on('pageerror', (e) => this.problems.push(String(e)));
    await this.page.waitForSelector('#root > *');
  }
  async quit() {
    const { app } = this;
    if (!app || app.exitCode !== null || app.signalCode !== null) return;
    const gone = new Promise((r) => app.once('exit', r));
    await this.browser?.close().catch(() => {});
    app.kill();
    await gone;
    await new Promise((r) => setTimeout(r, 1000)); // let the WebView processes go
  }
  go(fn, ...args) {
    return this.page.evaluate(([f, a]) => window.go.main.App[f](...a), [fn, args]);
  }
  async refused(fn, ...args) {
    return this.page.evaluate(([f, a]) => window.go.main.App[f](...a).then(() => null, (e) => e.message), [fn, args]);
  }
  button(name) {
    return this.page.getByRole('button', { name, exact: true });
  }
  row(name) {
    return this.page.getByRole('listitem').filter({ hasText: name });
  }
  async create() {
    await this.page.getByLabel('Master password').fill(PW);
    await this.page.getByLabel('Repeat password').fill(PW);
    await this.button('Create vault').click();
    await this.page.getByText('Add your first account').waitFor();
  }
  async add(service, key) {
    await this.page.keyboard.press('Control+n');
    await this.page.getByRole('button', { name: /Enter setup key/ }).click();
    await this.page.getByLabel('Service', { exact: true }).fill(service);
    await this.page.getByRole('textbox', { name: 'Setup key' }).fill(key);
    await this.button('Add account').click();
    await this.page.getByLabel(`Details for ${service}`).waitFor();
    await this.button('Close details').click();
  }
  async openSync() {
    await this.page.keyboard.press('Control+,');
    await this.page.getByRole('tab', { name: 'Sync' }).click();
  }
  async closeSettings() {
    await this.page.getByRole('dialog').getByRole('button', { name: 'Close' }).click();
  }
  async shot(name) {
    if (!shots) return;
    await this.page.waitForTimeout(250);
    await this.page.screenshot({ path: path.join(shots, `${name}.png`) });
  }
}

const step = async (name, fn) => {
  const t = Date.now();
  await fn();
  console.log(`ok  ${name} (${Date.now() - t} ms)`);
};

const googleExe = path.join(temp, 'google.exe');
execFileSync('go', ['build', '-o', googleExe, './e2e/google'], { cwd: root, stdio: 'inherit' });
const googleProcess = spawn(googleExe, { stdio: ['ignore', 'pipe', 'inherit'] });
const google = await new Promise((r) => googleProcess.stdout.once('data', (b) => r(String(b).trim())));
const control = async (what) => (await fetch(`${google}/control?do=${what}`)).json();

const pc = new Device('pc', 9341, google);
const laptop = new Device('laptop', 9342, google);
let words;
try {
  await Promise.all([pc.launch(), laptop.launch()]);
  await step('two devices with different accounts', async () => {
    await pc.create();
    await laptop.create();
    await pc.add('GitHub', 'JBSWY3DPEHPK3PXP');
    await laptop.add('Discord', 'KRSXG5CTMVRXEZLU');
  });

  await step('the user says no to Google', async () => {
    await control('deny');
    await pc.openSync();
    await pc.shot('20-sync-off');
    await pc.button('Connect Google Drive…').click();
    await pc.button('Connect Google Drive…').waitFor();
    assert.equal(await pc.page.getByRole('alert').count(), 0);
    assert.equal((await pc.go('GetSync')).on, false);
    await control('fix');
  });

  await step('turn on sync and get 24 words', async () => {
    assert.match(await pc.refused('StartSync', PW), /sign in to Google first/i);
    await pc.button('Connect Google Drive…').click();
    await pc.page.getByLabel('Master password').fill('not the password');
    await pc.page.getByRole('dialog').getByText('someone@example.com').waitFor();
    await pc.shot('21-sync-password');
    await pc.button('Turn on sync').click();
    await pc.page.getByText('Incorrect password').waitFor();
    assert.equal((await pc.go('GetSync')).on, false);
    await pc.page.getByLabel('Master password').fill(PW);
    await pc.button('Turn on sync').click();
    const list = pc.page.getByRole('list', { name: 'Recovery code' }).getByRole('listitem');
    await list.first().waitFor();
    words = (await list.allInnerTexts()).map((t) => t.replace(/[\d\s]/g, ''));
    assert.equal(words.length, 24);
    assert(words.every((w) => /^[a-z]{3,8}$/.test(w)));
    await pc.shot('22-sync-words');
    await pc.button('Skip for now').waitFor();
    // Everything is visible without scrolling, and no word is cut off.
    const fits = await pc.button('Skip for now').evaluate((b) => {
      const page = b.closest('.settings-page');
      const words = [...document.querySelectorAll('.words li')];
      return page.scrollHeight <= page.clientHeight && words.every((w) => w.scrollWidth <= w.clientWidth);
    });
    assert(fits, 'the recovery code page does not fit');
    await pc.button('Save as file…').click();
    await pc.page.getByText('Recovery code saved').waitFor();
    const file = path.join(pc.dir, 'chosen.txt');
    assert(fs.readFileSync(file, 'utf8').split('\r\n').includes(words.join(' ')));
    fs.rmSync(file); // the last step checks that nothing else holds it
    await pc.shot('22b-sync-words-saved');
    await pc.button('Done').click();
    await pc.page.getByText('Synced just now').waitFor();
    assert.equal((await control('')).length, 1);
  });

  await step('join from another device', async () => {
    await laptop.openSync();
    await laptop.button('Connect Google Drive…').click();
    const box = laptop.page.getByRole('textbox', { name: 'Recovery code' });
    await laptop.button('I don’t have the code').click();
    await laptop.page.getByText('a new, separate set').waitFor();
    await laptop.button('Back').click();
    await box.fill([...words.slice(0, 4), 'zzzz', ...words.slice(5)].join(' '));
    await laptop.shot('23-sync-join');
    await laptop.button('Join').click();
    await laptop.page.getByRole('alert').filter({ hasText: /word 5/i }).waitFor();
    // As people type it: numbered, capitalised, shortened.
    await box.fill(words.map((w, i) => `${i + 1}. ${w.slice(0, 4).toUpperCase()}`).join('\n'));
    await laptop.button('Join').click();
    await laptop.page.getByText('This computer', { exact: true }).waitFor();
    await laptop.closeSettings();
    await laptop.row('GitHub').waitFor();
    await laptop.row('Discord').waitFor();
  });

  await step('the first device receives the new accounts while open', async () => {
    await pc.button('Sync now').click();
    await pc.page.getByText('Last change').waitFor();
    await pc.shot('24-sync-on');
    await pc.closeSettings();
    await pc.row('Discord').waitFor();
    const codes = await Promise.all([pc, laptop].map((d) => d.go('GetCodes')));
    assert.deepEqual(Object.keys(codes[0]).sort(), Object.keys(codes[1]).sort());
  });

  await step('changes upload by themselves', async () => {
    const before = await control('');
    await laptop.row('Discord').hover();
    await laptop.row('Discord').getByRole('button', { name: 'Add to favorites' }).click();
    for (let i = 0; ; i++) {
      if (JSON.stringify(await control('')) !== JSON.stringify(before)) break;
      assert(i < 50, 'nothing was uploaded');
      await laptop.page.waitForTimeout(200);
    }
  });

  await step('an open details panel keeps changes from elsewhere', async () => {
    await pc.row('GitHub').hover();
    await pc.row('GitHub').getByRole('button', { name: 'Open details' }).click();
    const peek = pc.page.getByRole('complementary', { name: /Details for/ });
    await peek.getByLabel('Notes').waitFor();

    await laptop.row('GitHub').hover();
    await laptop.row('GitHub').getByRole('button', { name: 'Open details' }).click();
    const other = laptop.page.getByRole('complementary', { name: /Details for/ });
    await other.getByLabel('Service').fill('GitHub Work');
    await other.getByLabel('Add tag').fill('Travel');
    await laptop.page.keyboard.press('Enter');
    await laptop.button('Close details').click();
    await laptop.row('GitHub Work').getByText('Travel').waitFor();
    await laptop.go('SyncNow');

    // Typing on the PC while that arrives.
    await peek.getByLabel('Notes').fill('typed on the pc');
    await pc.go('SyncNow');
    await peek.getByText('Travel').waitFor();
    assert.equal(await peek.getByLabel('Service').inputValue(), 'GitHub Work');
    assert.equal(await peek.getByLabel('Notes').inputValue(), 'typed on the pc');
    await pc.button('Close details').click();
    await pc.row('GitHub Work').getByText('Travel').waitFor();
    await pc.page.waitForTimeout(300);
    await pc.go('SyncNow');
    await laptop.go('SyncNow');
    const gh = (await laptop.go('GetOverview')).accounts.find((a) => a.issuer === 'GitHub Work');
    assert.deepEqual(gh.tags, ['Travel']);
    assert.equal(await laptop.go('GetNotes', gh.id), 'typed on the pc');
  });

  await step('Google being unavailable is not alarming', async () => {
    await control('break');
    await pc.openSync();
    await pc.button('Sync now').click();
    await pc.page.getByText('not available right now').waitFor();
    await pc.shot('25-sync-busy');
    await pc.closeSettings();
    assert.equal(await pc.page.getByText('Sync needs you').count(), 0);
    await control('fix');
  });

  await step('access withdrawn: sign in again', async () => {
    await control('revoke');
    await pc.go('SyncNow');
    await pc.page.getByRole('button', { name: /Sync needs you/ }).click();
    await pc.shot('26-sync-signed-out');
    await pc.button('Sign in to Google…').click();
    await pc.page.getByText('Synced just now').waitFor();
    await pc.closeSettings();
    await pc.page.getByText('Sync needs you').waitFor({ state: 'detached' });
    // Google signs out all devices together.
    assert.equal((await laptop.go('SyncNow')).needsSignIn, true);
    assert.equal((await laptop.go('ConnectGoogle')).resumed, true);
    assert.equal((await laptop.go('SyncNow')).error, '');
  });

  await step('the recovery code can be shown again', async () => {
    assert.match(await pc.refused('RecoveryCode', 'wrong'), /^wrong-password/);
    assert.deepEqual(await pc.go('RecoveryCode', PW), words);
    for (const f of ['CopyRecoveryCode', 'SaveRecoveryCode']) assert.match(await pc.refused(f, 'not a code'), /24 words/);
    await pc.openSync();
    await pc.button('Show…').click();
    await pc.page.getByLabel('Master password').fill(PW);
    await pc.button('Show code').click();
    await pc.button('Done').waitFor();
    await pc.button('Copy').click();
    await pc.page.getByText(/Recovery code copied — clears in \d+ s/).waitFor();
    // Pasting it is how most people will enter it on the next device.
    await laptop.openSync();
    await laptop.button('Turn off…').click();
    await laptop.button('Turn off').click();
    await laptop.button('Connect Google Drive…').click();
    const box = laptop.page.getByRole('textbox', { name: 'Recovery code' });
    await box.press('Control+v');
    await laptop.page.getByText('24 of 24 words').waitFor();
    await laptop.button('Join').click();
    await laptop.page.getByText('This computer', { exact: true }).waitFor();
    await laptop.closeSettings();
    await pc.button('Done').click();
    await pc.closeSettings();
  });

  await step('locking ends sync', async () => {
    await pc.page.keyboard.press('Control+l');
    await pc.page.getByText('Latch is locked').waitFor();
    for (const c of [['GetSync'], ['SyncNow'], ['ConnectGoogle'], ['JoinSync', words.join(' ')], ['StopSync'], ['RecoveryCode', PW], ['StartSync', PW]])
      assert.match((await pc.refused(...c)) ?? 'allowed', /^locked/, c[0]);
    await pc.page.getByLabel('Master password').fill(PW);
    await pc.button('Unlock').click();
    await pc.row('GitHub Work').waitFor();
  });

  await step('a restarted device continues, a leaving one keeps its accounts', async () => {
    await pc.quit();
    await pc.launch();
    await pc.page.getByLabel('Master password').fill(PW);
    await pc.button('Unlock').click();
    await pc.row('GitHub Work').waitFor();
    await pc.openSync();
    await pc.page.getByText('Synced just now').waitFor();
    await pc.button('Turn off…').click();
    await pc.shot('27-sync-turn-off');
    await pc.button('Turn off').click();
    await pc.button('Connect Google Drive…').waitFor();
    await pc.closeSettings();
    assert.equal(await pc.page.getByRole('listitem').count(), 2);
    assert.equal((await laptop.go('SyncNow')).error, '');
  });

  await step('nothing readable on disk or at Google', async () => {
    const files = await control('');
    assert.equal(files.length, 3); // the laptop left and joined again as a new device
    await Promise.all([pc.quit(), laptop.quit()]);
    const needles = ['someone@example.com', 'refresh_token', words.slice(0, 4).join(' '), 'typed on the pc', 'KRSXG5CTMVRXEZLU', 'GitHub Work'];
    const encodings = needles.flatMap((n) => [Buffer.from(n), Buffer.from(n, 'utf16le')]);
    const check = (b, where) => encodings.forEach((n) => assert(!b.includes(n), `${where} contains ${n}`));
    for (const f of files) check(Buffer.from(f.Data, 'base64'), 'Google Drive');
    for (const d of [pc, laptop])
      for (const f of fs.readdirSync(d.dir, { recursive: true, withFileTypes: true }))
        if (f.isFile()) check(fs.readFileSync(path.join(f.parentPath, f.name)), path.join(f.parentPath, f.name));
  });

  assert.deepEqual([...pc.problems, ...laptop.problems], [], 'console errors');
  console.log('all good');
} catch (e) {
  for (const d of [pc, laptop]) if (shots) await d.page?.screenshot({ path: path.join(shots, `failure-${d.name}.png`) }).catch(() => {});
  console.error(e, '\nconsole:', pc.problems, laptop.problems);
  process.exitCode = 1;
} finally {
  await Promise.all([pc.quit(), laptop.quit()]).catch(() => {});
  googleProcess.kill();
  await new Promise((r) => setTimeout(r, 300));
  try {
    fs.rmSync(temp, { recursive: true, force: true, maxRetries: 10, retryDelay: 300 });
  } catch (e) {
    console.warn(`could not remove ${temp}: ${e.message}`);
  }
}
