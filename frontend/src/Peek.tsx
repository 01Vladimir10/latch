import {
  ChevronsRight,
  Clock,
  Copy,
  Eye,
  Hash,
  KeyRound,
  RefreshCw,
  Smile,
  Star,
  Tags as TagsIcon,
  Trash2,
  User,
  X,
} from 'lucide-react';
import { type FormEvent, type ReactNode, useEffect, useId, useRef, useState } from 'react';
import { EventsOn } from '../wailsjs/runtime/runtime';
import { type Account, api, type Code, type Details, errorText } from './api';
import { PasswordInput } from './Gate';
import { AccountIcon, Button, Countdown, IconButton, Modal, Tag } from './ui';
import { formatCode, formatDate, title } from './util';

const EMOJI = [
  ...'💼🏠🏦💳💰📈🛒📦✉️💬📱💻🖥️⌨️🎮🎧🎬📷🎨✏️📚🎓🏥🧪⚙️🔧🔑🔒🛡️☁️🌐🚀✈️🚗🚲🏃⚽🎵🍔☕🌱🐶🐱🦊🐙🐧⭐❤️🔥⚡🌙☀️🌈🎁🎉',
];
// Re-join variation selectors that the spread above separated.
const emojis = EMOJI.reduce<string[]>((out, ch) => {
  if (ch === '\ufe0f') out[out.length - 1] += ch;
  else out.push(ch);
  return out;
}, []);

/** Saves that are still on their way to disk. */
export const pendingSaves = new Set<Promise<unknown>>();

/**
 * What the panel should show after `base` became `theirs` on another device:
 * their version of every field that is not being edited here.
 */
function rebase(draft: Details, base: Details, theirs: Details): Details {
  const text = (k: 'issuer' | 'account' | 'icon' | 'notes') =>
    // Saving trims names. That is not a change to react to while typing.
    draft[k] !== base[k] || theirs[k].trim() === base[k].trim() ? draft[k] : theirs[k];
  const same = (a: string[], b: string[]) => JSON.stringify(a) === JSON.stringify(b);
  return {
    issuer: text('issuer'),
    account: text('account'),
    icon: text('icon'),
    notes: text('notes'),
    tags: same(draft.tags, base.tags) ? theirs.tags : draft.tags,
  };
}

/** Notion-style side panel. Edits save themselves shortly after typing stops. */
export function Peek({
  account,
  code,
  now,
  knownTags,
  onClose,
  onCopy,
  onReveal,
  onNext,
  onSave,
  onFavorite,
  onTrash,
}: {
  account: Account;
  code?: Code;
  now: number;
  knownTags: string[];
  onClose: () => void;
  onCopy: () => void;
  onReveal: () => void;
  onNext: () => void;
  onSave: (base: Details, next: Details) => Promise<boolean>;
  onFavorite: () => void;
  onTrash: () => void;
}) {
  const [draft, setDraft] = useState<Details>();
  const [picking, setPicking] = useState(false);
  const [showSecret, setShowSecret] = useState(false);
  const saved = useRef('');
  const latest = useRef<{ draft?: Details; save: typeof onSave }>({ save: onSave });

  useEffect(() => {
    let stale = false;
    api.GetNotes(account.id).then((notes) => {
      if (stale) return;
      const d = { issuer: account.issuer, account: account.account, icon: account.icon, tags: account.tags, notes };
      saved.current = JSON.stringify(d);
      setDraft(d);
    }, () => {});
    return () => {
      stale = true;
    };
    // The panel is keyed by account id; later prop changes are our own saves.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [account.id]);

  useEffect(() => {
    latest.current = { draft, save: onSave };
  });

  useEffect(() => {
    const refresh = async (): Promise<void> => {
      await Promise.allSettled(pendingSaves);
      const base = saved.current;
      if (!base) return; // still loading
      const [o, notes] = await Promise.all([api.GetOverview(), api.GetNotes(account.id)]);
      if (pendingSaves.size || saved.current !== base) return refresh(); // saved meanwhile
      const a = o.accounts.find((x) => x.id === account.id);
      if (!a) return;
      const theirs = { issuer: a.issuer, account: a.account, icon: a.icon, tags: a.tags, notes };
      saved.current = JSON.stringify(theirs);
      setDraft((d) => d && rebase(d, JSON.parse(base), theirs));
    };
    return EventsOn('vault:changed', () => void refresh().catch(() => {}));
  }, [account.id]);

  const save = async (d: Details) => {
    if (JSON.stringify(d) === saved.current) return;
    if (!d.issuer.trim() && !d.account.trim()) {
      setDraft(JSON.parse(saved.current)); // a nameless account can't be saved
      return;
    }
    const before = saved.current;
    saved.current = JSON.stringify(d);
    const job = latest.current.save(JSON.parse(before), d);
    pendingSaves.add(job);
    if (!(await job)) saved.current = before;
    pendingSaves.delete(job);
  };

  useEffect(() => {
    if (!draft || !(draft.issuer.trim() || draft.account.trim())) return;
    const t = setTimeout(() => save(draft), 1000);
    return () => clearTimeout(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [draft]);

  // Closing the panel or window must not lose what was just typed.
  useEffect(() => {
    const flush = () => latest.current.draft && save(latest.current.draft);
    window.addEventListener('blur', flush);
    return () => {
      window.removeEventListener('blur', flush);
      flush();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  if (!draft) return <aside className="peek" aria-busy />;

  const update = (patch: Partial<Details>, commit = false) => {
    const d = { ...draft, ...patch };
    setDraft(d);
    if (commit) save(d);
  };
  const commit = () => save(draft);

  return (
    <aside className="peek" aria-label={`Details for ${title(account)}`}>
      <header className="peek-bar">
        <IconButton label="Close details" onClick={onClose}>
          <ChevronsRight size={18} />
        </IconButton>
        <span className="spacer" />
        <IconButton
          label={account.favorite ? 'Remove from favorites' : 'Add to favorites'}
          className={account.favorite ? 'starred' : undefined}
          aria-pressed={account.favorite}
          onClick={onFavorite}
        >
          <Star size={17} fill={account.favorite ? 'currentColor' : 'none'} />
        </IconButton>
        <IconButton label="Move to trash" onClick={onTrash}>
          <Trash2 size={17} />
        </IconButton>
      </header>

      <div className="peek-body">
        <button
          type="button"
          className="peek-icon"
          title="Change icon"
          aria-label="Change icon"
          aria-expanded={picking}
          onClick={() => setPicking(!picking)}
        >
          <AccountIcon account={draft} size={56} />
        </button>
        {picking && (
          <div className="emoji-picker">
            <div className="emoji-grid">
              {emojis.map((e) => (
                <button
                  key={e}
                  type="button"
                  aria-label={`Use ${e}`}
                  onClick={() => {
                    update({ icon: e }, true);
                    setPicking(false);
                  }}
                >
                  {e}
                </button>
              ))}
            </div>
            <Button
              variant="ghost"
              onClick={() => {
                update({ icon: '' }, true);
                setPicking(false);
              }}
            >
              <Smile size={14} /> Use automatic icon
            </Button>
          </div>
        )}
        <input
          className="peek-title"
          aria-label="Service"
          placeholder="Service name"
          value={draft.issuer}
          maxLength={120}
          autoComplete="off"
          spellCheck={false}
          onChange={(e) => update({ issuer: e.target.value })}
          onBlur={commit}
          onKeyDown={(e) => e.key === 'Enter' && e.currentTarget.blur()}
        />

        <div className="peek-code">
          <span className={code ? 'code' : 'code code-hidden'}>
            {formatCode(code?.code ?? '•'.repeat(account.digits))}
          </span>
          {code && account.type === 'totp' && (
            <Countdown now={now} validUntil={code.validUntil} period={account.period} size={22} />
          )}
          <span className="spacer" />
          {!code && (
            <IconButton label="Show code" onClick={onReveal}>
              <Eye size={17} />
            </IconButton>
          )}
          {account.type === 'hotp' && (
            <IconButton label="Next code" onClick={onNext}>
              <RefreshCw size={17} />
            </IconButton>
          )}
          <Button onClick={onCopy}>
            <Copy size={14} /> Copy
          </Button>
        </div>

        <div className="props">
          <Prop icon={<User size={16} />} name="Account">
            <input
              aria-label="Account"
              placeholder="Empty"
              value={draft.account}
              maxLength={120}
              autoComplete="off"
          spellCheck={false}
              onChange={(e) => update({ account: e.target.value })}
              onBlur={commit}
              onKeyDown={(e) => e.key === 'Enter' && e.currentTarget.blur()}
            />
          </Prop>
          <Prop icon={<TagsIcon size={16} />} name="Tags">
            <TagEditor tags={draft.tags} known={knownTags} onChange={(tags) => update({ tags }, true)} />
          </Prop>
          <Prop icon={<Hash size={16} />} name="Type">
            <span className="prop-text">
              {account.digits} digits,{' '}
              {account.type === 'totp' ? `every ${account.period} seconds` : 'counter-based'}
              {account.algorithm !== 'SHA1' && `, ${account.algorithm.replace('SHA', 'SHA-')}`}
            </span>
          </Prop>
          <Prop icon={<Clock size={16} />} name="Added">
            <span className="prop-text">{formatDate(account.createdAt)}</span>
          </Prop>
          <Prop icon={<KeyRound size={16} />} name="Setup key">
            <button type="button" className="prop-link" onClick={() => setShowSecret(true)}>
              Show key and QR code…
            </button>
          </Prop>
        </div>

        <hr />
        <textarea
          className="notes"
          aria-label="Notes"
          placeholder="Notes and recovery codes. Encrypted like everything else."
          value={draft.notes}
          maxLength={5000}
          autoComplete="off"
          spellCheck={false}
          onChange={(e) => update({ notes: e.target.value })}
          onBlur={commit}
        />
      </div>
      {showSecret && <SecretDialog account={account} onClose={() => setShowSecret(false)} />}
    </aside>
  );
}

function Prop({ icon, name, children }: { icon: ReactNode; name: string; children: ReactNode }) {
  return (
    <div className="prop">
      <span className="prop-name">
        {icon}
        {name}
      </span>
      <div className="prop-value">{children}</div>
    </div>
  );
}

function TagEditor({
  tags,
  known,
  onChange,
}: {
  tags: string[];
  known: string[];
  onChange: (t: string[]) => void;
}) {
  const [text, setText] = useState('');
  const id = useId();
  const add = (raw: string) => {
    const t = raw.trim().replace(/\s+/g, ' ').slice(0, 40);
    setText('');
    if (!t || tags.length >= 20 || tags.some((o) => o.toLowerCase() === t.toLowerCase())) return;
    onChange([...tags, known.find((k) => k.toLowerCase() === t.toLowerCase()) ?? t]);
  };
  const unused = known.filter((k) => !tags.some((t) => t.toLowerCase() === k.toLowerCase()));
  return (
    <div className="tag-editor">
      {tags.map((t) => (
        <Tag key={t} name={t}>
          <button type="button" aria-label={`Remove tag ${t}`} onClick={() => onChange(tags.filter((o) => o !== t))}>
            <X size={12} />
          </button>
        </Tag>
      ))}
      <input
        aria-label="Add tag"
        placeholder={tags.length ? '' : 'Empty'}
        list={id}
        value={text}
        maxLength={40}
        autoComplete="off"
          spellCheck={false}
        onChange={(e) => {
          const v = e.target.value;
          // Choosing from the datalist arrives as a non-typing input event.
          if (v.endsWith(',')) add(v.slice(0, -1));
          else if (!(e.nativeEvent as InputEvent).inputType && unused.includes(v)) add(v);
          else setText(v);
        }}
        onBlur={() => add(text)}
        onKeyDown={(e) => {
          if (e.key === 'Enter') {
            e.preventDefault();
            add(text);
          } else if (e.key === 'Backspace' && !text && tags.length) onChange(tags.slice(0, -1));
        }}
      />
      <datalist id={id}>
        {unused.map((k) => (
          <option key={k} value={k} />
        ))}
      </datalist>
    </div>
  );
}

function SecretDialog({ account, onClose }: { account: Account; onClose: () => void }) {
  const [password, setPassword] = useState('');
  const [secret, setSecret] = useState<{ key: string; qr: string }>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  // Don't leave a secret on screen if the user walks away.
  useEffect(() => {
    if (!secret) return;
    const t = setTimeout(onClose, 60_000);
    return () => clearTimeout(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [secret]);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!password || busy) return;
    setBusy(true);
    try {
      setSecret(await api.RevealSecret(account.id, password));
      setPassword('');
    } catch (err) {
      setError(errorText(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal heading={secret ? title(account) : 'Confirm it’s you'} onClose={onClose} className="modal-small">
      {secret ? (
        <div className="modal-body secret">
          <img src={secret.qr} alt="QR code with the setup key" />
          <p className="mono secret-key">{secret.key.match(/.{1,4}/g)!.join(' ')}</p>
          <p className="field-hint">
            Scan this with another authenticator app to add the account there. Anyone who sees it can
            generate your codes. It hides itself after a minute.
          </p>
        </div>
      ) : (
        <form className="modal-body" onSubmit={submit}>
          <p>The setup key can generate codes forever, so enter your master password to see it.</p>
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
            <Button onClick={onClose}>Cancel</Button>
            <Button type="submit" variant="primary" disabled={!password} busy={busy}>
              Show setup key
            </Button>
          </footer>
        </form>
      )}
    </Modal>
  );
}
