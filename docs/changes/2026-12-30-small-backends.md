# A backend starts with 16 processors at most, and without huge pages

**A changed default.** Nothing stops working. A backend that computes on many
processors at once, or on a heap of hundreds of megabytes, may want to ask for
what it had.

## What changed

- On a server with **more than 16 processors** a sandboxed Go backend starts
  with `GOMAXPROCS=16`. It ran on all of them.
- A sandboxed backend gets **no transparent huge pages it didn't ask for**. Where
  the system gives them to everybody (Debian does, Ubuntu doesn't), every program
  took 2 MB of memory where it wrote a few bytes.

A small Go backend holds 1.6 MB of its own instead of 4.6 to 6.4 on four
processors, and 1.7 instead of 15 on 192. Requests take the same time.

Unchanged: backends in a VM, tiles with containers (`cap:containers`) or a GPU,
Node and Python backends' processors, terminals, tile sandboxes, builds, an
xbind without `--isolate`.

## Who's affected

- Go tiles that keep more than 16 processors busy at once, on a server that has
  more: they take longer for the same work.
- Programs of any kind whose heap is large. In a heap of 600 MB a look-up took
  8 % longer, and filling 4 GB five times as long.
- Before Linux 6.18, where the system gives huge pages to everybody: a program
  that asks for them itself (`madvise`) gets none either.

## How to migrate

First thing in the backend's `main`, where it matters:

```go
runtime.GOMAXPROCS(runtime.NumCPU())                 // every processor of the server
_ = unix.Prctl(unix.PR_SET_THP_DISABLE, 0, 0, 0, 0) // huge pages as the system gives them (golang.org/x/sys/unix)
```

In other languages the second one is the same system call,
`prctl(41, 0, 0, 0, 0)`. Programs the backend starts have what it has.

## Why

There is a backend for each tile and one for each person who uses a tile that
keeps people apart. What each of them holds without using it decides how many
fit on a server.
