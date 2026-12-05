.PHONY: up down logs db migrate booking agent worker web generate test build smoke smoke-onboarding demo-offer

up:
	docker compose up --build -d --wait

down:
	docker compose down

logs:
	docker compose logs -f --tail=80

db:
	docker compose up -d --wait db

migrate:
	go run ./cmd/migrate -demo

booking:
	go run ./cmd/booking

agent:
	go run ./cmd/agent

worker:
	go run ./cmd/booking-worker

web:
	npm --prefix web run dev

generate:
	npm --prefix web run generate

test:
	go test ./...
	go vet ./...
	npm --prefix web run check:api

build:
	go build ./cmd/...
	npm --prefix web run build

smoke:
	python3 demo/smoke.py

smoke-onboarding:
	python3 -B demo/onboarding_smoke.py

demo-offer:
	docker compose exec -T booking demo-offer < demo/fixtures/events.json
