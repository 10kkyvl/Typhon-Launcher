# Typhon patches to anacrolix/torrent v1.61.0

This directory is github.com/anacrolix/torrent v1.61.0 as published in the Go
module cache, wired in through the `replace` directive in the launcher's go.mod.
It is licensed under the Mozilla Public License 2.0 (see LICENSE). Only the
files listed below differ from the release. Two changes are backports of
upstream commits that are in master but in no tagged release yet; one is a
local fix that upstream master does not have (checked 2026-12-13).

| File | Upstream commit | What it fixes |
|---|---|---|
| peer-conn-msg-writer.go, peer-conn-msg-writer_test.go | aa71e8d2 (#1078, fixes #1070) | The peer writer took its wakeup channel after `fillWriteBuffer` released the client lock, so a `tickleWriter` landing in between was lost and the writer slept until its keep-alive timer, a minute by default. |
| peer-conn-msg-writer.go, peer-conn-msg-writer_test.go | 70072f1a (#1071) | The keep-alive timer was rearmed only after a write. Once it fired while the connection was not useful, nothing rearmed it, and a lost wakeup could park the writer for good. |
| client.go, webseed_timer_test.go | none (local) | `init` assigned `webseedRequestTimer` outside the client lock, while the timer's function reads the field under it. For a client nobody locked again within the timer's five seconds, nothing ordered the read after the assignment: a data race by the memory model, reported by the race detector in any test that kept such a client that long. The assignment is made under the lock. |

Drop this directory and the `replace` line once a tagged release contains both
backported commits and the timer assignment is ordered upstream; until then
carry the local fix over to the next version.
