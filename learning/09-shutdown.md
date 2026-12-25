# Shutdown and context

[Worker.Run](../internal/worker/worker.go) uses separate contexts for claiming and executing jobs. Cancelling the claim context stops polls. Active handlers get a grace period followed by a bounded cleanup window.

1. `Run` sends the caller's context to every slot's claim loop.
2. When the caller cancels, slots stop polling. A separate active context lets known claims finish during the grace period.
3. At the end of grace, the worker cancels active handler contexts. Renewals continue through finalization. The finalization context has its own deadline so it can still commit a fenced failure after handler cancellation.
4. If a handler is still running at the end of cleanup, `Run` returns `ErrShutdownDeadline` for the command to exit.

```go
active, cancelActive := context.WithCancel(context.WithoutCancel(ctx))
```

`WithoutCancel` keeps contextual values while the derived context controls its own cancellation. This distinction lets a successful in-flight job finish during an ordinary shutdown. Handlers must observe cancellation to stop external work promptly.

Run `go test ./internal/worker -run 'TestRunLimits|TestRunBoundsShutdown'` to exercise both a drained worker and an uncooperative handler.

[cmd/worker](../cmd/worker/main.go) uses `signal.NotifyContext` to start this flow on interrupt or SIGTERM. It closes the database pool after ordinary drain. At the hard timeout the command exits immediately, so pool closure cannot extend the shutdown window.
