# ADR-0008: The panel stores in SQLite or PostgreSQL, and replicas elect a leader

**Status:** Accepted
**Date:** 2026-12-17
**Deciders:** Rxflex

## Context

The panel kept everything in one SQLite file through a pure-Go driver.
That is the right default for a single server: one binary, no service to
run, nothing to configure. A fleet operator wants more: the panel must
survive the loss of its host, which means several panel processes behind
a load balancer sharing one database. SQLite cannot be shared between
hosts, and parts of the panel lived in process memory (admin sessions,
the background loops) on the assumption that there is one panel.

## Decision

- `--db` takes either a file path (SQLite, unchanged and the default) or
  a `postgres://` / `postgresql://` URL. `VEIL_PANEL_DB` sets it from the
  environment so a password stays out of the process list. PostgreSQL is
  reached through `github.com/jackc/pgx/v5` in its `database/sql` mode;
  the binary stays CGO-free.
- The store's SQL is written once, portably, with `?` placeholders. A
  small `dialect` struct does what portable SQL cannot: it numbers the
  placeholders (`$1`) for PostgreSQL, passes Go booleans as 0/1 (flags
  are integers in both schemas), recognises a unique violation and sets
  how write transactions are isolated. SQLite-only functions were
  replaced: two-argument `MIN`/`MAX` by `CASE` or Go, `group_concat` by
  `string_agg` (SQLite 3.44+), `INSERT OR IGNORE/REPLACE` by
  `ON CONFLICT`.
- Each driver has its own migration list with its own version numbers.
  PostgreSQL v1 is the whole schema as SQLite has it at v12; a later
  change is appended to both lists. A test compares the two schemas'
  tables, columns and seeded keys. Replicas starting at once migrate one
  at a time under an advisory lock.
- Write transactions on PostgreSQL run SERIALIZABLE and are retried, up
  to ten times with a short random backoff, on a serialization failure or
  deadlock. This keeps the guarantees the store had from SQLite's single
  writer (the revision counter, usage read-modify-write, join token
  redemption, outbox watermarks) without auditing every statement for a
  row lock. Transaction bodies reset what they return, so a retry starts
  clean.
- Admin sessions move to an `admin_sessions` table holding the SHA-256 of
  the cookie token, on both drivers, so any replica accepts a session
  another opened, and a restart signs nobody out.
- Work that must run once (maintenance, the notification dispatcher and
  its condition checks, the per-minute rate samples, scheduled backups)
  runs on the leader only. The leader holds a session advisory lock on a
  dedicated connection, keyed by the panel's schema so two panels in
  separate schemas of one database do not block each other, and pings it
  every 5 seconds; followers try to take the lock every 5 seconds. A
  leader whose connection fails stops the work. That connection sets
  `idle_session_timeout` to a 15-second lease, which the pings keep from
  expiring, and TCP keepalives with `tcp_user_timeout` that drop a dead
  peer within about 20 seconds; a setting the server lacks
  (`idle_session_timeout` before PostgreSQL 14) is skipped. On SQLite the
  one panel always leads.
- The notification dispatcher reads audit entries above a watermark.
  PostgreSQL numbers an entry at insert but shows it at commit, so a
  later entry can be visible before an earlier one. Audit writes take an
  advisory lock shared for their transaction and the reader takes it
  exclusively before it reads, so it waits out the writes in flight and
  no entry is numbered below what it has already passed. Like the leader
  lock, it is keyed by the panel's schema.
- Per replica, by design: the login rate limiter and failure pacing, the
  overview's two-minute throughput chart (each replica samples the shared
  node rows, so the charts agree), the Prometheus counters of the
  requests that replica served, and the backup directory with the
  scheduler's last attempt. Snapshots work on both drivers: a PostgreSQL
  panel is copied into a SQLite snapshot, the same copy `migrate-db`
  makes, inside the usual archive. The leader takes the scheduled ones
  into its `--backup-dir` (`backups/` beside the key by default on
  PostgreSQL), and each replica lists and serves its own directory, so
  replicas should share one.
- `veil panel migrate-db --from <file> --to <url>` copies every table
  into a PostgreSQL database that holds no admins, users or nodes, in one
  transaction, checks each table's row count and moves the identity
  sequences past the copied IDs. It opens the SQLite source under an
  exclusive lock, so it refuses while a panel runs on the file and keeps
  one from starting during the copy, and it neither migrates nor changes
  the source: a source at another schema version than the build's is
  refused. Sealed keys are copied as they are; the replicas need the same
  `panel.key`.
- `veil panel restore --db <url>` restores a snapshot into PostgreSQL
  through the same copy. It holds the leader lock for the whole restore
  and refuses while a replica leads, before it touches the target. A
  target that holds a panel is replaced only with `--force`, after a
  snapshot of it is kept beside the key as `panel-postgres.<time>.bak`;
  the copy is one transaction, so a failed restore leaves the database
  as it was.

## Alternatives considered

- **Rewrite every query with `$n`.** Two copies of every statement, or
  PostgreSQL-only SQL that SQLite cannot run. The rebind is one function
  and the rest of the SQL is shared.
- **READ COMMITTED with `SELECT ... FOR UPDATE` at each read-then-write.**
  Fewer retries under contention, but every current and future
  transaction would need an audit for a missing lock, and a missing one
  loses usage silently. A test that two nodes' polls for one user add up
  fails under READ COMMITTED and passes under SERIALIZABLE.
- **One global advisory lock per write transaction.** Correct and simple,
  but it makes every replica's writes wait on one another for the whole
  transaction, network round trips included.
- **An ORM or a migration library.** The store is plain SQL over
  `database/sql` and already has an ordered migration list; a dialect of
  about a hundred lines covers the differences.
- **Sticky sessions at the load balancer instead of a sessions table.**
  A replica going down would sign its admins out, and the load balancer
  would need configuring for it.

## Consequences

- A single server is unchanged: same file, same flags, no new setting.
  The one visible change is that a panel restart no longer signs admins
  out.
- A PostgreSQL deployment needs PostgreSQL 13 or later (for
  `gen_random_uuid`), the same `panel.key` on every replica and, with a
  self-signed certificate, the same `panel-tls.key`.
- A leader that vanishes without closing its connection loses the lock
  after the 15-second idle lease (PostgreSQL 14 and later), or within
  about 20 seconds through TCP keepalives on 13. The lease outlasts the
  leader's own detection of a lost database (a failed ping within 10
  seconds), so a leader cut off from the database stops before another
  takes over. Should two lead at once anyway, a notification may be sent
  twice; maintenance passes are transactions and settle to the same
  state.
- A non-leader replica records audit entries and events at once, but
  notifications for them go out at the leader's next dispatch tick,
  within 5 seconds, rather than immediately.
- A schema change now means two migrations, one per driver, and the
  parity test fails until both are written.
