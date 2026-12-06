import { render } from 'preact';

import { App } from './app';
import './styles/tokens.css';
import './styles/controls.css';

const root = document.getElementById('app');
if (!root) {
  throw new Error('index.html is missing the #app element');
}
render(<App />, root);
