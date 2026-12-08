import { useId, useMemo } from 'preact/hooks';

import { useNodeNames, useRemoveDevice, useUserDevices } from '../api/queries';
import type { Device } from '../api/types';
import { failureText } from './dialog';
import { RowButton } from './row-button';
import { Ago } from './user-card';
import './devices.css';

/** One device: its name, the node it last used, when, and Remove (no confirmation: it can connect again). */
function DeviceRow({
  userId,
  device,
  nodeName,
}: {
  userId: string;
  device: Device;
  nodeName: string | undefined;
}) {
  const remove = useRemoveDevice(userId);
  const name = device.name || device.id.slice(0, 8);
  return (
    <li class="device">
      <span class="device-who">
        <span class="device-name">{name}</span>
        <span class="device-node">{nodeName ?? '–'}</span>
      </span>
      <span class="device-seen">
        <Ago at={device.last_seen} />
      </span>
      <RowButton
        icon="remove"
        title="Remove"
        label={`Remove ${name}`}
        disabled={remove.isPending}
        onClick={() => remove.mutate(device.id)}
      />
      {remove.error && <p class="device-error">{failureText(remove.error)}</p>}
    </li>
  );
}

/** The devices that have connected with the user's key, in the order they first did. */
export function Devices({ userId }: { userId: string }) {
  const query = useUserDevices(userId);
  const devices = query.data;
  const namePairs = useNodeNames().data;
  const nodeNames = useMemo(() => new Map(namePairs), [namePairs]);
  const titleId = useId();
  return (
    <section class="user-devices">
      <h3 id={titleId} class="user-devices-title">
        Devices
      </h3>
      {query.error ? (
        <p class="user-devices-none">{failureText(query.error)}</p>
      ) : devices?.length === 0 ? (
        <p class="user-devices-none">None yet</p>
      ) : (
        <ul aria-labelledby={titleId} aria-busy={devices === undefined}>
          {devices?.map((device) => (
            <DeviceRow
              key={device.id}
              userId={userId}
              device={device}
              nodeName={nodeNames.get(device.last_node)}
            />
          ))}
        </ul>
      )}
    </section>
  );
}
