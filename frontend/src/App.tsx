import { useCallback, useEffect, useState } from 'react';
import {
  EventsOn,
  WindowSetDarkTheme,
  WindowSetLightTheme,
  WindowSetSystemDefaultTheme,
} from '../wailsjs/runtime/runtime';
import { api, errorText, type Prefs, type State } from './api';
import { LockScreen, SetupScreen } from './Gate';
import { Workspace } from './Workspace';

function applyTheme(theme: string) {
  if (theme === 'system') delete document.documentElement.dataset.theme;
  else document.documentElement.dataset.theme = theme;
}

export function App() {
  const [state, setState] = useState<State>();
  const [prefs, setPrefs] = useState<Prefs>();
  const [error, setError] = useState('');

  const refresh = useCallback(
    () =>
      api
        .GetState()
        .then(setState)
        .catch((e) => setError(errorText(e))),
    [],
  );

  useEffect(() => {
    api.GetPrefs().then((p) => {
      applyTheme(p.theme);
      setPrefs(p);
    });
    refresh();
    return EventsOn('vault:locked', refresh);
  }, [refresh]);

  const savePrefs = useCallback(async (next: Prefs) => {
    await api.SetPrefs(next);
    applyTheme(next.theme);
    if (next.theme === 'dark') WindowSetDarkTheme();
    else if (next.theme === 'light') WindowSetLightTheme();
    else WindowSetSystemDefaultTheme();
    setPrefs(next);
  }, []);

  if (error) return <div className="gate"><p className="field-error">{error}</p></div>;
  if (!state || !prefs) return null;
  if (state.phase === 'new') return <SetupScreen state={state} onDone={refresh} />;
  if (state.phase === 'locked') return <LockScreen state={state} onDone={refresh} />;
  // Unmounting the workspace on lock drops every code and name from the UI.
  return <Workspace state={state} prefs={prefs} savePrefs={savePrefs} />;
}
