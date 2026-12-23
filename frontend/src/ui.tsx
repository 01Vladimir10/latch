import { Check, X } from 'lucide-react';
import {
  type ButtonHTMLAttributes,
  type CSSProperties,
  type InputHTMLAttributes,
  type ReactNode,
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
} from 'react';
import { createPortal } from 'react-dom';
import { findBrand, luminance } from './brands';
import { tagColor, title } from './util';

const cx = (...parts: (string | false | undefined)[]) => parts.filter(Boolean).join(' ');

export function Button({
  variant = 'default',
  busy,
  className,
  children,
  disabled,
  ...rest
}: ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: 'default' | 'primary' | 'danger' | 'ghost';
  busy?: boolean;
}) {
  return (
    <button
      type="button"
      {...rest}
      disabled={disabled || busy}
      className={cx('btn', `btn-${variant}`, busy && 'busy', className)}
    >
      {busy && <span className="spinner" aria-hidden />}
      <span className="btn-label">{children}</span>
    </button>
  );
}

export function IconButton({
  label,
  className,
  children,
  ...rest
}: ButtonHTMLAttributes<HTMLButtonElement> & { label: string }) {
  return (
    <button
      type="button"
      title={label}
      aria-label={label}
      {...rest}
      className={cx('icon-btn', className)}
    >
      {children}
    </button>
  );
}

export function Field({
  label,
  hint,
  error,
  ...input
}: InputHTMLAttributes<HTMLInputElement> & { label: string; hint?: ReactNode; error?: string }) {
  const id = useId();
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      <input
        id={id}
        className="input"
        autoComplete="off"
        spellCheck={false}
        aria-invalid={!!error}
        aria-describedby={hint || error ? `${id}-hint` : undefined}
        {...input}
      />
      {(error || hint) && (
        <div id={`${id}-hint`} className={error ? 'field-error' : 'field-hint'}>
          {error || hint}
        </div>
      )}
    </div>
  );
}

export function Toggle({
  checked,
  onChange,
  label,
  description,
  disabled,
}: {
  checked: boolean;
  onChange: (v: boolean) => void;
  label: string;
  description?: ReactNode;
  disabled?: boolean;
}) {
  const id = useId();
  return (
    <div className="setting">
      <div className="setting-text">
        <label htmlFor={id}>{label}</label>
        {description && <p>{description}</p>}
      </div>
      <button
        id={id}
        type="button"
        role="switch"
        className="toggle"
        aria-checked={checked}
        disabled={disabled}
        onClick={() => onChange(!checked)}
      />
    </div>
  );
}

export function SelectSetting<T extends string | number>({
  value,
  onChange,
  label,
  description,
  options,
}: {
  value: T;
  onChange: (v: T) => void;
  label: string;
  description?: ReactNode;
  options: [T, string][];
}) {
  const id = useId();
  const known = options.some(([v]) => v === value);
  return (
    <div className="setting">
      <div className="setting-text">
        <label htmlFor={id}>{label}</label>
        {description && <p>{description}</p>}
      </div>
      <select
        id={id}
        className="select"
        value={String(value)}
        onChange={(e) => onChange(options.find(([v]) => String(v) === e.target.value)![0])}
      >
        {!known && <option value={String(value)}>{String(value)}</option>}
        {options.map(([v, text]) => (
          <option key={String(v)} value={String(v)}>
            {text}
          </option>
        ))}
      </select>
    </div>
  );
}

/** A modal built on <dialog>, which provides focus trapping and inertness. */
export function Modal({
  heading,
  onClose,
  children,
  className,
  dismissable = true,
}: {
  heading: string;
  onClose: () => void;
  children: ReactNode;
  className?: string;
  dismissable?: boolean;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const id = useId();
  useEffect(() => {
    const el = ref.current!;
    if (!el.open) el.showModal();
    return () => el.close();
  }, []);
  return createPortal(
    <dialog
      ref={ref}
      className={cx('modal', className)}
      aria-labelledby={id}
      onCancel={(e) => {
        if (e.target !== e.currentTarget) return; // file inputs also fire "cancel"
        e.preventDefault();
        if (dismissable) onClose();
      }}
      onMouseDown={(e) => {
        if (dismissable && e.target === e.currentTarget) onClose();
      }}
    >
      <div className="modal-box">
        <header className="modal-head">
          <h2 id={id}>{heading}</h2>
          {dismissable && (
            <IconButton label="Close" onClick={onClose}>
              <X size={18} />
            </IconButton>
          )}
        </header>
        {children}
      </div>
    </dialog>,
    document.body,
  );
}

export interface MenuItem {
  label: string;
  icon?: ReactNode;
  danger?: boolean;
  checked?: boolean;
  onSelect: () => void;
}

/** A button that opens a small menu. */
export function MenuButton({
  label,
  trigger,
  items,
  className,
}: {
  label: string;
  trigger: ReactNode;
  items: MenuItem[];
  className?: string;
}) {
  const [open, setOpen] = useState(false);
  const [pos, setPos] = useState<CSSProperties>({});
  const button = useRef<HTMLButtonElement>(null);
  const menu = useRef<HTMLDivElement>(null);

  useLayoutEffect(() => {
    if (!open) return;
    const b = button.current!.getBoundingClientRect();
    const m = menu.current!.getBoundingClientRect();
    const below = b.bottom + 4 + m.height < window.innerHeight - 8;
    setPos({
      top: below ? b.bottom + 4 : Math.max(8, b.top - m.height - 4),
      left: Math.max(8, Math.min(b.right - m.width, window.innerWidth - m.width - 8)),
    });
    menu.current!.querySelector('button')?.focus();
    const close = (e: Event) => {
      if (!menu.current?.contains(e.target as Node) && !button.current?.contains(e.target as Node))
        setOpen(false);
    };
    window.addEventListener('mousedown', close);
    window.addEventListener('scroll', close, true);
    window.addEventListener('resize', close);
    return () => {
      window.removeEventListener('mousedown', close);
      window.removeEventListener('scroll', close, true);
      window.removeEventListener('resize', close);
    };
  }, [open]);

  return (
    <>
      <button
        ref={button}
        type="button"
        className={cx('icon-btn', className, open && 'active')}
        title={label}
        aria-label={label}
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        {trigger}
      </button>
      {open &&
        createPortal(
          <div
            ref={menu}
            role="menu"
            className="menu"
            style={pos}
            onKeyDown={(e) => {
              const all = [...menu.current!.querySelectorAll('button')];
              const i = all.indexOf(document.activeElement as HTMLButtonElement);
              if (e.key === 'ArrowDown') all[(i + 1) % all.length].focus();
              else if (e.key === 'ArrowUp') all[(i - 1 + all.length) % all.length].focus();
              else if (e.key === 'Escape' || e.key === 'Tab') {
                setOpen(false);
                button.current?.focus();
              } else if (e.key !== 'Enter' && e.key !== ' ') return;
              else {
                e.stopPropagation();
                return;
              }
              e.preventDefault();
              e.stopPropagation();
            }}
          >
            {items.map((it) => (
              <button
                key={it.label}
                type="button"
                role="menuitem"
                className={cx('menu-item', it.danger && 'danger')}
                onClick={() => {
                  setOpen(false);
                  it.onSelect();
                }}
              >
                {it.icon}
                <span>{it.label}</span>
                {it.checked && <Check size={14} className="menu-check" />}
              </button>
            ))}
          </div>,
          document.body,
        )}
    </>
  );
}

export function Tag({ name, children }: { name: string; children?: ReactNode }) {
  return (
    <span className={`tag tag-${tagColor(name)}`}>
      {name}
      {children}
    </span>
  );
}

/** Emoji, brand logo, or coloured initial — in that order. */
export function AccountIcon({
  account,
  size = 28,
}: {
  account: { issuer: string; account: string; icon?: string };
  size?: number;
}) {
  const style = { '--size': `${size}px` } as CSSProperties;
  if (account.icon)
    return (
      <span className="tile tile-emoji" style={style} aria-hidden>
        {account.icon}
      </span>
    );
  const brand = findBrand(account.issuer);
  if (brand) {
    const lum = luminance(brand.hex);
    return (
      <span
        className={cx('tile tile-brand', lum < 0.08 && 'too-dark', lum > 0.6 && 'too-light')}
        style={{ ...style, '--brand': `#${brand.hex}` } as CSSProperties}
        aria-hidden
      >
        <svg viewBox="0 0 24 24">
          <path d={brand.path} />
        </svg>
      </span>
    );
  }
  const name = title(account) || '?';
  return (
    <span className={`tile tile-letter tag-${tagColor(name)}`} style={style} aria-hidden>
      {[...name][0]?.toUpperCase()}
    </span>
  );
}

/** Time left before a code changes. */
export function Countdown({
  now,
  validUntil,
  period,
  size = 18,
}: {
  now: number;
  validUntil: number;
  period: number;
  size?: number;
}) {
  const left = Math.min(Math.max(0, Math.ceil((validUntil - now) / 1000)), period);
  const r = 7;
  const c = 2 * Math.PI * r;
  return (
    <span
      className={cx('ring', left <= 5 && 'ending')}
      title={`${left} seconds left`}
      role="img"
      aria-label={`${left} seconds left`}
    >
      <svg width={size} height={size} viewBox="0 0 18 18">
        <circle cx="9" cy="9" r={r} className="ring-track" />
        <circle
          key={validUntil}
          cx="9"
          cy="9"
          r={r}
          className="ring-value"
          strokeDasharray={c}
          strokeDashoffset={c * (1 - left / period)}
        />
      </svg>
    </span>
  );
}

export function Logo({ size = 24 }: { size?: number }) {
  return (
    <svg className="logo" width={size} height={size} viewBox="0 0 1024 1024" aria-hidden>
      <rect x="80" y="80" width="864" height="864" rx="192" className="logo-box" />
      <circle cx="512" cy="512" r="250" className="logo-track" />
      <path d="M512 262a250 250 0 1 1-237.8 172.7" className="logo-arc" />
      <path
        d="M512 408a72 72 0 0 1 36 134.4V604a36 36 0 0 1-72 0v-61.6a72 72 0 0 1 36-134.4z"
        className="logo-key"
      />
    </svg>
  );
}
