import { Download, Palette, RefreshCw, ShieldCheck, Upload, Vault } from 'lucide-react';
import { type FormEvent, type ReactNode, useCallback, useEffect, useState } from 'react';
import { api, errorText, type Prefs, type Settings, type State, type SyncStatus } from './api';
import { NewPassword, PasswordInput } from './Gate';
import { Sync } from './Sync';
import { Button, Modal, SelectSetting, Toggle } from './ui';
import { ago } from './util';

export type SettingsTab = 'general' | 'security' | 'sync' | 'backup';

const TABS: [SettingsTab, string, ReactNode][] = [
  ['general', 'General', <Palette size={16} key="g" />],
  ['security', 'Security', <ShieldCheck size={16} key="s" />],
  ['sync', 'Sync', <RefreshCw size={16} key="y" />],
  ['backup', 'Backup', <Vault size={16} key="b" />],
];

interface Props {
  tab: SettingsTab;
  setTab: (t: SettingsTab) => void;
  state: State;
  settings: Settings;
  prefs: Prefs;
  sync: SyncStatus;
  refreshSync: () => Promise<void>;
  lastBackupAt: number;
  needsBackup: boolean;
  savePrefs: (p: Prefs) => Promise<void>;
  reload: () => Promise<void>;
  notify: (text: string) => void;
  onClose: () => void;
}

export function SettingsDialog(p: Props) {
  return (
    <Modal heading="Settings" onClose={p.onClose} className="modal-settings">
      <div className="settings">
        <div className="settings-nav" role="tablist" aria-label="Settings">
          {TABS.map(([id, label, icon]) => (
            <button
              key={id}
              type="button"
              role="tab"
              aria-selected={p.tab === id}
              className={p.tab === id ? 'nav current' : 'nav'}
              onClick={() => p.setTab(id)}
            >
              {icon}
              <span>{label}</span>
            </button>
          ))}
        </div>
        <div className="settings-page" role="tabpanel">
          {p.tab === 'general' && <General {...p} />}
          {p.tab === 'security' && <Security {...p} />}
          {p.tab === 'sync' && <Sync sync={p.sync} refresh={p.refreshSync} reload={p.reload} notify={p.notify} />}
          {p.tab === 'backup' && <Backup {...p} />}
        </div>
      </div>
    </Modal>
  );
}

function General({ prefs, savePrefs, state, sync }: Props) {
  const [autostart, setAutostart] = useState(false);
  const [error, setError] = useState('');
  useEffect(() => {
    api.GetAutostart().then(setAutostart);
  }, []);
  const set = async (patch: Partial<Prefs>) => {
    setError('');
    try {
      await savePrefs({ ...prefs, ...patch });
    } catch (e) {
      setError(errorText(e));
    }
  };
  return (
    <>
      <SelectSetting
        label="Appearance"
        value={prefs.theme}
        onChange={(theme) => set({ theme })}
        options={[
          ['system', 'Use system setting'],
          ['light', 'Light'],
          ['dark', 'Dark'],
        ]}
      />
      <SelectSetting
        label="Global shortcut"
        description="Opens Latch from anywhere. Type a few letters, press Enter, and paste."
        value={prefs.hotkey}
        onChange={(hotkey) => set({ hotkey })}
        options={[
          ['alt+shift+o', 'Alt + Shift + O'],
          ['ctrl+shift+space', 'Ctrl + Shift + Space'],
          ['ctrl+alt+space', 'Ctrl + Alt + Space'],
          ['ctrl+shift+f12', 'Ctrl + Shift + F12'],
          ['', 'Off'],
        ]}
      />
      {error && <p className="field-error" role="alert">{error}</p>}
      <Toggle
        label="Hide after copying"
        description="When opened with the shortcut, go straight back to what you were doing."
        checked={prefs.hideAfterCopy}
        onChange={(hideAfterCopy) => set({ hideAfterCopy })}
      />
      <Toggle
        label="Keep running in the tray"
        description="Closing the window keeps Latch ready for the shortcut. Auto-lock still applies."
        checked={prefs.keepInTray}
        onChange={(keepInTray) => set({ keepInTray })}
      />
      <Toggle
        label="Start with Windows"
        description="Starts hidden and locked."
        checked={autostart}
        onChange={async (v) => {
          try {
            await api.SetAutostart(v);
            setAutostart(await api.GetAutostart());
          } catch (e) {
            setError(errorText(e));
          }
        }}
      />
      <p className="settings-foot">
        Latch {state.version}. Works offline, no tracking{sync.on ? '. Synced through your Google Drive.' : ', no account, no cloud.'}
      </p>
    </>
  );
}

function Security({ settings, reload, notify }: Props) {
  const [error, setError] = useState('');
  const [changing, setChanging] = useState(false);
  const set = async (patch: Partial<Settings>) => {
    setError('');
    try {
      await api.SetSettings({ ...settings, ...patch });
      await reload();
    } catch (e) {
      setError(errorText(e));
    }
  };
  if (changing)
    return (
      <ChangePassword
        onCancel={() => setChanging(false)}
        onDone={() => {
          setChanging(false);
          reload();
          notify('Master password changed');
        }}
      />
    );
  return (
    <>
      <SelectSetting
        label="Auto-lock"
        description="After no keyboard or mouse activity on this computer."
        value={settings.autoLockMinutes}
        onChange={(autoLockMinutes) => set({ autoLockMinutes })}
        options={[
          [1, '1 minute'],
          [5, '5 minutes'],
          [10, '10 minutes'],
          [30, '30 minutes'],
          [60, '1 hour'],
          [240, '4 hours'],
          [0, 'Never'],
        ]}
      />
      <Toggle
        label="Lock with Windows"
        description="Also when the computer sleeps or you switch users."
        checked={settings.lockOnSuspend}
        onChange={(lockOnSuspend) => set({ lockOnSuspend })}
      />
      <SelectSetting
        label="Clear clipboard"
        description="Copied codes also stay out of clipboard history and cloud sync."
        value={settings.clipboardClearSeconds}
        onChange={(clipboardClearSeconds) => set({ clipboardClearSeconds })}
        options={[
          [15, 'After 15 seconds'],
          [30, 'After 30 seconds'],
          [60, 'After 1 minute'],
          [0, 'Never'],
        ]}
      />
      <Toggle
        label="Hide codes"
        description="Show dots until you choose to see a code. Copying still works."
        checked={settings.hideCodes}
        onChange={(hideCodes) => set({ hideCodes })}
      />
      <Toggle
        label="Block screen capture"
        description="Keeps Latch out of screenshots, recordings and screen sharing."
        checked={settings.blockScreenCapture}
        onChange={(blockScreenCapture) => set({ blockScreenCapture })}
      />
      <div className="setting">
        <div className="setting-text">
          <span>Master password</span>
          <p>Re-encrypts the vault with new keys.</p>
        </div>
        <Button onClick={() => setChanging(true)}>Change…</Button>
      </div>
      {error && <p className="field-error" role="alert">{error}</p>}
    </>
  );
}

function ChangePassword({ onCancel, onDone }: { onCancel: () => void; onDone: () => void }) {
  const [current, setCurrent] = useState('');
  const [next, setNext] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const change = useCallback((v: string | null) => {
    setNext(v);
    setError('');
  }, []);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!next || !current || busy) return;
    setBusy(true);
    try {
      await api.ChangePassword(current, next);
      onDone();
    } catch (err) {
      setError(errorText(err));
      setBusy(false);
    }
  };
  return (
    <form className="settings-form" onSubmit={submit}>
      <h3>Change master password</h3>
      <PasswordInput
        label="Current password"
        value={current}
        onChange={(v) => {
          setCurrent(v);
          setError('');
        }}
        error={error}
        autoFocus
      />
      <NewPassword onChange={change} />
      <p className="field-hint">
        Backups you made earlier still open with the old password. Make a new one afterwards.
      </p>
      <footer className="modal-foot">
        <span className="spacer" />
        <Button onClick={onCancel}>Cancel</Button>
        <Button type="submit" variant="primary" disabled={!next || !current} busy={busy}>
          Change password
        </Button>
      </footer>
    </form>
  );
}

function Backup({ lastBackupAt, needsBackup, reload, notify }: Props) {
  const [mode, setMode] = useState<'idle' | 'export' | 'import'>('idle');
  const [file, setFile] = useState('');
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const start = async (m: 'export' | 'import') => {
    setError('');
    setPassword('');
    if (m === 'import') {
      try {
        const name = await api.ChooseBackup();
        if (!name) return;
        setFile(name);
      } catch (e) {
        return setError(errorText(e));
      }
    }
    setMode(m);
  };

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!password || busy) return;
    setBusy(true);
    setError('');
    try {
      if (mode === 'export') {
        const path = await api.ExportBackup(password);
        if (path) notify('Backup saved');
      } else {
        const r = await api.ImportBackup(password);
        const added = r.added === 1 ? '1 account added' : `${r.added} accounts added`;
        notify(r.existing ? `${added}, ${r.existing} already here` : added);
      }
      setMode('idle');
      setPassword('');
      await reload();
    } catch (err) {
      setError(errorText(err));
    } finally {
      setBusy(false);
    }
  };

  if (mode !== 'idle')
    return (
      <form className="settings-form" onSubmit={submit}>
        <h3>{mode === 'export' ? 'Save a backup' : `Import “${file}”`}</h3>
        <p>
          {mode === 'export'
            ? 'The backup is encrypted with your current master password. You’ll need that password to open it.'
            : 'Enter the master password that was in use when this backup was made.'}
        </p>
        <PasswordInput
          key={mode}
          label="Master password"
          value={password}
          onChange={(v) => {
            setPassword(v);
            setError('');
          }}
          error={error}
          autoFocus
        />
        <footer className="modal-foot">
          <span className="spacer" />
          <Button onClick={() => setMode('idle')}>Cancel</Button>
          <Button type="submit" variant="primary" disabled={!password} busy={busy}>
            {mode === 'export' ? 'Choose where to save…' : 'Import'}
          </Button>
        </footer>
      </form>
    );

  return (
    <>
      <div className="setting">
        <div className="setting-text">
          <span>Save a backup</span>
          <p>
            One encrypted file. Keep it on a USB drive or in cloud storage.{' '}
            {lastBackupAt
              ? `Last backup: ${ago(lastBackupAt)}${needsBackup ? ', and you’ve added accounts since' : ''}.`
              : 'You don’t have one yet.'}
          </p>
        </div>
        <Button variant={needsBackup ? 'primary' : 'default'} onClick={() => start('export')}>
          <Download size={14} /> Back up…
        </Button>
      </div>
      <div className="setting">
        <div className="setting-text">
          <span>Import a backup</span>
          <p>Adds the accounts you don’t already have. Nothing is overwritten.</p>
        </div>
        <Button onClick={() => start('import')}>
          <Upload size={14} /> Import…
        </Button>
      </div>
      {error && <p className="field-error" role="alert">{error}</p>}
    </>
  );
}
