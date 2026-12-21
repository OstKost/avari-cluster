import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import '../../../design-system/package/index.css';
import '@avari/ui-react/style.css';
import './app.css';
import { App } from './App';
import { IconSprite } from '@avari/ui-react';

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <IconSprite />
    <App />
  </StrictMode>,
);
