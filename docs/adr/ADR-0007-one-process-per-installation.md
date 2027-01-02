# ADR-0007: One process per installation

Status: accepted
Date: 2027-01-02

## Context

The Go architecture review of 2027-01-02 (`mentoryspaces/balun-harness`, `reviews/fastygo-admin-stack-2027-01-02.md`) found that the deployment model was never written down, while the code assumed two different models at once:

- `panel.Panel` keeps state only in process memory: upload limits (`uploadHits`, `uploadDaily`), the queue monitor (`runningJobs`, `delayedJobs`), hidden dead jobs (`dismissedDead`), scheduler runs and tenant field bookkeeping.
- Session writes were hardened for several instances at once: SQL compare-and-swap, a per-request watcher goroutine that polls the session every millisecond (`panel/session_clock.go`), a clock-based merge of concurrent writes, and tests that run two instances.

The owner decided on 2027-01-02 that Adminity follows the Majestic Monolith: one binary per installation, in its own Incus container, scaled vertically. PostgreSQL is used for durability and backups, not for horizontal scaling.

## Decision

1. **Exactly one process per installation.** A second copy of the application on the same databases is not supported.
2. **A native single-instance lock enforces it.** `appkit.Options` takes the lock at startup, before any database is opened, when the command line names a serve-type command. Every app built on `appkit` gets it: adminity (whose `internal/app.Options` delegates to `appkit.Options`), cabinet, tasks and starter.
   - **SQLite installations:** an exclusive, non-blocking OS file lock on `<data dir>/instance.lock` (`flock` on Unix, `LockFileEx` on Windows). The kernel releases it when the process exits, including after a crash or `kill -9`. The file records the holder PID for the error message.
   - **PostgreSQL installations** (any of the meta, core or auth databases is PostgreSQL): `pg_try_advisory_lock(key)` on a dedicated connection that stays open for the life of the process. PostgreSQL releases session advisory locks when the connection ends, including when the process is killed. The key is the FNV-1a 64-bit hash of `fastygo/core/instance/<database>/<app>`, read as a signed bigint, so different apps that share a database do not block each other. On refusal the error names the PostgreSQL backend PID that holds the lock.
   - No lock row is written to any database, so nothing is left behind after a crash and nothing has to be removed by hand.
   - A second process fails immediately with exit status 1 and a message such as: `adminity serve: single-instance lock file data/instance.lock is held by pid 1234: this installation runs exactly one process (see core ADR-0007); stop the running process before starting another`.
3. **Which commands take the lock.**
   - Take the lock: `serve` (also the default when no command is given), `queue:work` and `schedule:work`. These are long-running and own in-memory state.
   - Do not take the lock: short administrative commands such as `<app>:make-user`, `<app>:install`, `<app>:backup`, `adminity:disaster-backup`, `adminity:disaster-restore`, `migrate`, `schedule:run`, `list` and `help`. They must keep working while `serve` is running, for example to create an administrator.
   - Test binaries never take the lock through `Options`, because they build applications in-process. `AcquireInstanceLock` stays available for tests.

## Consequences

- In-memory state such as upload limits, the queue monitor and hidden dead jobs is authoritative only under this model. A restart still clears it; that is accepted.
- The multi-instance session machinery (SQL compare-and-swap and the two-instance tests) will be removed together with the new session store, after Laravel Go v1.0. Until then it stays in place and keeps protecting overlapping requests.
- Protection against concurrent requests inside the one process stays, and so do the `-race` tests.
- Session store redesign (own store in core over the Laravel Go contract, writes only when dirty, versioned columns for password confirmation, 2FA and impersonation) is deferred until Laravel Go v1.0.
- If the dedicated PostgreSQL lock connection drops while the process keeps running, PostgreSQL releases the lock and another process could start. The lock connection is not re-established automatically.
- The lock covers one host for SQLite (the data directory) and one PostgreSQL database for PostgreSQL. Two hosts with separate SQLite data directories are separate installations.

## Memory guard

With one process per installation, an out-of-memory kill stops the whole installation. At startup, `appkit.Options` checks `GOMEMLIMIT`. When it is not set and the process runs on Linux, it reads the cgroup v2 `memory.max` of the process cgroup and of its parents, takes the lowest limit, and sets the Go soft memory limit to about 90% of it with `debug.SetMemoryLimit`. It logs the chosen value. It does nothing when `GOMEMLIMIT` is set, when every `memory.max` is `max` or missing, or outside Linux. Test binaries skip it.

## Request body limits

Following fastygo/server ADR-0033, `appkit.Config` exposes `MaxRequestBytes` (default 1 MiB, env `ADMINITY_MAX_REQUEST_BYTES`), `MaxSnapshotBytes` (default 256 MiB, env `ADMINITY_MAX_SNAPSHOT_BYTES`) and `MaxSnapshotImports` (default 1, env `ADMINITY_MAX_SNAPSHOT_IMPORTS`). `appkit.ResolveBodyLimits` reads the same environment variables for applications that build the panel themselves, such as adminity. The panel wraps every request body except media uploads and CSV imports in `http.MaxBytesReader` with `MaxRequestBytes`, which also covers module routes. The MCP endpoint applies `MaxRequestBytes` itself. CSV imports use `MaxSnapshotBytes`, and a CSV body over that limit returns HTTP 413 `payload_too_large`. Media uploads keep their own upload limit. At most `MaxSnapshotImports` CSV imports run at once; another import is rejected before its body is read with HTTP 503, `Retry-After: 1` and `snapshot_import_busy`. A negative limit fails startup. `ADMINITY_SNAPSHOT_EXPORT_WAIT` (default 5s, `SnapshotExportWait`) is validated at startup to match fastygo/server; the panel does not mount the server snapshot export endpoint, so the wait is not applied to a panel route. The MCP handler is constructed with the configured request limit, and a construction error, such as colliding module tools, stops startup with a non-zero exit.

## Session watcher cost

Measured with `go test ./panel -run '^$' -bench BenchmarkSessionWatcher -benchtime 2s -count 3` on 2027-01-02 (linux/amd64, 8 CPUs, Intel Xeon). The benchmark mounts the panel behind the production middleware stack, including `panel.WithConcurrentSessions`, signs in, and repeats requests with the watcher on and off. `slow20ms` is a route that sleeps 20 ms, so the 1 ms ticker fires about 20 times per request. Medians of three runs:

| Request | Mode | Watcher | ns/op | p50 ms | p95 ms | B/op | allocs/op |
|---|---|---|---|---|---|---|---|
| dashboard | serial | on | 2,246,382 | 2.03 | 3.22 | 480,787 | 5,574 |
| dashboard | serial | off | 2,050,700 | 1.86 | 2.99 | 478,680 | 5,532 |
| dashboard | parallel (8) | on | 1,175,144 | 9.16 | 12.93 | 505,873 | 6,055 |
| dashboard | parallel (8) | off | 1,082,577 | 8.52 | 11.36 | 502,545 | 5,984 |
| slow20ms | serial | on | 21,836,868 | 21.54 | 23.29 | 86,526 | 1,237 |
| slow20ms | serial | off | 21,682,077 | 21.43 | 22.54 | 83,585 | 1,038 |
| slow20ms | parallel (8) | on | 2,709,064 | 21.34 | 22.68 | 86,215 | 1,241 |
| slow20ms | parallel (8) | off | 2,717,048 | 21.44 | 22.69 | 83,595 | 1,040 |

The watcher adds about 0.2 ms (roughly 9%) per serial dashboard request and about 0.09 ms per parallel dashboard request, plus about 40 allocations. On a 20 ms request it adds about 200 allocations and about 3 KB, while latency stays dominated by the request itself. Peak goroutine counts were too noisy between runs to compare. The watcher stays in place until the session store redesign.

## HTTP server timeouts

Laravel Go v0.7.0 creates the HTTP server in `serve.go`. The production `serve` command uses:

- `ReadHeaderTimeout`: 10 seconds (`go.laravel.com@v0.7.0/serve.go:81`)
- `IdleTimeout`: 2 minutes (`go.laravel.com@v0.7.0/serve.go:82`)
- `ReadTimeout`: unset, so there is no whole-request read timeout (`serve.go:77-82`)
- `WriteTimeout`: unset (`serve.go:79-85`)
- `MaxHeaderBytes`: unset, so Go uses `http.DefaultMaxHeaderBytes` (1 MiB)

`App.Serve` builds that server itself. Laravel Go v0.7.0 has no option or hook to change these fields, so core does not override them and does not patch the dependency. `SERVER_BODY_TIMEOUT` (default 60 seconds) bounds how long a request body may stall between bytes.

Progress-based read deadlines for core uploads and panel JSON bodies are pending: fastygo/server keeps that helper in an internal package, and core will reuse it once it is exported. Core does not duplicate it.

`httpapi.ConnContext` is not wired. Laravel Go v0.7.0 builds `http.Server` itself and offers no `ConnContext` hook (`serve.go:79-85` sets only `Handler`, `ReadHeaderTimeout`, `IdleTimeout`, `BaseContext` and `ErrorLog`).

Panel routes other than media uploads and CSV imports are mounted with `fgauth.BufferedHandler`, which runs the handler before Laravel Go saves the session and writes the response into an in-memory recorder. That recorder does not implement `Unwrap`, and the connection writer is not available while the handler runs. `http.NewResponseController(w).SetReadDeadline` therefore returns `http.ErrNotSupported` on those routes. Upload and CSV import routes are mounted with `routing.Router.Handle`, which streams to the connection; `TestReadDeadlineThroughRawUploadRoute` checks that `SetReadDeadline` succeeds there, including through `statusRecorder` and `statusWriter`, both of which implement `Unwrap`.
