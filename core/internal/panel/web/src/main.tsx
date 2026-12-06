import { render } from 'preact';

// Shared styles first, so component styles that follow can refine them.
import './styles/tokens.css';
import './styles/controls.css';
import { App } from './app';

const root = document.getElementById('app');
if (!root) {
  throw new Error('index.html is missing the #app element');
}
render(<App />, root);
