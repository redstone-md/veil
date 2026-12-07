import type { JSX } from 'preact';
import { useState } from 'preact/hooks';

import './live-number.css';

type Shown = {
  text: string;
  /** The value before the last change; its digits cross-fade out. */
  prev?: string;
  /** Bumped on every change so changed digits remount and replay. */
  version: number;
  /** 1 when the value went up, -1 when it went down. */
  dir: 1 | -1;
};

/**
 * A figure that updates in place: only the digits that changed cross-fade,
 * rising when the value went up and falling when it went down (transitions-dev
 * "number subtle change"). Screen readers get the plain value. Meant for
 * ASCII figures: digits are compared position by position.
 */
export function LiveNumber({ text }: { text: string }) {
  const [shown, setShown] = useState<Shown>({ text, version: 0, dir: 1 });
  if (shown.text !== text) {
    // Derived from the previous render, so it is stored during render, not in an effect.
    setShown({
      text,
      prev: shown.text,
      version: shown.version + 1,
      dir: Number.parseFloat(text) >= Number.parseFloat(shown.text) ? 1 : -1,
    });
  }

  const { prev, version } = shown;
  const sameLength = prev !== undefined && prev.length === shown.text.length;
  // Unchanged digits stay together in one run (so they keep their kerning);
  // each changed digit gets a slot keyed by version, so it remounts and replays.
  const parts: JSX.Element[] = [];
  let run = '';
  shown.text.split('').forEach((ch, i) => {
    if (prev === undefined || (sameLength && prev[i] === ch)) {
      run += ch;
      return;
    }
    if (run) parts.push(<span key={`r${i - run.length}`}>{run}</span>);
    run = '';
    parts.push(
      <span key={`s${version}-${i}`} class="t-subtle-slot">
        {sameLength && <span class="t-subtle-old">{prev[i]}</span>}
        <span class="t-subtle-new">{ch}</span>
      </span>,
    );
  });
  if (run) parts.push(<span key={`r${shown.text.length - run.length}`}>{run}</span>);

  return (
    <span>
      <span class="sr-only">{text}</span>
      <span
        class="t-subtle-number is-animating"
        style={{ '--subtle-dir': shown.dir }}
        aria-hidden="true"
      >
        {parts}
      </span>
    </span>
  );
}
