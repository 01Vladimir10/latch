import { Cloud, Copy, Download, KeyRound, Monitor, RefreshCw, TriangleAlert } from 'lucide-react';
import { type FormEvent, type ReactNode, useEffect, useId, useRef, useState } from 'react';
import { ApiError, api, type Connection, errorText, type SyncStatus } from './api';
import { PasswordInput } from './Gate';
import { Button } from './ui';
import { agoExact, useNow } from './util';

type View = 'home' | 'waiting' | 'start' | 'join' | 'words' | 'ask' | 'off';

/** The Sync page in settings. */
export function Sync({
  sync,
  refresh,
  reload,
  notify,
}: {
  sync: SyncStatus;
  refresh: () => Promise<void>;
  reload: () => Promise<void>;
  notify: (text: string) => void;
}) {
  const [view, setView] = useState<View>('home');
  const [google, setGoogle] = useState<Connection>();
  const [words, setWords] = useState<string[]>([]);
  const [first, setFirst] = useState(false); // the code was just made
  const [error, setError] = useState('');

  // Leaving the page abandons a sign-in that was not used.
  useEffect(() => () => void api.DisconnectGoogle(), []);

  const home = () => {
    setView('home');
    setWords([]);
    setError('');
    refresh();
  };

  const connect = async () => {
    setError('');
    setView('waiting');
    try {
      const c = await api.ConnectGoogle();
      if (c.resumed) {
        notify('Signed in to Google');
        return home();
      }
      setGoogle(c);
      setView(c.hasData ? 'join' : 'start');
    } catch (e) {
      setView('home');
      if (!(e instanceof ApiError && e.code === 'cancelled')) setError(errorText(e));
    }
  };

  const abandon = () => {
    api.DisconnectGoogle();
    home();
  };

  const showWords = (w: string[], isNew: boolean) => {
    setWords(w);
    setFirst(isNew);
    setView('words');
    refresh();
  };

  if (!sync.available)
    return <p className="settings-foot">This copy of Latch was built without Google Drive support.</p>;

  switch (view) {
    case 'waiting':
      return (
        <div className="settings-form" role="status">
          <h3>Continue in your browser</h3>
          <p>
            Sign in to Google there and allow Latch to use its own folder. Latch can’t see your other files, and it
            never sees your Google password.
          </p>
          <footer className="modal-foot">
            <span className="spinner" aria-hidden />
            <span className="muted">Waiting for Google…</span>
            <span className="spacer" />
            <Button onClick={abandon}>Cancel</Button>
          </footer>
        </div>
      );
    case 'start':
      return (
        <PasswordForm
          heading="Turn on sync"
          action="Turn on sync"
          cancel={google?.hasData ? 'Back' : 'Cancel'}
          onCancel={google?.hasData ? () => setView('join') : abandon}
          onSubmit={async (password) => showWords(await api.StartSync(password), true)}
        >
          {google?.hasData && (
            <p>
              Without the old code, the accounts already in Google Drive can’t be opened here. Latch will start a new,
              separate set with a new code. Devices that use the old code keep working but won’t sync with this one.
            </p>
          )}
          <p>
            Signed in as <strong>{google?.email}</strong>. Next you’ll get a recovery code: 24 words that open your synced
            accounts on another device. You can copy it or save it as a file.
          </p>
        </PasswordForm>
      );
    case 'join':
      return (
        <JoinForm
          email={google?.email ?? ''}
          onCancel={abandon}
          onFresh={() => setView('start')}
          onDone={async () => {
            notify('Sync is on');
            home();
            await reload();
          }}
        />
      );
    case 'words':
      return <Words words={words} first={first} notify={notify} onDone={home} />;
    case 'ask':
      return (
        <PasswordForm
          heading="Show recovery code"
          action="Show code"
          onCancel={home}
          onSubmit={async (password) => showWords(await api.RecoveryCode(password), false)}
        >
          <p>Anyone who has these words and can open your Google Drive can read all your accounts.</p>
        </PasswordForm>
      );
    case 'off':
      return (
        <TurnOff
          onCancel={home}
          onDone={() => {
            notify('Sync is off');
            home();
          }}
        />
      );
  }

  if (!sync.on)
    return (
      <div className="settings-form">
        <h3>Your codes on every device</h3>
        <p>
          Latch can keep your devices in step through your own Google Drive. Accounts are encrypted on this computer
          first, so Google only ever stores unreadable data.
        </p>
        <ul className="points">
          <li>
            <KeyRound size={16} aria-hidden /> Only a 24-word recovery code opens it. Google doesn’t have it.
          </li>
          <li>
            <Cloud size={16} aria-hidden /> Latch uses a hidden folder of its own and can’t see your files.
          </li>
          <li>
            <Monitor size={16} aria-hidden /> Codes keep working offline. Settings and backups stay on this computer.
          </li>
        </ul>
        {error && <p className="field-error" role="alert">{error}</p>}
        <footer className="modal-foot">
          <span className="spacer" />
          <Button variant="primary" onClick={connect}>
            Connect Google Drive…
          </Button>
        </footer>
      </div>
    );

  return <Status sync={sync} error={error} connect={connect} go={setView} refresh={refresh} />;
}

function Status({
  sync,
  error,
  connect,
  go,
  refresh,
}: {
  sync: SyncStatus;
  error: string;
  connect: () => void;
  go: (v: View) => void;
  refresh: () => Promise<void>;
}) {
  useNow(); // keeps "2 minutes ago" true
  const [busy, setBusy] = useState(false);
  const running = busy || sync.running;
  const problem = error || sync.error;
  const syncNow = async () => {
    setBusy(true);
    try {
      await api.SyncNow();
    } finally {
      await refresh();
      setBusy(false);
    }
  };
  return (
    <>
      {sync.needsSignIn ? (
        <div className="callout callout-danger" role="alert">
          <TriangleAlert size={18} aria-hidden />
          <div>
            <p>
              <strong>Sync is paused.</strong> {problem || 'Google no longer accepts this sign-in'}.
            </p>
            <Button variant="primary" onClick={connect}>
              Sign in to Google…
            </Button>
          </div>
        </div>
      ) : (
        <div className="setting">
          <div className="setting-text">
            <span>Google Drive</span>
            <p>{sync.email}</p>
            <p aria-live="polite" className={!running && (error || sync.attention) ? 'field-error' : undefined}>
              {running
                ? 'Syncing…'
                : problem
                  ? `${problem}.${sync.attention ? '' : ' Latch will try again by itself.'}`
                  : sync.lastAt
                    ? `Synced ${agoExact(sync.lastAt)}`
                    : 'Not synced yet'}
            </p>
          </div>
          <Button onClick={syncNow} disabled={running}>
            <RefreshCw size={14} /> Sync now
          </Button>
        </div>
      )}
      {sync.newer > 0 && (
        <p className="settings-note">Another device uses a newer version of Latch. Update this one to get its changes.</p>
      )}
      {sync.damaged > 0 && (
        <p className="settings-note">
          {sync.damaged === 1 ? 'One synced file' : `${sync.damaged} synced files`} could not be read. The device it came
          from will replace it when it next saves a change.
        </p>
      )}
      <div className="setting">
        <div className="setting-text">
          <span>Devices</span>
          <ul className="devices" aria-label="Devices">
            <li>
              <Monitor size={15} aria-hidden /> {sync.device} <span className="muted">This computer</span>
            </li>
            {sync.devices.map((d) => (
              <li key={d.id}>
                <Monitor size={15} aria-hidden /> {d.name} <span className="muted">Last change {agoExact(d.savedAt)}</span>
              </li>
            ))}
          </ul>
        </div>
      </div>
      <div className="setting">
        <div className="setting-text">
          <span>Recovery code</span>
          <p>The 24 words you need to add a device or to start over after losing one.</p>
        </div>
        <Button onClick={() => go('ask')}>Show…</Button>
      </div>
      <div className="setting">
        <div className="setting-text">
          <span>Turn off sync</span>
          <p>Only on this computer. Your accounts stay here.</p>
        </div>
        <Button onClick={() => go('off')}>Turn off…</Button>
      </div>
    </>
  );
}

function PasswordForm({
  heading,
  action,
  cancel = 'Cancel',
  children,
  onSubmit,
  onCancel,
}: {
  heading: string;
  action: string;
  cancel?: string;
  children: ReactNode;
  onSubmit: (password: string) => Promise<void>;
  onCancel: () => void;
}) {
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!password || busy) return;
    setBusy(true);
    try {
      await onSubmit(password);
    } catch (err) {
      setError(errorText(err));
      setBusy(false);
    }
  };
  return (
    <form className="settings-form" onSubmit={submit}>
      <h3>{heading}</h3>
      {children}
      <PasswordInput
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
        <Button onClick={onCancel}>{cancel}</Button>
        <Button type="submit" variant="primary" disabled={!password} busy={busy}>
          {action}
        </Button>
      </footer>
    </form>
  );
}

function JoinForm({
  email,
  onDone,
  onFresh,
  onCancel,
}: {
  email: string;
  onDone: () => Promise<void>;
  onFresh: () => void;
  onCancel: () => void;
}) {
  const [text, setText] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const id = useId();
  const count = text.split(/\s+/).filter((w) => /[a-z]/i.test(w)).length;
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!count || busy) return;
    setBusy(true);
    setError('');
    try {
      await api.JoinSync(text);
      setText('');
      await onDone();
    } catch (err) {
      setError(errorText(err));
      setBusy(false);
    }
  };
  return (
    <form className="settings-form" onSubmit={submit}>
      <h3>Enter your recovery code</h3>
      <p>
        <strong>{email}</strong> already has synced accounts. Paste or type the 24 words of your recovery code; when
        typing, the first four letters of each are enough. Accounts from both sides are combined.
      </p>
      <div className="field">
        <label htmlFor={id}>Recovery code</label>
        <textarea
          id={id}
          className="input words-input"
          value={text}
          maxLength={2000}
          autoComplete="off"
          autoCapitalize="off"
          spellCheck={false}
          autoFocus
          aria-invalid={!!error}
          aria-describedby={`${id}-note`}
          onChange={(e) => {
            setText(e.target.value);
            setError('');
          }}
          onKeyDown={(e) => {
            if (e.key === 'Enter') submit(e);
          }}
        />
        <div id={`${id}-note`} role={error ? 'alert' : undefined} className={error ? 'field-error' : 'field-hint'}>
          {error || `${count} of 24 words`}
        </div>
      </div>
      <footer className="modal-foot">
        <Button variant="ghost" onClick={onFresh}>
          I don’t have the code
        </Button>
        <span className="spacer" />
        <Button onClick={onCancel}>Cancel</Button>
        <Button type="submit" variant="primary" disabled={!count} busy={busy}>
          Join
        </Button>
      </footer>
    </form>
  );
}

function Words({
  words,
  first,
  notify,
  onDone,
}: {
  words: string[];
  first: boolean;
  notify: (text: string) => void;
  onDone: () => void;
}) {
  const [kept, setKept] = useState(!first);
  const [error, setError] = useState('');
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => heading.current?.focus(), []);
  const keep = async (how: () => Promise<string>) => {
    setError('');
    try {
      const done = await how();
      if (!done) return; // cancelled
      notify(done);
      setKept(true);
    } catch (e) {
      setError(errorText(e));
    }
  };
  const code = words.join(' ');
  const copy = async () => {
    const seconds = await api.CopyRecoveryCode(code);
    return `Recovery code copied${seconds ? ` — clears in ${seconds} s` : ''}`;
  };
  const save = async () => ((await api.SaveRecoveryCode(code)) ? 'Recovery code saved' : '');
  return (
    <div className="settings-form">
      <h3 ref={heading} tabIndex={-1}>
        {first ? 'Sync is on. Keep your recovery code' : 'Your recovery code'}
      </h3>
      <p>
        You need it to add a device, or to get everything back if you lose this one. Paste it into a password manager, or
        save it as a file, for example on a USB stick. Just don’t keep it in the same Google account.
      </p>
      <ol className="words" aria-label="Recovery code">
        {words.map((w, i) => (
          <li key={i}>
            <span aria-hidden>{i + 1}</span>
            {w}
          </li>
        ))}
      </ol>
      {first && <p className="muted">While you have this computer, you can see the code again in Settings → Sync.</p>}
      {error && (
        <p className="field-error" role="alert">
          {error}
        </p>
      )}
      <footer className="modal-foot">
        <Button onClick={() => keep(copy)}>
          <Copy size={14} /> Copy
        </Button>
        <Button onClick={() => keep(save)}>
          <Download size={14} /> Save as file…
        </Button>
        <span className="spacer" />
        <Button variant={kept ? 'primary' : 'ghost'} onClick={onDone}>
          {kept ? 'Done' : 'Skip for now'}
        </Button>
      </footer>
    </div>
  );
}

function TurnOff({ onCancel, onDone }: { onCancel: () => void; onDone: () => void }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const turnOff = async () => {
    setBusy(true);
    try {
      await api.StopSync();
      onDone();
    } catch (e) {
      setError(errorText(e));
      setBusy(false);
    }
  };
  return (
    <div className="settings-form">
      <h3>Turn off sync on this computer?</h3>
      <p>
        All accounts stay here, but changes no longer reach your other devices. The encrypted copy stays in Google Drive;
        to delete it, open Google Drive’s settings, then Manage apps, and choose Delete hidden app data for Latch.
      </p>
      <p>To turn sync on again you’ll need the recovery code.</p>
      {error && <p className="field-error" role="alert">{error}</p>}
      <footer className="modal-foot">
        <span className="spacer" />
        <Button onClick={onCancel} autoFocus>
          Cancel
        </Button>
        <Button variant="danger" busy={busy} onClick={turnOff}>
          Turn off
        </Button>
      </footer>
    </div>
  );
}
