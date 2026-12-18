# ADR-0007: Node profiles apply by rebinding listeners in the running node

**Status:** Accepted
**Date:** 2026-12-16
**Deciders:** Rxflex

## Context

A fleet operator wants to change transports, listen ports, Reality's
camouflage target, the WSS path and deny lists on many nodes from the
panel instead of editing YAML on each host. Nodes only poll the panel;
the panel never connects to them, so a profile can only arrive in a poll
answer. A node must keep working with its YAML alone, and a bad profile
must never take a node off the air or cut it off from its panel.

## Decision

- A profile is `nodeprofile.Settings`: transports (`quic`, `wss`,
  `reality` with listen, path, target SNI and target address) and the
  deny lists. Keys, file paths, certificates, the panel credential,
  bridge upstreams, tunnel listeners, `allow_private_targets` and
  `public_host` are not part of it. The panel validates a profile with
  `Settings.Validate`; the node runs the same checks and then the
  server's own through `nodeprofile.Apply`.
- Reality splices every unauthenticated probe to its target, so a
  profile's target must be a public address. `Validate` refuses a target
  address that is not (private, loopback, link-local, carrier-grade NAT
  or otherwise not global unicast). The node resolves a new profile's
  target names, the SNI on port 443 included, before it takes the
  profile and refuses one that leads to such an address, and the
  listeners a profile supplies dial through the same check on every
  splice, so a name repointed later cannot reach node-local services.
  Targets from the YAML are unrestricted: pointing Reality at a local web
  server is a valid setup there, and the operator owns the host.
- The node merges the profile over its YAML in memory. The YAML file is
  never rewritten. The profile, the revision that failed, the drain flag
  and pending command results live in `node-state.json` beside the panel
  credential, so the profile also applies at the next start before the
  panel answers. A stored profile that an edited YAML no longer takes is
  reported failed as soon as the node starts, and the node runs its
  YAML. The state records the node ID it was kept for and is dropped
  whenever the node's credential names another node (a move to another
  panel, or joining again after removal), so a drain or profile from one
  panel never outlives the node's place there.
- Applying means rebuilding the listeners inside the running process:
  the old listeners close, their sessions end, and the new ones bind.
  Users, the panel agent and bridge upstreams keep running. If a profile
  listener fails to bind, the node binds its YAML again and reports the
  error; that revision is not retried until the panel sends another.
  A revision that fails the node's checks changes nothing: the node
  keeps running, and restarts with, the profile it had.
- The node reports the profile ID and revision it runs, or the failed
  one with the error, in every poll. The console compares it with the
  assigned revision and shows applied, pending, failed or unsupported.
- Remote restart re-executes the binary with the same arguments and
  environment (`execve`), so the PID stays and systemd, Docker and a
  shell keep the process. Where a process cannot replace itself
  (Windows), the node does not offer restart or update.

## Alternatives considered

- **Write an override YAML and restart the process.** Simpler in the
  node, but every profile change would drop the embedded panel of
  `veil serve --panel` and rely on the service manager restarting the
  process; a profile that fails to bind would crash-loop the node unless
  startup also learned to fall back. Rebinding in process gives the same
  result with a fallback that needs no restart.
- **Rebind only the listeners that changed.** Keeps more sessions alive,
  but two listeners on one port (a port moving between transports)
  cannot bind before the old one closes, and the deny policy is sent in
  every handshake. Rebuilding the whole set keeps one code path.
- **Exit with a code systemd restarts.** Works only under a unit with
  `Restart=always` or a restart policy in Docker; a node started by hand
  would stop. Re-exec needs neither.

## Consequences

- Applying a profile ends the node's sessions; clients reconnect within
  seconds to the new listeners.
- A profile cannot lock a node out of its panel: the node reaches the
  panel with outbound polls that no listener setting affects, and a
  profile that does not bind falls back to the YAML.
- The YAML stays the source of truth for everything a profile does not
  name. Removing the profile from a node brings its YAML transports back.
- A node on an older release ignores profiles and commands; the console
  shows its profile as unsupported and refuses to queue commands for it.
