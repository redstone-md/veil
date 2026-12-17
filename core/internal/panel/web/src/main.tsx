import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';

import './index.css';
import { App } from './app/app';
import { i18nReady } from './shared/i18n';

const root = document.getElementById('app');
if (!root) {
  throw new Error('index.html is missing the #app element');
}
// The first paint is already in the operator's language.
void i18nReady.then(() =>
  createRoot(root).render(
    <StrictMode>
      <App />
    </StrictMode>,
  ),
);
