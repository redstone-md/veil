import { memo } from 'preact/compat';

import { isJoined, useGroupOptions, useMoveNode, useNewJoinCommand } from '../api/queries';
import type { JoinedNode, Node, Transport, WaitingNode } from '../api/types';
import { useClock } from '../lib/clock';
import { formatBytes, formatSpan, rateParts } from '../lib/format';
import { isOlder } from '../lib/version';
import { useUi } from '../state/ui';
import { failureText } from './dialog';
import { LiveNumber } from './live-number';
import { Picker } from './picker';
import { RowButton } from './row-button';
import { Status, type Tone } from './status';

/** An empty value. */
function Dash() {
  return <span class="dim">–</span>;
}

/** A caption that reads the clock itself, so time passing re-renders only it. */
function ClockNote({ text }: { text: (now: number) => string }) {
  return <small class="note">{useClock(text)}</small>;
}

const HEALTH: Record<Node['state'], { label: string; tone: Tone }> = {
  online: { label: 'Online', tone: 'ok' },
  offline: { label: 'Offline', tone: 'bad' },
  waiting: { label: 'Waiting for first connection', tone: 'off' },
};

/** The port of a listen address (":443", "0.0.0.0:443"). */
const portOf = (addr: string) => addr.slice(addr.lastIndexOf(':') + 1);

/** Where the node is: the host it announces, else the address it polls from. */
function hostOf(node: JoinedNode): string {
  return (
    node.info?.public_host || node.remote_addr.slice(0, node.remote_addr.lastIndexOf(':')) || '–'
  );
}

function Transports({ list }: { list: readonly Transport[] }) {
  return (
    <div class="cell tports" role="cell">
      {list.map((t) => (
        <span key={`${t.type} ${t.addr}`}>
          <b>{t.type}</b> {portOf(t.addr)}
        </span>
      ))}
    </div>
  );
}

/**
 * A joined node's group, changed in place. While a move is on its way it
 * shows the new group; a refused move says why under it.
 */
function GroupCell({ node }: { node: JoinedNode }) {
  const groups = useGroupOptions().data ?? [];
  const move = useMoveNode();
  const value = move.isPending ? move.variables.group_id : node.group_id;
  return (
    <div class="cell grp" role="cell" data-k="Group">
      <Picker
        quiet
        label={`Group of ${node.name}`}
        value={value}
        options={groups}
        disabled={move.isPending}
        onPick={(group_id) => move.mutate({ id: node.id, group_id })}
      />
      {move.error && <small class="note bad">{failureText(move.error)}</small>}
    </div>
  );
}

/** A waiting node's group, as text: the API moves a node only once it has joined. */
function GroupName({ id }: { id: string }) {
  const name = useGroupOptions().data?.find((g) => g.value === id)?.label;
  return (
    <div class="cell grp" role="cell" data-k="Group">
      {name ?? <Dash />}
    </div>
  );
}

function RemoveButton({ node }: { node: Node }) {
  const openDialog = useUi((s) => s.openDialog);
  return (
    <RowButton
      icon="remove"
      title="Remove"
      label={`Remove ${node.name}`}
      onClick={() => openDialog({ kind: 'remove-node', node })}
    />
  );
}

/**
 * A node waiting for its first connection. "New join command" revokes its
 * token and opens Add node at step 2 with the new command; a failure shows
 * in place of the expiry.
 */
function WaitingCells({ node }: { node: WaitingNode }) {
  const openDialog = useUi((s) => s.openDialog);
  const issue = useNewJoinCommand((command) =>
    openDialog({ kind: 'add-node', issued: { ...command, name: node.name } }),
  );
  return (
    <>
      <div class="cell who" role="cell">
        <span class="row-name">{node.name}</span>
        <span class="uid">No host yet</span>
      </div>
      <GroupName id={node.group_id} />
      <div class="cell health" role="cell">
        <Status tone={HEALTH.waiting.tone}>{HEALTH.waiting.label}</Status>
        {issue.error ? (
          <small class="note bad">{failureText(issue.error)}</small>
        ) : (
          <ClockNote
            text={(now) =>
              node.expires_at > now
                ? `join token expires in ${formatSpan(node.expires_at - now)}`
                : 'join token has expired'
            }
          />
        )}
      </div>
      <div class="cell ver" role="cell">
        <Dash />
      </div>
      <div class="cell num n-s" role="cell">
        <Dash />
      </div>
      <div class="cell num n-t" role="cell">
        <Dash />
      </div>
      <div class="cell num n-u" role="cell">
        <Dash />
      </div>
      <div class="cell tports" role="cell">
        <Dash />
      </div>
      <div class="cell acts" role="cell">
        <RowButton
          icon="prompt"
          title="New join command"
          label={`New join command for ${node.name}`}
          disabled={issue.isPending}
          onClick={() => issue.mutate(node.id)}
        />
        <RemoveButton node={node} />
      </div>
    </>
  );
}

function JoinedCells({
  node,
  panelVersion,
  month,
}: {
  node: JoinedNode;
  panelVersion: string | undefined;
  month: string;
}) {
  const { label, tone } = HEALTH[node.state];
  const online = node.state === 'online';
  const info = node.info;
  const rate = rateParts(node.rate_bps);
  const since = node.last_poll ?? node.created_at;
  return (
    <>
      <div class="cell who" role="cell">
        <span class="row-name">{node.name}</span>
        <span class="uid">{hostOf(node)}</span>
      </div>
      <GroupCell node={node} />
      <div class="cell health" role="cell">
        <Status tone={tone}>{label}</Status>
        <ClockNote
          text={(now) =>
            online
              ? `polled ${formatSpan(Math.max(0, now - since))} ago`
              : `for ${formatSpan(Math.max(0, now - since))}`
          }
        />
      </div>
      <div class="cell ver" role="cell" data-k="Version">
        {info ? <span>{info.version}</span> : <Dash />}
        {info && panelVersion && isOlder(info.version, panelVersion) && (
          <small class="note warn">older than the panel</small>
        )}
      </div>
      <div class="cell num n-s" role="cell" data-k="Sessions">
        {online && info ? <LiveNumber text={String(info.sessions)} /> : <Dash />}
      </div>
      <div class="cell num n-t" role="cell" data-k="Throughput">
        {online ? (
          <>
            <LiveNumber text={rate.value} /> <span class="unit-s">{rate.unit}</span>
          </>
        ) : (
          <Dash />
        )}
      </div>
      <div class="cell num n-u" role="cell" data-k={month}>
        {formatBytes(node.used_month)}
      </div>
      {info ? (
        <Transports list={info.transports} />
      ) : (
        <div class="cell tports" role="cell">
          <Dash />
        </div>
      )}
      <div class="cell acts" role="cell">
        <RemoveButton node={node} />
      </div>
    </>
  );
}

type Props = {
  node: Node;
  /** The panel's version, to flag nodes that run an older release. */
  panelVersion: string | undefined;
  /** The month usage is counted in, the label of the usage figure on a phone. */
  month: string;
};

/**
 * One node: a table row on wide screens and a card below 900px (CSS only).
 * Memoised: a refetch re-renders only the rows whose node changed.
 */
export const NodeRow = memo(function NodeRow({ node, panelVersion, month }: Props) {
  return (
    <div class={`row node is-${node.state}`} role="row">
      {isJoined(node) ? (
        <JoinedCells node={node} panelVersion={panelVersion} month={month} />
      ) : (
        <WaitingCells node={node} />
      )}
    </div>
  );
});
