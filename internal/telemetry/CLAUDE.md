# internal/telemetry

Turns `obs` events into OpenTelemetry traces and metrics.

- **To add a span, emit an `obs` event.** `traceAssembler` creates every span from events and stores the open spans. Code outside this package never has a span in its `context.Context`, so calling `tracer.Start(ctx, …)` there starts a separate trace.
- **Convert a dependency's own spans into `obs` events.** If a dependency sends its spans straight to OpenTelemetry, each span becomes a separate trace. `opencensus_bridge_windows.go` shows how to convert them.
- **Emit a start event and an end event for each backend call.** A backend call is an operation that a dependency such as `internal/winhcs` traces itself. These calls nest, and the inner call ends first. With only end events, `traceAssembler` would receive the child before the parent's span exists. HTTP requests don't nest, so each one needs only one event.
- **When a cycle ends, close its open backend spans and set `runny.backend.unfinished`.** OpenTelemetry never exports an open span, so the call that made the cycle fail would be missing from the trace.
