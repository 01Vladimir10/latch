// What the end-to-end tests of sync share: copies of the app and a fake Google.
import { execFileSync, spawn } from 'node:child_process';
import fs from 'node:fs';
import { createRequire } from 'node:module';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

export const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const { chromium } = createRequire(path.join(root, 'frontend/'))('playwright-core');
export const shots = process.env.LATCH_SHOTS;
export const temp = fs.mkdtempSync(path.join(os.tmpdir(), 'latch-sync-'));
export const PW = 'violet anchor monsoon ledger';

export class Device {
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

export const step = async (name, fn) => {
  const t = Date.now();
  await fn();
  console.log(`ok  ${name} (${Date.now() - t} ms)`);
};

const googleExe = path.join(temp, 'google.exe');
execFileSync('go', ['build', '-o', googleExe, './e2e/google'], { cwd: root, stdio: 'inherit' });
export const googleProcess = spawn(googleExe, { stdio: ['ignore', 'pipe', 'inherit'] });
export const google = await new Promise((r) => googleProcess.stdout.once('data', (b) => r(String(b).trim())));
export const control = async (what) => (await (await fetch(`${google}/control?do=${what}`)).json()) ?? []; // the files at Google
