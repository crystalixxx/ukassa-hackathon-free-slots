# FreeSlot monitoring

Run from the repository root:

```sh
docker compose -f compose.yaml -f compose.metrics.yaml up --build -d --wait
curl -fsS http://localhost:8081/metrics/business
curl -fsS http://localhost:8082/metrics
```

Grafana: http://localhost:3000 (admin / freeslot-local unless GRAFANA_ADMIN_PASSWORD is set before first startup).
VictoriaMetrics: http://localhost:8428/vmui/.
Dashboard: http://localhost:3000/d/freeslot-demo.

The dashboard is local-only and aggregates all studios. Business gauges are database snapshots, including existing demo data, not a measured recovery rate. Published seats are the current quota, not cumulative cancellations. Confirmed bookings include zero-deposit bookings; paid invoices are separate. Booking value is not cash received. Operation counters count completed calls including retries, and reset on process restart. LLM success means a decoded response, not semantic correctness. MCP success means a decoded tool response, not verified payment. No personal data, tokens or guest IDs are exported. Do not expose these endpoints publicly.

Scrapes every five seconds. Run the normal demo and check the gauges change. To compare test runs use an isolated demo database and record the time range. Administrator time, semantic correctness, and duplicate-booking test results require separate controlled tests; they are not inferred by this dashboard.
