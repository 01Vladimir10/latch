import { Camera, ChevronRight, ImageUp, Keyboard, MonitorSmartphone, ScanQrCode } from 'lucide-react';
import { type FormEvent, type ReactNode, useCallback, useEffect, useRef, useState } from 'react';
import { api, errorText, type ScanResult } from './api';
import { AccountIcon, Button, Field, Modal } from './ui';
import { subtitle, title, toBase64, useWindowEvent } from './util';

type Step = 'choose' | 'camera' | 'manual' | 'review';

export function AddDialog({
  onClose,
  onAdded,
}: {
  onClose: () => void;
  onAdded: (ids: string[]) => void;
}) {
  const [step, setStep] = useState<Step>('choose');
  const [scan, setScan] = useState<ScanResult>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [dragging, setDragging] = useState(false);
  const file = useRef<HTMLInputElement>(null);

  useEffect(() => {
    api.DiscardScanned().catch(() => {});
    return () => void api.DiscardScanned().catch(() => {});
  }, []);

  const run = async (job: () => Promise<ScanResult>) => {
    if (busy) return;
    setBusy(true);
    setError('');
    try {
      setScan(await job());
      setStep('review');
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  };

  const scanImages = (files: File[]) => {
    const images = files.filter((f) => f.type.startsWith('image/'));
    if (!images.length) return setError('Drop an image that contains a QR code');
    return run(async () => {
      let last: ScanResult | undefined;
      for (const f of images) last = await api.ScanImage(await toBase64(f));
      return last!;
    });
  };

  useWindowEvent('paste', (e) => {
    if (step === 'manual' || step === 'camera') return;
    const files = [...(e.clipboardData?.files ?? [])];
    const text = e.clipboardData?.getData('text/plain').trim();
    if (files.length) scanImages(files);
    else if (text) run(() => api.ScanText(text));
    else return;
    e.preventDefault();
  });

  const back = () => {
    setError('');
    setStep('choose');
  };

  return (
    <Modal
      heading={
        { choose: 'New account', camera: 'Scan with camera', manual: 'Enter setup key', review: 'Add accounts' }[step]
      }
      onClose={onClose}
      className="modal-add"
    >
      {step === 'choose' && (
        <div
          className={dragging ? 'modal-body dragging' : 'modal-body'}
          onDragOver={() => setDragging(true)}
          onDragLeave={(e) => !e.currentTarget.contains(e.relatedTarget as Node) && setDragging(false)}
          onDrop={(e) => {
            setDragging(false);
            scanImages([...e.dataTransfer.files]);
          }}
        >
          <div className="options">
            <Option
              icon={<ScanQrCode size={20} />}
              name="Scan QR code on screen"
              text="Finds the code on any of your monitors"
              busy={busy}
              onClick={() => run(api.ScanScreen)}
            />
            <Option
              icon={<Camera size={20} />}
              name="Scan with camera"
              text="Point your phone or a printed code at your webcam"
              onClick={() => setStep('camera')}
            />
            <Option
              icon={<ImageUp size={20} />}
              name="Use an image"
              text="Choose a file, drop it here, or paste with Ctrl+V"
              onClick={() => file.current?.click()}
            />
            <Option
              icon={<Keyboard size={20} />}
              name="Enter setup key"
              text="Type or paste the key shown below the QR code"
              onClick={() => setStep('manual')}
            />
          </div>
          <input
            ref={file}
            type="file"
            accept="image/*"
            multiple
            hidden
            onChange={(e) => {
              const files = [...(e.target.files ?? [])];
              e.target.value = '';
              if (files.length) scanImages(files);
            }}
          />
          {error && <p className="field-error" role="alert">{error}</p>}
          <div className="callout">
            <MonitorSmartphone size={18} aria-hidden />
            <p>
              <strong>Moving from your phone?</strong> In Google Authenticator open the menu, choose{' '}
              <em>Transfer accounts → Export accounts</em>, then hold the QR code up to your webcam.
              All accounts are added at once.
            </p>
          </div>
        </div>
      )}
      {step === 'camera' && (
        <CameraScan
          onBack={back}
          onDone={(r) => {
            setScan(r);
            setStep('review');
          }}
        />
      )}
      {step === 'manual' && <ManualForm onBack={back} onAdded={onAdded} />}
      {step === 'review' && scan && <Review scan={scan} onBack={back} onAdded={onAdded} />}
    </Modal>
  );
}

function Option(p: { icon: ReactNode; name: string; text: string; busy?: boolean; onClick: () => void }) {
  return (
    <button type="button" className="option" disabled={p.busy} onClick={p.onClick}>
      <span className="option-icon">{p.busy ? <span className="spinner" /> : p.icon}</span>
      <span className="option-text">
        <strong>{p.name}</strong>
        <span>{p.text}</span>
      </span>
      <ChevronRight size={16} className="option-arrow" aria-hidden />
    </button>
  );
}

const incomplete = (r: ScanResult) => r.batchSize > 1 && r.batchGot < r.batchSize;

function CameraScan({ onBack, onDone }: { onBack: () => void; onDone: (r: ScanResult) => void }) {
  const video = useRef<HTMLVideoElement>(null);
  const [error, setError] = useState('');
  const [ready, setReady] = useState(false);
  const [cameras, setCameras] = useState<MediaDeviceInfo[]>([]);
  const [camera, setCamera] = useState('');
  const [partial, setPartial] = useState<ScanResult>();
  const done = useRef(onDone);
  useEffect(() => {
    done.current = onDone;
  });

  useEffect(() => {
    let stopped = false;
    let stream: MediaStream | undefined;
    setReady(false);
    setError('');
    (async () => {
      try {
        stream = await navigator.mediaDevices.getUserMedia({
          audio: false,
          video: {
            deviceId: camera ? { exact: camera } : undefined,
            width: { ideal: 1280 },
            height: { ideal: 960 },
          },
        });
        if (stopped) return stream.getTracks().forEach((t) => t.stop());
        const el = video.current!;
        el.srcObject = stream;
        await el.play();
        setReady(true);
        const devices = await navigator.mediaDevices.enumerateDevices();
        if (!stopped) setCameras(devices.filter((d) => d.kind === 'videoinput'));

        const canvas = document.createElement('canvas');
        const ctx = canvas.getContext('2d', { willReadFrequently: true })!;
        while (!stopped) {
          if (el.videoWidth) {
            const scale = Math.min(1, 1280 / el.videoWidth);
            canvas.width = el.videoWidth * scale;
            canvas.height = el.videoHeight * scale;
            ctx.drawImage(el, 0, 0, canvas.width, canvas.height);
            const blob = await new Promise<Blob | null>((r) => canvas.toBlob(r, 'image/jpeg', 0.9));
            if (blob && !stopped) {
              const result = await api.ScanFrame(await toBase64(blob));
              if (stopped) return;
              if (result.found) {
                if (!incomplete(result)) return done.current(result);
                setPartial(result);
              }
            }
          }
          await new Promise((r) => setTimeout(r, 80));
        }
      } catch (e) {
        if (stopped) return;
        const name = e instanceof DOMException ? e.name : '';
        setError(
          name === 'NotFoundError' || name === 'OverconstrainedError'
            ? 'No camera found. Connect one, or use another way to add the account.'
            : name === 'NotAllowedError'
              ? 'Windows is blocking the camera. Allow desktop apps under Settings → Privacy & security → Camera.'
              : name === 'NotReadableError'
                ? 'The camera is being used by another program.'
                : errorText(e),
        );
      }
    })();
    return () => {
      stopped = true;
      stream?.getTracks().forEach((t) => t.stop());
    };
  }, [camera]);

  return (
    <div className="modal-body">
      <div className="viewfinder">
        {/* biome-ignore lint: a live preview has no captions */}
        <video ref={video} muted playsInline />
        {ready && !error && <span className="viewfinder-frame" aria-hidden />}
        {!ready && !error && <span className="spinner" />}
        {error && <p role="alert">{error}</p>}
      </div>
      <p className="scan-status" role="status">
        {partial ? (
          <>
            <strong>
              Code {partial.batchGot} of {partial.batchSize} scanned.
            </strong>{' '}
            Tap “Next” on your phone and show the next one.
          </>
        ) : (
          'Hold the QR code steady so it fills the frame. Turn up your phone’s brightness if it isn’t detected.'
        )}
      </p>
      <footer className="modal-foot">
        <Button variant="ghost" onClick={onBack}>
          Back
        </Button>
        <span className="spacer" />
        {cameras.length > 1 && (
          <select
            className="select"
            aria-label="Camera"
            value={camera || cameras[0].deviceId}
            onChange={(e) => setCamera(e.target.value)}
          >
            {cameras.map((c, i) => (
              <option key={c.deviceId} value={c.deviceId}>
                {c.label || `Camera ${i + 1}`}
              </option>
            ))}
          </select>
        )}
        {partial && (
          <Button variant="primary" onClick={() => onDone(partial)}>
            Continue with {partial.accounts.length}
          </Button>
        )}
      </footer>
    </div>
  );
}

function Review({
  scan,
  onBack,
  onAdded,
}: {
  scan: ScanResult;
  onBack: () => void;
  onAdded: (ids: string[]) => void;
}) {
  const [chosen, setChosen] = useState(
    () => new Set(scan.accounts.filter((a) => !a.duplicate).map((a) => a.key)),
  );
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const toggle = (key: string) => {
    const next = new Set(chosen);
    if (!next.delete(key)) next.add(key);
    setChosen(next);
  };

  const add = async () => {
    setBusy(true);
    try {
      onAdded(await api.AddScanned([...chosen]));
    } catch (e) {
      setError(errorText(e));
      setBusy(false);
    }
  };

  return (
    <div className="modal-body">
      <div className="review">
        {scan.accounts.map((a) => (
          <label key={a.key} className="review-row">
            <input type="checkbox" checked={chosen.has(a.key)} onChange={() => toggle(a.key)} />
            <AccountIcon account={a} />
            <span className="review-name">
              <strong>{title(a) || 'Unnamed account'}</strong>
              <span>{subtitle(a)}</span>
            </span>
            {a.duplicate && <span className="muted">Already added</span>}
          </label>
        ))}
      </div>
      {incomplete(scan) && (
        <p className="field-hint">
          This is code {scan.batchGot} of {scan.batchSize} from your export. Go back to scan the rest
          first, or add these now.
        </p>
      )}
      {scan.skipped > 0 && (
        <p className="field-hint">
          {scan.skipped === 1 ? 'One account was' : `${scan.skipped} accounts were`} skipped because
          Latch doesn’t support their format. Keep them on your phone.
        </p>
      )}
      {error && <p className="field-error" role="alert">{error}</p>}
      <footer className="modal-foot">
        <Button variant="ghost" onClick={onBack}>
          Scan more
        </Button>
        <span className="spacer" />
        <Button variant="primary" disabled={!chosen.size} busy={busy} onClick={add} autoFocus>
          {chosen.size === 1 ? 'Add account' : `Add ${chosen.size} accounts`}
        </Button>
      </footer>
    </div>
  );
}

function ManualForm({ onBack, onAdded }: { onBack: () => void; onAdded: (ids: string[]) => void }) {
  const [form, setForm] = useState({
    issuer: '',
    account: '',
    secret: '',
    type: 'totp',
    algorithm: 'SHA1',
    digits: '6',
    period: '30',
    counter: '0',
  });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const set = useCallback(
    (key: keyof typeof form) => (e: { target: { value: string } }) => {
      setError('');
      setForm((f) => ({ ...f, [key]: e.target.value }));
    },
    [],
  );

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (busy) return;
    setBusy(true);
    try {
      const id = await api.AddManual({
        ...form,
        digits: Number(form.digits),
        period: Number(form.period),
        counter: Number(form.counter),
      });
      onAdded([id]);
    } catch (err) {
      setError(errorText(err));
      setBusy(false);
    }
  };

  return (
    <form className="modal-body" onSubmit={submit}>
      <Field label="Service" placeholder="GitHub" value={form.issuer} onChange={set('issuer')} autoFocus maxLength={120} />
      <Field label="Account" placeholder="you@example.com" value={form.account} onChange={set('account')} maxLength={120} />
      <Field
        label="Setup key"
        placeholder="JBSW Y3DP EHPK 3PXP"
        className="input mono"
        value={form.secret}
        onChange={set('secret')}
        error={error}
        hint="Often behind a “Can’t scan the code?” link. Spaces don’t matter."
      />
      <details className="advanced">
        <summary>
          <ChevronRight size={14} aria-hidden /> Advanced
        </summary>
        <div className="advanced-grid">
          <label>
            Type
            <select className="select" value={form.type} onChange={set('type')}>
              <option value="totp">Time-based</option>
              <option value="hotp">Counter-based</option>
            </select>
          </label>
          <label>
            Algorithm
            <select className="select" value={form.algorithm} onChange={set('algorithm')}>
              <option value="SHA1">SHA-1 (standard)</option>
              <option value="SHA256">SHA-256</option>
              <option value="SHA512">SHA-512</option>
            </select>
          </label>
          <label>
            Digits
            <select className="select" value={form.digits} onChange={set('digits')}>
              <option>6</option>
              <option>7</option>
              <option>8</option>
            </select>
          </label>
          {form.type === 'totp' ? (
            <label>
              Period (seconds)
              <input className="input" type="number" autoComplete="off" min={1} max={3600} required value={form.period} onChange={set('period')} />
            </label>
          ) : (
            <label>
              Counter
              <input className="input" type="number" autoComplete="off" min={0} max={Number.MAX_SAFE_INTEGER} required value={form.counter} onChange={set('counter')} />
            </label>
          )}
        </div>
      </details>
      <footer className="modal-foot">
        <Button variant="ghost" onClick={onBack}>
          Back
        </Button>
        <span className="spacer" />
        <Button
          type="submit"
          variant="primary"
          busy={busy}
          disabled={!form.secret.trim() || !(form.issuer.trim() || form.account.trim())}
        >
          Add account
        </Button>
      </footer>
    </form>
  );
}
