# ADR-0024: Emit trace and metric events from the code that writes the cycle record

**Status:** Accepted (2026-07-01)

## Context

Each cycle writes `cycle.json`, which `runnyctl why` reads. We wanted traces and metrics too, sent to an OpenTelemetry collector, a service that receives both. If separate code produced them, they could disagree with the record, and nobody would know which to trust. Telemetry also must not slow down or stop a job.

## Decision

**One piece of code writes the record and emits an event.** The trace and the metrics are built from those events.

```mermaid
flowchart LR
    S["state machine"] --> R["cycle.json"]
    S --> E["events"]
    E --> T["traces"]
    E --> M["metrics"]
    T --> C["OpenTelemetry collector"]
    M --> C
```

**Work inside a state uses `obs.Action`.** It wraps one operation, and emits an event when the operation starts and another when it ends. Packages that use it don't depend on OpenTelemetry. Only `internal/telemetry` and `cmd/runnyd` do.

**An image download has its own trace.** Several cycles can wait for one download, so it can't belong to any of them. The `runny.pull.id` attribute shows which cycles waited for which download.

**runnyd sends data to a collector and never listens on a network port.** Telemetry is off by default. When the collector is slow or down, runnyd drops the data and logs the error.

**Metric labels come from fixed lists or the config.** Job names come from guests, so using them as labels could create an unlimited number of metrics.

## Rejected alternatives

- **Building the trace when the cycle ends.** A runner can wait for hours, and nothing would show until it finished.
- **Building the record from the events.** It's a cleaner design, but means rewriting the most delicate code in the daemon with no visible benefit.
- **Creating spans directly in the state machine.** Each new state would need its own tracing code, and the trace could drift from the record.
- **A Prometheus endpoint.** The daemon would have to listen on a port. Its text format also doesn't support exponential histograms, which we use for durations.

## Consequences

- If the daemon crashes, the current cycle has no `cycle.json`, and its trace is incomplete.
