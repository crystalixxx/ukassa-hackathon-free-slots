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

## Benchmark results

The separate dashboard `/d/freeslot-benchmarks` displays imported reports, not the live database. Select the bundle printed by the importer. Import into the VictoriaMetrics instance used by the Grafana you plan to show.

```sh
python3 demo/export_benchmarks.py \
  --business /path/to/business/summary.json \
  --llm /path/to/llm/summary.json \
  --concurrency /path/to/concurrency/summary.json \
  --payment /path/to/live-payment/summary.json \
  --url http://127.0.0.1:18429
```

Use `--dry-run` to validate and preview without writing. Payment is optional; omit it if the report is unavailable. An incomplete payment report shows only observed checks and timings, not final payment totals. Reports are grouped by a content hash; reimporting identical files does not create a new bundle. Samples use import time, not the original experiment time. The dashboard reads the last imported sample within seven days; retain original JSON/CSV files for evidence and reimport if necessary. No new LLM or payment calls are made. The automated Go checkout suite and read-only MCP probe are not imported by this script.

### Administrator time

Measure at least five paired cancellation scenarios using the same demand, booking terms and final outcome. Alternate which workflow goes first. Manual: find an eligible replacement, contact/offer, arrange payment and verify it, update the main schedule. FreeSlot: block the quota in the main schedule, publish seats, handle any required manual actions, and transfer the confirmed guest into the main schedule. Record active operator seconds only; pause the stopwatch during guest replies, automatic matching and payment waiting. Keep elapsed time separately if useful. Use a test guest and sandbox payment; do not make real charges. If an outcome differs, record that separately instead of comparing unmatched successful and failed tasks.

Create a CSV with the header `scenario,manual_seconds,freeslot_seconds` and one measured row per scenario. No illustrative values. Pass `--admin /path/to/admin.csv` with the same report arguments to create an updated bundle. Savings are 1 minus total FreeSlot active seconds divided by total manual active seconds, and may be negative. These are controlled usability measurements, not production averages.
