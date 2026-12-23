import { Eye, EyeOff, TriangleAlert } from 'lucide-react';
import { type FormEvent, type ReactNode, useEffect, useId, useRef, useState } from 'react';
import { EventsOn } from '../wailsjs/runtime/runtime';
import { ApiError, api, errorText, type State, type Strength } from './api';
import { Button, IconButton, Logo } from './ui';

export function PasswordInput({
  label,
  value,
  onChange,
  autoFocus,
  error,
  hint,
  placeholder,
  inputRef,
}: {
  label: string;
  value: string;
  onChange: (v: string) => void;
  autoFocus?: boolean;
  error?: string;
  hint?: ReactNode;
  placeholder?: string;
  inputRef?: React.RefObject<HTMLInputElement | null>;
}) {
  const [visible, setVisible] = useState(false);
  const [caps, setCaps] = useState(false);
  const id = useId();
  const note = error || (caps ? 'Caps Lock is on' : hint);
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      <div className="input-wrap">
        <input
          id={id}
          ref={inputRef}
          className="input"
          type={visible ? 'text' : 'password'}
          value={value}
          placeholder={placeholder}
          autoFocus={autoFocus}
          autoComplete="off"
          spellCheck={false}
          maxLength={1000}
          aria-invalid={!!error}
          aria-describedby={note ? `${id}-note` : undefined}
          onChange={(e) => onChange(e.target.value)}
          onKeyUp={(e) => setCaps(e.getModifierState('CapsLock'))}
          onBlur={() => setCaps(false)}
        />
        <IconButton
          label={visible ? 'Hide password' : 'Show password'}
          onClick={() => setVisible(!visible)}
        >
          {visible ? <EyeOff size={16} /> : <Eye size={16} />}
        </IconButton>
      </div>
      {note && (
        <div
          id={`${id}-note`}
          role={error ? 'alert' : undefined}
          className={error ? 'field-error' : 'field-hint'}
        >
          {note}
        </div>
      )}
    </div>
  );
}

/** New password + confirmation with a live strength estimate. */
export function NewPassword({
  onChange,
  autoFocus,
}: {
  onChange: (password: string | null) => void;
  autoFocus?: boolean;
}) {
  const [password, setPassword] = useState('');
  const [confirm, setConfirm] = useState('');
  const [strength, setStrength] = useState<Strength>();

  useEffect(() => {
    let stale = false;
    if (!password) setStrength(undefined);
    else api.PasswordStrength(password).then((s) => !stale && setStrength(s));
    return () => {
      stale = true;
    };
  }, [password]);

  const ok = !!strength?.ok && password === confirm;
  useEffect(() => onChange(ok ? password : null), [ok, password, onChange]);

  const mismatch = confirm.length >= password.length && confirm !== password;
  return (
    <>
      <PasswordInput
        label="Master password"
        value={password}
        onChange={setPassword}
        autoFocus={autoFocus}
        placeholder="At least 12 characters"
        hint={
          <span className="strength" data-score={strength?.score ?? 0}>
            <span className="strength-bar" aria-hidden>
              <i />
              <i />
              <i />
              <i />
            </span>
            {strength?.hint || 'A few unrelated words work great'}
          </span>
        }
      />
      <PasswordInput
        label="Repeat password"
        value={confirm}
        onChange={setConfirm}
        error={confirm && mismatch ? 'The passwords don’t match' : undefined}
      />
    </>
  );
}

export function SetupScreen({ state, onDone }: { state: State; onDone: () => void }) {
  const [password, setPassword] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!password || busy) return;
    setBusy(true);
    setError('');
    try {
      await api.CreateVault(password);
      onDone();
    } catch (err) {
      setError(errorText(err));
      setBusy(false);
    }
  };

  return (
    <main className="gate">
      <form className="gate-card" onSubmit={submit}>
        <Logo size={56} />
        <h1>Welcome to Latch</h1>
        <p className="lead">
          Your two-factor codes, right on your desktop. Choose a master password to encrypt them.
        </p>
        <NewPassword onChange={setPassword} autoFocus />
        <div className="callout">
          <TriangleAlert size={18} aria-hidden />
          <p>
            <strong>There is no “forgot password”.</strong> Nobody can recover your vault without
            it, so write it down and keep it somewhere safe.
          </p>
        </div>
        {error && <p className="field-error" role="alert">{error}</p>}
        <Button type="submit" variant="primary" disabled={!password} busy={busy}>
          Create vault
        </Button>
        <p className="gate-foot">Stored only on this computer, in {state.dataDir}</p>
      </form>
    </main>
  );
}

export function LockScreen({ state, onDone }: { state: State; onDone: () => void }) {
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);
  const [shake, setShake] = useState(0);
  const input = useRef<HTMLInputElement>(null);

  useEffect(() => EventsOn('app:shown', () => input.current?.focus()), []);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!password || busy) return;
    setBusy(true);
    try {
      await api.Unlock(password);
      setPassword('');
      onDone();
    } catch (err) {
      setError(err instanceof ApiError ? err : new ApiError('error', String(err)));
      setShake((n) => n + 1);
      setBusy(false);
      requestAnimationFrame(() => input.current?.select());
    }
  };

  const restore = async () => {
    try {
      await api.RestorePrevious();
      setError(null);
      input.current?.focus();
    } catch (err) {
      setError(new ApiError('error', errorText(err)));
    }
  };

  const corrupt = error?.code === 'corrupt';
  return (
    <main className="gate">
      <form className="gate-card" onSubmit={submit}>
        <Logo size={56} />
        <h1>Latch is locked</h1>
        <p className="lead">Enter your master password to see your codes.</p>
        <div key={shake} className={shake ? 'shake' : undefined}>
          <PasswordInput
            label="Master password"
            value={password}
            onChange={(v) => {
              setPassword(v);
              if (!corrupt) setError(null);
            }}
            autoFocus
            inputRef={input}
            error={error && !corrupt ? error.message : undefined}
          />
        </div>
        {corrupt && (
          <div className="callout callout-danger" role="alert">
            <TriangleAlert size={18} aria-hidden />
            <div>
              <p>
                <strong>Your vault file is damaged.</strong>{' '}
                {state.hasPrevious
                  ? 'Latch kept the version from just before the last change. The damaged file will be kept too.'
                  : 'If you have a backup, move the damaged file away, create a new vault and import the backup.'}
              </p>
              {state.hasPrevious ? (
                <Button onClick={restore}>Restore previous version</Button>
              ) : (
                <p className="mono">{state.dataDir}</p>
              )}
            </div>
          </div>
        )}
        <Button type="submit" variant="primary" disabled={!password} busy={busy}>
          Unlock
        </Button>
      </form>
    </main>
  );
}
