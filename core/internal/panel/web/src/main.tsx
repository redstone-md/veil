import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';

import './index.css';
import { App } from './app/app';

const root = document.getElementById('app');
if (!root) {
  throw new Error('index.html is missing the #app element');
}
createRoot(root).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
