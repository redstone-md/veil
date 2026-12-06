// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package transport

// The outer TCP connection of a session is tuned the same on both
// ends, by tuneConn: the server's accepted connections (Listen) and
// the client's dialed ones (NewDialer).
//
// notSentLowat caps the data a socket holds that the network has not
// yet taken (TCP_NOTSENT_LOWAT, Linux and darwin). One connection
// carries a whole session, so everything queued in the kernel delays
// every stream behind it: at the default, up to the 4 MiB send buffer,
// a ping waited 300 ms behind a download. Data in flight does not
// count against it, so it leaves throughput alone; the session's own
// queue (maxPendingWrite) holds the rest.
const notSentLowat = 128 << 10
