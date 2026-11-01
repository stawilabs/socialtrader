# Monitoring the socialtrader service

## What the service exports

All telemetry goes through Frame's OpenTelemetry setup (frame/v3 `telemetry`
package). Frame reads the standard OpenTelemetry environment and installs the
global meter provider that the service's instruments use, so there is no
service-specific metrics configuration beyond these variables:

| Variable | Values | Effect |
|---|---|---|
| `OTEL_METRICS_EXPORTER` | `none` (Frame's default when unset), `prometheus`, `otlp`, `console` | How metrics leave the process. |
| `OTEL_EXPORTER_PROMETHEUS_HOST` / `OTEL_EXPORTER_PROMETHEUS_PORT` | host, port (default `localhost`, `9464`) | With `prometheus`: a scrape endpoint at `http://HOST:PORT/metrics`, separate from the service's HTTP port. |
| `OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_EXPORTER_OTLP_METRICS_PROTOCOL` (`grpc` or `http/protobuf`) | collector address | With `otlp`: push to a collector. |
| `OTEL_TRACES_EXPORTER`, `OTEL_LOGS_EXPORTER` | same shape | Traces and logs; `none` when unset. |
| `OTEL_SERVICE_NAME` | string | Resource name (defaults from the Frame service name, `service_socialtrader`). |

The e2e and local runs set `OTEL_TRACES_EXPORTER=none`; to see metrics locally
run the service with `OTEL_METRICS_EXPORTER=prometheus` and open
`http://localhost:9464/metrics`.

## Instruments

Service metrics (meter `socialtrader`):

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `socialtrader_indexer_head_lag_blocks` | gauge | | Chain head minus the indexed cursor after each poll. |
| `socialtrader_indexer_last_poll_age_seconds` | observable gauge | | Seconds since the last successful poll. |
| `socialtrader_vault_solvency_ok` | gauge | `token` | 1 when the vault holds at least what it owes in the token, 0 otherwise or when the check cannot run; polled every 60 s. |
| `socialtrader_pool_nav_per_share` | gauge | `pool` | NAV per share (1e18 scale) from the latest indexed snapshot. |
| `socialtrader_pool_queued_redeem_shares` | gauge | `pool` | Shares waiting in the redeem queue from the latest indexed snapshot. |
| `socialtrader_chat_facts_dropped_total` | counter | `reason` | Chat room facts acknowledged without a card: `duplicate`, `unknown_pool`, `unverified_pool`, `unbound_room`, `unhandled_action`, `no_event_id`, `bad_payload`. |

Connect RPC metrics come from frame's otelconnect interceptor
(`rpc_server_duration_milliseconds*`, `rpc_server_request_size*`, ...) with
`rpc_service`, `rpc_method` and, on failures, `rpc_connect_rpc_error_code`.

## Probes

`GET /healthz` and `GET /readyz` on the service port return 200 only when the
database and the chain node answer (frame health checkers). Point a blackbox
exporter `http_2xx` module at `/readyz`; `alerts.yml` expects that job to be
named `socialtrader-readyz`.

## Alerts

`alerts.yml` is a Prometheus rule file. Load it with
`rule_files: ["deploy/monitoring/alerts.yml"]` and scrape the service as job
`socialtrader`. Rules: readiness failing for 2 minutes, indexer lag over 50
blocks for 5 minutes, last poll older than 60 seconds, any token not solvent,
a pool's NAV per share down more than 20% in an hour, chat facts dropped for
10 minutes, and a Connect error share above 5%.

Validate the file with `promtool check rules deploy/monitoring/alerts.yml`.
