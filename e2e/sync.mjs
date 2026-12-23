// End-to-end test of sync: two real copies of the app and a fake Google.
//
//   pwsh scripts/test.ps1 -E2E
//
// Needs a build with `-tags latchtest`. Opens two windows for about a minute.
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { control, Device, google, googleProcess, PW, shots, step, temp } from './devices.mjs';

// Windows denies all clipboard access while the session is locked.
const clipboardWorks = (() => {
  const probe = `Add-Type 'using System;using System.Runtime.InteropServices;public class C{[DllImport("user32.dll")]public static extern bool OpenClipboard(IntPtr h);[DllImport("user32.dll")]public static extern bool CloseClipboard();}'; [C]::OpenClipboard(0); [void][C]::CloseClipboard()`;
  return execFileSync('pwsh', ['-NoProfile', '-Command', probe], { encoding: 'utf8' }).includes('True');
})();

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
    assert.equal((await control('')).length, 2); // the accounts and the key for the master password
  });

  await step('join from another device', async () => {
    await laptop.openSync();
    await laptop.button('Connect Google Drive…').click();
    await laptop.page.getByText('Get your synced accounts').waitFor();
    await laptop.shot('23a-sync-password');
    await laptop.page.getByLabel('Master password').fill('not the right one');
    await laptop.button('Get my accounts').click();
    await laptop.page.getByRole('alert').waitFor();
    await laptop.button('Use the recovery code').click();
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
    if (clipboardWorks) {
      await pc.button('Copy').click();
      await pc.page.getByText(/Recovery code copied — clears in \d+ s/).waitFor();
    } else console.log('SKIPPED  copying the recovery code (clipboard unavailable: is Windows locked?)');
    // Pasting it is how most people will enter it on the next device.
    await laptop.openSync();
    await laptop.button('Turn off…').click();
    await laptop.button('Turn off').click();
    await laptop.button('Connect Google Drive…').click();
    await laptop.button('Use the recovery code').click();
    const box = laptop.page.getByRole('textbox', { name: 'Recovery code' });
    if (clipboardWorks) await box.press('Control+v');
    else await box.fill(words.join(' '));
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
    // Back in with nothing but Google and the master password.
    await pc.openSync();
    await pc.button('Connect Google Drive…').click();
    await pc.page.getByLabel('Master password').fill(PW);
    await pc.button('Get my accounts').click();
    await pc.page.getByText('This computer', { exact: true }).waitFor();
    await pc.button('Add…').click();
    await pc.shot('28-add-phone');
    await pc.page.getByLabel('Master password').fill(PW);
    await pc.button('Show QR code').click();
    await pc.page.getByAltText('QR code that connects a phone').waitFor();
    await pc.shot('29-phone-code');
    await pc.button('Done').click();
    await pc.closeSettings();
    assert.equal(await pc.page.getByRole('listitem').count(), 2);
    assert.equal((await laptop.go('SyncNow')).error, '');
  });

  await step('nothing readable on disk or at Google', async () => {
    const files = await control('');
    assert.equal(files.length, 5); // both left and joined again as new devices, and one key file
    await Promise.all([pc.quit(), laptop.quit()]);
    const needles = ['someone@example.com', 'refresh_token', words.slice(0, 4).join(' '), 'typed on the pc', PW, 'KRSXG5CTMVRXEZLU', 'GitHub Work'];
    const encodings = needles.flatMap((n) => [Buffer.from(n), Buffer.from(n, 'utf16le')]);
    const check = (b, where) => encodings.forEach((n) => assert(!b.includes(n), `${where} contains ${n}`));
    for (const f of files) check(Buffer.from(f.Data, 'base64'), 'Google Drive');
    for (const d of [pc, laptop])
      for (const f of fs.readdirSync(d.dir, { recursive: true, withFileTypes: true }))
        if (f.isFile()) check(fs.readFileSync(path.join(f.parentPath, f.name)), path.join(f.parentPath, f.name));
  });

  assert.deepEqual([...pc.problems, ...laptop.problems], [], 'console errors');
  console.log(clipboardWorks ? 'all good' : 'passed, but copying the recovery code was SKIPPED');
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
