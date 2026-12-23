import {
  ArrowUpDown,
  Check,
  CloudAlert,
  Eye,
  LayoutGrid,
  List,
  Lock,
  Menu as MenuIcon,
  PanelRightOpen,
  Plus,
  RefreshCw,
  RotateCcw,
  Search,
  Settings as Gear,
  ShieldAlert,
  Star,
  Trash2,
  X,
} from 'lucide-react';
import { type ReactNode, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { EventsOn } from '../wailsjs/runtime/runtime';
import { AddDialog } from './AddDialog';
import { type Account, api, type Code, errorText, type Prefs, type Settings, type State, type SyncStatus } from './api';
import { Peek, pendingSaves } from './Peek';
import { SettingsDialog, type SettingsTab } from './Settings';
import { AccountIcon, Button, Countdown, IconButton, Logo, MenuButton, Modal, Tag } from './ui';
import { ago, allTags, formatCode, search, subtitle, tagColor, title, useNow, useWindowEvent } from './util';

type Page = { kind: 'all' | 'favorites' | 'trash' } | { kind: 'tag'; tag: string };
type Sort = 'name' | 'newest';
interface Toast {
  id: number;
  text: string;
  error?: boolean;
  action?: { label: string; run: () => void };
}

// Only view preferences are ever kept here, never vault content.
const stored = (key: string, fallback: string) => localStorage.getItem(key) ?? fallback;

export function Workspace({
  state,
  prefs,
  savePrefs,
}: {
  state: State;
  prefs: Prefs;
  savePrefs: (p: Prefs) => Promise<void>;
}) {
  const now = useNow();
  const [accounts, setAccounts] = useState<Account[]>();
  const [needsBackup, setNeedsBackup] = useState(false);
  const [lastBackupAt, setLastBackupAt] = useState(0);
  const [settings, setSettings] = useState<Settings>();
  const [sync, setSync] = useState<SyncStatus>();
  const [codes, setCodes] = useState<Record<string, Code>>({});
  const [page, setPage] = useState<Page>({ kind: 'all' });
  const [query, setQuery] = useState('');
  const [view, setView] = useState(() => stored('view', 'list'));
  const [sort, setSort] = useState<Sort>(() => stored('sort', 'name') as Sort);
  const [selected, setSelected] = useState(0);
  const [peek, setPeek] = useState<string | null>(null);
  const [adding, setAdding] = useState(false);
  const [settingsTab, setSettingsTab] = useState<SettingsTab | null>(null);
  const [deleting, setDeleting] = useState<Account | null>(null);
  const [copied, setCopied] = useState<string | null>(null);
  const [toast, setToast] = useState<Toast | null>(null);
  const [navOpen, setNavOpen] = useState(false);
  const searchBox = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const toasts = useRef<HTMLDivElement>(null);
  const summoned = useRef(false);
  const hiding = useRef(false);

  const notify = useCallback(
    (text: string, extra?: Omit<Toast, 'id' | 'text'>) => setToast({ id: Date.now(), text, ...extra }),
    [],
  );
  const fail = useCallback((e: unknown) => notify(errorText(e), { error: true }), [notify]);

  useEffect(() => {
    if (!toast) return;
    // Popovers live in the top layer; re-opening puts it above open dialogs.
    toasts.current?.hidePopover();
    toasts.current?.showPopover();
    const t = setTimeout(() => setToast(null), toast.action || toast.error ? 6000 : 2500);
    return () => clearTimeout(t);
  }, [toast]);

  const reload = useCallback(async () => {
    try {
      const o = await api.GetOverview();
      setAccounts(o.accounts);
      setNeedsBackup(o.needsBackup);
      setLastBackupAt(o.lastBackupAt);
      const [c, s] = await Promise.all([api.GetCodes(), api.GetSettings()]);
      setSettings(s);
      // While hidden, keep only codes the user revealed by hand. Anything on
      // screen from before hiding was switched on has to go.
      const wasHidden = hiding.current;
      hiding.current = s.hideCodes;
      setCodes((old) => {
        if (!s.hideCodes || !wasHidden) return c;
        return Object.fromEntries(
          Object.entries(old).filter(([id, v]) => v.validUntil > Date.now() && o.accounts.some((a) => a.id === id)),
        );
      });
    } catch (e) {
      fail(e);
    }
  }, [fail]);

  const refreshSync = useCallback(() => api.GetSync().then(setSync).catch(fail), [fail]);

  useEffect(() => {
    reload();
    refreshSync();
    const offChanged = EventsOn('vault:changed', reload); // by another device
    const offStatus = EventsOn('sync:status', refreshSync);
    return () => {
      offChanged();
      offStatus();
    };
  }, [reload, refreshSync]);

  // Fetch new codes the moment any of the current ones expires.
  const hidden = !!settings?.hideCodes;
  const expired = Object.values(codes).some((c) => c.validUntil > 0 && c.validUntil <= now);
  useEffect(() => {
    if (!expired) return;
    if (hidden)
      setCodes((old) => Object.fromEntries(Object.entries(old).filter(([, v]) => v.validUntil > Date.now())));
    else api.GetCodes().then(setCodes).catch(fail);
  }, [expired, hidden, fail]);

  useEffect(
    () =>
      EventsOn('app:shown', (bySummon: boolean) => {
        summoned.current = bySummon;
        if (document.querySelector('dialog[open]')) return;
        if (bySummon) {
          setQuery('');
          setSelected(0);
        }
        searchBox.current?.focus();
        searchBox.current?.select();
      }),
    [],
  );

  const active = useMemo(() => (accounts ?? []).filter((a) => !a.deletedAt), [accounts]);
  const trashed = useMemo(() => (accounts ?? []).filter((a) => a.deletedAt), [accounts]);
  const tags = useMemo(() => allTags(active), [active]);

  const shown = useMemo(() => {
    const base =
      page.kind === 'trash'
        ? trashed
        : page.kind === 'favorites'
          ? active.filter((a) => a.favorite)
          : page.kind === 'tag'
            ? active.filter((a) => a.tags.some((t) => t.toLowerCase() === page.tag.toLowerCase()))
            : active;
    const byName = (a: Account, b: Account) =>
      title(a).localeCompare(title(b), undefined, { sensitivity: 'base', numeric: true }) ||
      a.account.localeCompare(b.account);
    const sorted = base.toSorted((a, b) =>
      page.kind === 'trash'
        ? b.deletedAt - a.deletedAt
        : Number(b.favorite) - Number(a.favorite) ||
          (sort === 'newest' ? b.createdAt - a.createdAt : 0) ||
          byName(a, b),
    );
    return search(sorted, query);
  }, [active, trashed, page, sort, query]);

  // A tag page disappears together with its last account.
  useEffect(() => {
    if (accounts && page.kind === 'tag' && !tags.some((t) => t.name.toLowerCase() === page.tag.toLowerCase()))
      setPage({ kind: 'all' });
  }, [accounts, page, tags]);

  const cursor = Math.min(selected, shown.length - 1);
  useEffect(() => {
    list.current?.querySelector(`[data-index="${cursor}"]`)?.scrollIntoView({ block: 'nearest' });
  }, [cursor]);

  const copyTimer = useRef(0);
  const copy = useCallback(
    async (a: Account) => {
      try {
        const seconds = await api.CopyCode(a.id);
        setCopied(a.id);
        clearTimeout(copyTimer.current);
        copyTimer.current = window.setTimeout(() => setCopied(null), 1600);
        notify(
          `${title(a)} code copied${seconds ? ` — clears in ${seconds} s` : ''}`,
        );
        if (summoned.current && prefs.hideAfterCopy) {
          summoned.current = false;
          setTimeout(() => api.HideWindow(), 450);
        }
      } catch (e) {
        fail(e);
      }
    },
    [notify, fail, prefs.hideAfterCopy],
  );

  const change = useCallback(
    async (job: Promise<unknown>) => {
      try {
        await job;
        await reload();
        return true;
      } catch (e) {
        fail(e);
        return false;
      }
    },
    [reload, fail],
  );

  const trash = async (a: Account) => {
    if (!(await change(api.TrashAccount(a.id)))) return;
    setPeek((p) => (p === a.id ? null : p));
    notify(`${title(a)} moved to trash`, {
      action: { label: 'Undo', run: () => change(api.RestoreAccount(a.id)) },
    });
  };

  const reveal = async (a: Account) => {
    try {
      const code = await api.RevealCode(a.id);
      setCodes((c) => ({ ...c, [a.id]: code }));
    } catch (e) {
      fail(e);
    }
  };

  const next = async (a: Account) => {
    try {
      const code = await api.NextCode(a.id);
      setCodes((c) => ({ ...c, [a.id]: code }));
    } catch (e) {
      fail(e);
    }
  };

  const lock = async () => {
    // Leaving a field saves it; let that finish before the vault closes.
    (document.activeElement as HTMLElement | null)?.blur();
    await Promise.allSettled(pendingSaves);
    api.Lock();
  };

  const go = (p: Page) => {
    setPage(p);
    setSelected(0);
    setQuery('');
    setNavOpen(false);
  };

  useWindowEvent('keydown', (e) => {
    const ctrl = e.ctrlKey && !e.altKey && !e.shiftKey;
    if (ctrl && e.key.toLowerCase() === 'l') {
      e.preventDefault();
      lock();
      return;
    }
    if (document.querySelector('dialog[open], [role="menu"]')) return;
    const key = e.key.toLowerCase();
    if (ctrl && (key === 'k' || key === 'f')) {
      searchBox.current?.focus();
      searchBox.current?.select();
    } else if (ctrl && key === 'n') setAdding(true);
    else if (ctrl && key === ',') setSettingsTab('general');
    else {
      const el = e.target as HTMLElement;
      const inSearch = el === searchBox.current;
      const typing = !inSearch && el.closest('input, textarea, select, .peek');
      if (e.key === 'Escape') {
        if (query) setQuery('');
        else if (peek) setPeek(null);
        else if (inSearch) searchBox.current?.blur();
        else return;
      } else if (typing) return;
      else if (e.key === 'ArrowDown') setSelected(Math.min(cursor + 1, shown.length - 1));
      else if (e.key === 'ArrowUp') setSelected(Math.max(cursor - 1, 0));
      else if (e.key === 'Enter' && page.kind !== 'trash' && shown[cursor] && (inSearch || el === document.body))
        copy(shown[cursor]);
      else if (e.key === '/' && !inSearch) searchBox.current?.focus();
      else return;
    }
    e.preventDefault();
  });

  if (!accounts || !settings || !sync) return null;

  const heading =
    page.kind === 'tag'
      ? (tags.find((t) => t.name.toLowerCase() === page.tag.toLowerCase())?.name ?? page.tag)
      : { all: 'All accounts', favorites: 'Favorites', trash: 'Trash' }[page.kind];
  const peeked = peek ? accounts.find((a) => a.id === peek && !a.deletedAt) : undefined;

  const actions = (a: Account): ReactNode =>
    page.kind === 'trash' ? (
      <>
        <IconButton label="Restore" onClick={() => change(api.RestoreAccount(a.id))}>
          <RotateCcw size={16} />
        </IconButton>
        <IconButton label="Delete permanently" onClick={() => setDeleting(a)}>
          <Trash2 size={16} />
        </IconButton>
      </>
    ) : (
      <>
        <IconButton
          label={a.favorite ? 'Remove from favorites' : 'Add to favorites'}
          className={a.favorite ? 'starred' : undefined}
          aria-pressed={a.favorite}
          onClick={() => change(api.SetFavorite(a.id, !a.favorite))}
        >
          <Star size={16} fill={a.favorite ? 'currentColor' : 'none'} />
        </IconButton>
        <IconButton label="Open details" onClick={() => setPeek(a.id)}>
          <PanelRightOpen size={16} />
        </IconButton>
      </>
    );

  const row = (a: Account, i: number) => {
    const code = codes[a.id];
    const inTrash = page.kind === 'trash';
    return (
      <div
        key={a.id}
        role="listitem"
        data-index={i}
        className={[
          view === 'gallery' ? 'card' : 'row',
          i === cursor && 'selected',
          a.id === peek && 'open',
          copied === a.id && 'copied',
        ]
          .filter(Boolean)
          .join(' ')}
        onMouseDown={() => setSelected(i)}
      >
        {!inTrash && (
          <button
            type="button"
            className="row-hit"
            aria-label={`Copy code for ${[title(a), subtitle(a)].filter(Boolean).join(', ')}`}
            onClick={() => copy(a)}
          />
        )}
        <AccountIcon account={a} size={view === 'gallery' ? 36 : 30} />
        <div className="row-name">
          <strong>{title(a)}</strong>
          <span>{subtitle(a)}</span>
        </div>
        <div className="row-tags">
          {inTrash ? (
            <span className="muted">Deleted {ago(a.deletedAt)}</span>
          ) : (
            a.tags.map((t) => <Tag key={t} name={t} />)
          )}
        </div>
        {!inTrash && (
          <div className="row-code">
            {copied === a.id ? (
              <span className="copied-mark">
                <Check size={16} /> Copied
              </span>
            ) : code ? (
              <>
                <span className="code">{formatCode(code.code)}</span>
                {a.type === 'hotp' ? (
                  <IconButton label="Next code" className="over" onClick={() => next(a)}>
                    <RefreshCw size={15} />
                  </IconButton>
                ) : (
                  <Countdown now={now} validUntil={code.validUntil} period={a.period} />
                )}
              </>
            ) : (
              <>
                <span className="code code-hidden">{formatCode('•'.repeat(a.digits))}</span>
                <IconButton label="Show code" className="over" onClick={() => reveal(a)}>
                  <Eye size={15} />
                </IconButton>
              </>
            )}
          </div>
        )}
        <div className="row-actions over">{actions(a)}</div>
      </div>
    );
  };

  const nav = (p: Page, icon: ReactNode, label: string, count: number) => {
    const current =
      p.kind === 'tag'
        ? page.kind === 'tag' && page.tag.toLowerCase() === p.tag.toLowerCase()
        : page.kind === p.kind;
    return (
      <button
        key={label}
        type="button"
        className={current ? 'nav current' : 'nav'}
        aria-current={current ? 'page' : undefined}
        onClick={() => go(p)}
      >
        {icon}
        <span>{label}</span>
        {count > 0 && <em>{count}</em>}
      </button>
    );
  };

  return (
    <div className={navOpen ? 'app nav-open' : 'app'}>
      <aside className="sidebar">
        <div className="brand">
          <Logo size={22} />
          <strong>Latch</strong>
          <IconButton label="Lock vault (Ctrl+L)" onClick={lock}>
            <Lock size={16} />
          </IconButton>
        </div>
        <nav aria-label="Main">
          {nav({ kind: 'all' }, <List size={18} />, 'All accounts', active.length)}
          {nav({ kind: 'favorites' }, <Star size={18} />, 'Favorites', active.filter((a) => a.favorite).length)}
          {nav({ kind: 'trash' }, <Trash2 size={18} />, 'Trash', trashed.length)}
        </nav>
        {tags.length > 0 && (
          <nav aria-label="Tags" className="nav-tags">
            <h2>Tags</h2>
            {tags.map((t) =>
              nav({ kind: 'tag', tag: t.name }, <i className={`dot tag-${tagColor(t.name)}`} />, t.name, t.count),
            )}
          </nav>
        )}
        <div className="spacer" />
        {sync.attention && (
          <button type="button" className="nudge" onClick={() => setSettingsTab('sync')}>
            <CloudAlert size={18} aria-hidden />
            <span>
              <strong>Sync needs you</strong>
              {sync.needsSignIn ? 'Sign in to Google again' : 'Open to see what’s wrong'}
            </span>
          </button>
        )}
        {needsBackup && (
          <button type="button" className="nudge" onClick={() => setSettingsTab('backup')}>
            <ShieldAlert size={18} aria-hidden />
            <span>
              <strong>{lastBackupAt ? 'Update your backup' : 'Back up your codes'}</strong>
              {lastBackupAt ? 'New accounts aren’t in it yet' : 'So a broken PC can’t lock you out'}
            </span>
          </button>
        )}
        <button type="button" className="nav" onClick={() => setSettingsTab('general')}>
          <Gear size={18} />
          <span>Settings</span>
        </button>
      </aside>
      {navOpen && <div className="scrim" onClick={() => setNavOpen(false)} />}

      <main className="page">
        <div className="page-inner">
          <header className="page-head">
            <IconButton label="Menu" className="nav-toggle" onClick={() => setNavOpen(true)}>
              <MenuIcon size={20} />
            </IconButton>
            <h1>{heading}</h1>
          </header>
          {page.kind === 'trash' && trashed.length > 0 && (
            <p className="page-note">Accounts are deleted for good after 30 days in the trash.</p>
          )}
          <div className="toolbar">
            <div className="tabs" role="group" aria-label="View">
              {(
                [
                  ['list', 'List', <List size={16} key="l" />],
                  ['gallery', 'Gallery', <LayoutGrid size={16} key="g" />],
                ] as const
              ).map(([id, label, icon]) => (
                <button
                  key={id}
                  type="button"
                  aria-pressed={view === id}
                  className={view === id ? 'tab current' : 'tab'}
                  onClick={() => {
                    setView(id);
                    localStorage.setItem('view', id);
                  }}
                >
                  {icon}
                  {label}
                </button>
              ))}
            </div>
            <div className="search">
              <Search size={16} aria-hidden />
              <input
                ref={searchBox}
                type="text"
                placeholder="Search"
                aria-label="Search accounts"
                autoComplete="off"
                spellCheck={false}
                autoFocus
                value={query}
                onChange={(e) => {
                  setQuery(e.target.value);
                  setSelected(0);
                }}
              />
              {query ? (
                <IconButton label="Clear search" onClick={() => setQuery('')}>
                  <X size={14} />
                </IconButton>
              ) : (
                <kbd>Ctrl K</kbd>
              )}
            </div>
            <MenuButton
              label="Sort"
              trigger={<ArrowUpDown size={16} />}
              items={(
                [
                  ['name', 'Name'],
                  ['newest', 'Recently added'],
                ] as const
              ).map(([id, label]) => ({
                label,
                checked: sort === id,
                onSelect: () => {
                  setSort(id);
                  localStorage.setItem('sort', id);
                },
              }))}
            />
            <Button variant="primary" onClick={() => setAdding(true)} title="New account (Ctrl+N)">
              <Plus size={16} /> New
            </Button>
          </div>

          {shown.length > 0 ? (
            <div ref={list} role="list" className={view === 'gallery' ? 'gallery' : 'list'}>
              {shown.map(row)}
            </div>
          ) : (
            <Empty
              page={page}
              query={query}
              onAdd={() => setAdding(true)}
              onImport={() => setSettingsTab('backup')}
            />
          )}
        </div>
      </main>

      {peeked && (
        <Peek
          key={peeked.id}
          account={peeked}
          code={codes[peeked.id]}
          now={now}
          knownTags={tags.map((t) => t.name)}
          onClose={() => setPeek(null)}
          onCopy={() => copy(peeked)}
          onReveal={() => reveal(peeked)}
          onNext={() => next(peeked)}
          onSave={(base, d) => change(api.SaveDetails(peeked.id, base, d))}
          onFavorite={() => change(api.SetFavorite(peeked.id, !peeked.favorite))}
          onTrash={() => trash(peeked)}
        />
      )}

      {adding && (
        <AddDialog
          onClose={() => setAdding(false)}
          onAdded={async (ids) => {
            setAdding(false);
            go({ kind: 'all' });
            await reload();
            if (ids.length === 1) setPeek(ids[0]);
            notify(ids.length === 1 ? 'Account added' : `${ids.length} accounts added`);
          }}
        />
      )}
      {settingsTab && (
        <SettingsDialog
          tab={settingsTab}
          setTab={setSettingsTab}
          state={state}
          settings={settings}
          prefs={prefs}
          sync={sync}
          refreshSync={refreshSync}
          lastBackupAt={lastBackupAt}
          needsBackup={needsBackup}
          savePrefs={savePrefs}
          reload={reload}
          notify={notify}
          onClose={() => setSettingsTab(null)}
        />
      )}
      {deleting && (
        <Modal heading="Delete permanently?" onClose={() => setDeleting(null)} className="modal-small">
          <div className="modal-body">
            <p>
              <strong>{title(deleting)}</strong> will be gone for good. If you still use its codes to
              sign in, turn off two-factor authentication there first — otherwise you could lock
              yourself out.
            </p>
            <footer className="modal-foot">
              <span className="spacer" />
              <Button onClick={() => setDeleting(null)} autoFocus>
                Cancel
              </Button>
              <Button
                variant="danger"
                onClick={() => {
                  change(api.DeleteAccount(deleting.id));
                  setDeleting(null);
                }}
              >
                Delete permanently
              </Button>
            </footer>
          </div>
        </Modal>
      )}
      <div ref={toasts} popover="manual" className="toasts" role="status" aria-live="polite">
        {toast && (
          <div key={toast.id} className={toast.error ? 'toast toast-error' : 'toast'}>
            {!toast.error && !toast.action && <Check size={15} aria-hidden />}
            <span>{toast.text}</span>
            {toast.action && (
              <button
                type="button"
                onClick={() => {
                  toast.action!.run();
                  setToast(null);
                }}
              >
                {toast.action.label}
              </button>
            )}
          </div>
        )}
      </div>
    </div>
  );
}

function Empty({
  page,
  query,
  onAdd,
  onImport,
}: {
  page: Page;
  query: string;
  onAdd: () => void;
  onImport: () => void;
}) {
  if (query)
    return (
      <div className="empty">
        <p>No accounts match “{query}”</p>
      </div>
    );
  if (page.kind === 'trash')
    return (
      <div className="empty">
        <p>The trash is empty</p>
      </div>
    );
  if (page.kind === 'favorites')
    return (
      <div className="empty">
        <p>Star the accounts you use most and they’ll show up here</p>
      </div>
    );
  return (
    <div className="empty empty-start">
      <Logo size={48} />
      <h2>Add your first account</h2>
      <p>Scan a QR code from your screen or phone, or type in a setup key.</p>
      <div>
        <Button variant="primary" onClick={onAdd}>
          <Plus size={16} /> New account
        </Button>
        <Button onClick={onImport}>Import a backup</Button>
      </div>
    </div>
  );
}
