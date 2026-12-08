import { useNodes, useVersion } from '../api/queries';
import type { Node, Version } from '../api/types';
import { NodeRow } from '../components/node-row';
import { StaleNotice } from '../components/stale-notice';
import { useClock } from '../lib/clock';
import { formatDate, monthName } from '../lib/format';
import { useUi } from '../state/ui';
import '../styles/table.css';
import '../styles/info.css';
import '../components/nodes.css';

const SKELETON_ROWS = 3;
/** The cells a loading row fills, by their class. */
const SKELETON_CELLS = [
  'who',
  'grp',
  'health',
  'ver',
  'num n-s',
  'num n-t',
  'num n-u',
  'tports',
] as const;
function Head({ month }: { month: string }) {
  const columns = [
    ['Node', ''],
    ['Groups', ''],
    ['Health', ''],
    ['Version', ''],
    ['Sessions', 'num'],
    ['Throughput', 'num'],
    [`Usage in ${month}`, 'num'],
    ['Transports', ''],
  ] as const;
  return (
    <div class="row row-head" role="row">
      {columns.map(([name, align]) => (
        <div key={name} class={`cell ${align}`} role="columnheader">
          {name}
        </div>
      ))}
      <div class="cell" role="columnheader">
        <span class="sr-only">Actions</span>
      </div>
    </div>
  );
}

/** The nodes table. Rows are keyed by ID, so a refetch updates them in place. */
function NodesTable({
  nodes,
  panelVersion,
}: {
  /** Undefined while the first list is loading. */
  nodes: readonly Node[] | undefined;
  panelVersion: string | undefined;
}) {
  const month = useClock(monthName);
  return (
    <div class="table nodes" role="table" aria-label="Nodes" aria-busy={nodes === undefined}>
      <Head month={month} />
      {nodes === undefined
        ? Array.from({ length: SKELETON_ROWS }, (_, i) => (
            <div key={i} class="row node" role="row">
              {SKELETON_CELLS.map((cell) => (
                <div key={cell} class={`cell ${cell}`} role="cell">
                  <i class="skel" />
                </div>
              ))}
            </div>
          ))
        : nodes.map((node) => (
            <NodeRow key={node.id} node={node} panelVersion={panelVersion} month={month} />
          ))}
    </div>
  );
}

function EmptyNodes({ onAdd }: { onAdd: () => void }) {
  return (
    <div class="empty">
      <h2 class="empty-title">No nodes yet</h2>
      <p class="empty-text">
        A node is a Veil server that users connect through. Add one here, then run the join command
        on its host.
      </p>
      <button class="btn primary" type="button" onClick={onAdd}>
        Add node
      </button>
    </div>
  );
}

/** The build date ("2026-12-04T09:30:00Z") as a date; a dev build has none. */
function builtOn(date: string): string {
  const ms = Date.parse(date);
  return Number.isNaN(ms) ? '–' : formatDate(ms / 1000);
}

/** The panel's own build, from GET /api/version. */
function PanelInfo({ build }: { build: Version | undefined }) {
  return (
    <section class="info" aria-label="Panel">
      <h2 class="info-title">Panel</h2>
      <dl class="facts">
        <div>
          <dt>Version</dt>
          <dd>{build?.version ?? '–'}</dd>
        </div>
        <div>
          <dt>Commit</dt>
          <dd class="mono">{build?.commit ?? '–'}</dd>
        </div>
        <div>
          <dt>Built</dt>
          <dd>{build ? builtOn(build.date) : '–'}</dd>
        </div>
      </dl>
    </section>
  );
}

/**
 * Nodes: the joined nodes and those still waiting for their first
 * connection, then the panel's own build. It re-renders only when the list
 * or the panel's version change; each row re-renders only for its own node.
 */
export function Nodes() {
  const nodes = useNodes();
  const list = nodes.data;
  // Failed since the last answer, if any. Not nodes.error: a refetch with no
  // data yet clears it, so the notice would vanish on every retry.
  const stale = nodes.errorUpdatedAt > nodes.dataUpdatedAt;
  const build = useVersion().data;
  const openDialog = useUi((s) => s.openDialog);
  const addNode = () => openDialog({ kind: 'add-node' });

  return (
    <>
      <div class="toolbar">
        <h1 class="page-title">Nodes {list && <span class="count">{list.length}</span>}</h1>
        <button class="btn primary" type="button" onClick={addNode}>
          Add node
        </button>
      </div>
      {stale && (
        <StaleNotice
          since={list && Math.floor(nodes.dataUpdatedAt / 1000)}
          onRetry={nodes.refetch}
        />
      )}
      {list?.length === 0 ? (
        <EmptyNodes onAdd={addNode} />
      ) : (
        <NodesTable nodes={list} panelVersion={build?.version} />
      )}
      <PanelInfo build={build} />
    </>
  );
}
