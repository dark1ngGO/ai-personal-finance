.DEFAULT_GOAL := help

.PHONY: help setup-dev up down logs test lint format verify test-postgres

help:
	@echo 'setup-dev  Prepare local dependencies and activate the Git hook'
	@echo 'up         Start the application with Docker Compose'
	@echo 'down       Stop and remove containers, preserving the database volume'
	@echo 'logs       Follow application logs'
	@echo 'test       Run Go and frontend unit tests'
	@echo 'test-postgres  Run integration tests in a disposable PostgreSQL'
	@echo 'lint       Check formatting, lint and frontend types'
	@echo 'format     Rewrite Go and frontend files with formatters'
	@echo 'verify     Run lint, unit tests and the frontend production build'

setup-dev:
	./scripts/setup-dev.sh

up:
	docker compose up -d

down:
	docker compose down

logs:
	docker compose logs -f

test lint format verify:
	./scripts/verify.sh $@

test-postgres:
	./scripts/test-postgres.sh
