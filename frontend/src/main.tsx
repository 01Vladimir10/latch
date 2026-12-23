import '@fontsource-variable/inter/wght.css';
import './styles.css';
import { createRoot } from 'react-dom/client';
import { App } from './App';

// Dropping a file outside a drop zone must never navigate the window to it.
for (const type of ['dragover', 'drop'] as const)
  window.addEventListener(type, (e) => e.preventDefault());

createRoot(document.getElementById('root')!).render(<App />);
