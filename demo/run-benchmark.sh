#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
export COMPOSE_PROJECT_NAME=freeslot-benchmark
export DB_PORT=55433 BOOKING_PORT=18081 AGENT_PORT=18082 WEB_PORT=15173
export WEB_URL=http://127.0.0.1:15173
export GRAFANA_PORT=13000 VICTORIA_PORT=18428
export YOOKASSA_MCP_TOKEN="" LLM_API_KEY=""
export SERVICE_TOKEN=local-service ONBOARDING_TOKEN=local-operator
docker compose -p freeslot-benchmark -f compose.yaml -f compose.metrics.yaml up --build -d --wait
python3 demo/benchmark.py
