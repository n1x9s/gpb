SHELL := /bin/bash

COMPOSE ?= docker compose
GO ?= go
NPM ?= npm
PYTHON ?= python3

FRONTEND_DIR := frontend
VENV := .venv
VENV_PYTHON := $(CURDIR)/$(VENV)/bin/python

API_PORT ?= 8080
DEMO_API_PORT ?= 8081
FRONTEND_PORT ?= 5173
FRONTEND_API_PORT ?= 5192
DEMO_PROJECT := gpb-demo
DEMO_COMPOSE = API_PORT=$(DEMO_API_PORT) $(COMPOSE) -p $(DEMO_PROJECT) -f compose.yaml -f compose.demo.yaml

.DEFAULT_GOAL := help

.PHONY: help env up down restart rebuild build docker-build logs ps health db-shell reset \
	demo-up demo-down demo-restart demo-logs demo-health demo-reset \
	dev frontend-deps frontend-dev frontend-dev-api frontend-build frontend-build-api frontend-test \
	python-deps build-backend build-frontend clean \
	test test-go test-frontend test-python test-backend test-all lint

help: ## Показать список команд
	@awk 'BEGIN {FS = ":.*## "} /^[A-Za-z0-9_.-]+:.*## / {printf "  %-22s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

env: ## Создать .env из .env.example, если его ещё нет
	@if [ ! -f .env ]; then cp .env.example .env && echo "Создан .env из .env.example"; else echo ".env уже существует"; fi

# --- Основное приложение (Docker Compose) ------------------------------------

up: ## Запустить приложение: db, api, worker (Docker Compose)
	$(COMPOSE) up -d --build
	@$(MAKE) --no-print-directory health

down: ## Остановить приложение, сохранив данные
	$(COMPOSE) down

restart: ## Перезапустить контейнеры приложения
	$(COMPOSE) restart

rebuild: ## Пересобрать образы и пересоздать контейнеры
	$(COMPOSE) up -d --build --force-recreate
	@$(MAKE) --no-print-directory health

docker-build: ## Собрать Docker-образ приложения
	$(COMPOSE) build

logs: ## Показать и отслеживать логи приложения
	$(COMPOSE) logs -f --tail=100

ps: ## Показать состояние контейнеров приложения
	$(COMPOSE) ps

health: ## Дождаться готовности API (/healthz)
	@port="$$($(COMPOSE) port api 8080 2>/dev/null | sed 's/.*://')"; \
	port="$${port:-$(API_PORT)}"; \
	for _ in $$(seq 1 30); do \
		if curl -fsS "http://127.0.0.1:$$port/healthz" >/dev/null 2>&1; then \
			echo "API готов: http://127.0.0.1:$$port/healthz"; \
			exit 0; \
		fi; \
		sleep 1; \
	done; \
	echo "API не ответил: http://127.0.0.1:$$port/healthz" >&2; \
	exit 1

db-shell: ## Открыть psql в контейнере базы данных
	$(COMPOSE) exec db psql -U gpb -d gpb

reset: ## Остановить приложение и удалить тома БД и файлов (данные пропадут)
	$(COMPOSE) down -v

# --- Демо-стенд с fixture-моделью (порт 8081) --------------------------------

demo-up: ## Запустить демо-стенд на :8081 с отдельной БД и fixture LLM
	$(DEMO_COMPOSE) up -d --build
	@$(MAKE) --no-print-directory demo-health

demo-down: ## Остановить демо-стенд, сохранив данные
	$(DEMO_COMPOSE) down

demo-restart: ## Перезапустить контейнеры демо-стенда
	$(DEMO_COMPOSE) restart

demo-logs: ## Показать и отслеживать логи демо-стенда
	$(DEMO_COMPOSE) logs -f --tail=100

demo-health: ## Дождаться готовности API демо-стенда
	@port="$$($(DEMO_COMPOSE) port api 8080 2>/dev/null | sed 's/.*://')"; \
	port="$${port:-$(DEMO_API_PORT)}"; \
	for _ in $$(seq 1 30); do \
		if curl -fsS "http://127.0.0.1:$$port/healthz" >/dev/null 2>&1; then \
			echo "Демо API готов: http://127.0.0.1:$$port/healthz"; \
			exit 0; \
		fi; \
		sleep 1; \
	done; \
	echo "Демо API не ответил: http://127.0.0.1:$$port/healthz" >&2; \
	exit 1

demo-reset: ## Остановить демо-стенд и удалить его тома (данные пропадут)
	$(DEMO_COMPOSE) down -v

# --- Фронтенд ----------------------------------------------------------------

frontend-deps: ## Установить зависимости фронтенда (npm ci)
	cd $(FRONTEND_DIR) && $(NPM) ci

frontend-dev: ## Запустить фронтенд в demo-режиме на :5173 (без backend)
	@test -d $(FRONTEND_DIR)/node_modules || (cd $(FRONTEND_DIR) && $(NPM) ci)
	cd $(FRONTEND_DIR) && VITE_GPB_MODE=demo $(NPM) run dev -- --port $(FRONTEND_PORT) --strictPort

frontend-dev-api: ## Запустить фронтенд в API-режиме на :5192 (прокси на :8081)
	@test -d $(FRONTEND_DIR)/node_modules || (cd $(FRONTEND_DIR) && $(NPM) ci)
	cd $(FRONTEND_DIR) && VITE_GPB_MODE=api $(NPM) run dev -- --port $(FRONTEND_API_PORT) --strictPort

frontend-build: ## Собрать фронтенд в demo-режиме
	@test -d $(FRONTEND_DIR)/node_modules || (cd $(FRONTEND_DIR) && $(NPM) ci)
	cd $(FRONTEND_DIR) && VITE_GPB_MODE=demo $(NPM) run build

frontend-build-api: ## Собрать фронтенд в API-режиме
	@test -d $(FRONTEND_DIR)/node_modules || (cd $(FRONTEND_DIR) && $(NPM) ci)
	cd $(FRONTEND_DIR) && VITE_GPB_MODE=api $(NPM) run build

frontend-test: ## Запустить тесты фронтенда (vitest)
	@test -d $(FRONTEND_DIR)/node_modules || (cd $(FRONTEND_DIR) && $(NPM) ci)
	cd $(FRONTEND_DIR) && NODE_OPTIONS="--no-experimental-webstorage $${NODE_OPTIONS:-}" $(NPM) test

dev: demo-up ## Запустить всё приложение: демо-backend :8081 + фронтенд API-режима :5192
	@echo "Backend:  http://127.0.0.1:$(DEMO_API_PORT)"
	@echo "Frontend: http://127.0.0.1:$(FRONTEND_API_PORT) (демо-вход: author / demo-author)"
	@$(MAKE) --no-print-directory frontend-dev-api

# --- Python-зависимости и сборка ---------------------------------------------

$(VENV)/bin/python:
	$(PYTHON) -m venv $(VENV)

python-deps: $(VENV)/.deps ## Установить Python-зависимости в .venv

$(VENV)/.deps: $(VENV)/bin/python python-adapter/requirements.txt xlsx-parser/pyproject.toml
	$(VENV_PYTHON) -m pip install --disable-pip-version-check -r python-adapter/requirements.txt xlrd==2.0.2
	@touch $(VENV)/.deps

build-backend: ## Собрать Go-бинарник в bin/registry
	@mkdir -p bin
	$(GO) build -trimpath -o bin/registry ./cmd/registry

build-frontend: frontend-build ## Алиас для frontend-build

build: build-backend frontend-build ## Собрать backend и frontend

clean: ## Удалить артефакты сборки (bin, frontend/dist)
	rm -rf bin $(FRONTEND_DIR)/dist
	find $(FRONTEND_DIR) -maxdepth 1 -name '*.tsbuildinfo' -delete

# --- Тесты и проверки --------------------------------------------------------

test: test-go test-frontend test-python ## Быстрые локальные тесты (без Docker-интеграции)

test-go: ## Запустить Go-тесты локально (интеграция с БД пропускается без TEST_DATABASE_URL)
	$(GO) test -count=1 ./...

test-frontend: frontend-test ## Алиас для frontend-test

test-python: python-deps ## Запустить тесты python-adapter и xlsx-parser
	cd python-adapter && $(VENV_PYTHON) -m unittest discover -s tests -v
	cd xlsx-parser && $(VENV_PYTHON) -m unittest discover -s tests -v

test-backend: ## Запустить все Go-тесты в Docker с настоящей PostgreSQL
	$(COMPOSE) --profile test run --build --rm tests

test-all: test-backend test-frontend test-python ## Полный прогон: Docker Go+PostgreSQL, frontend, Python

lint: ## Проверить Go (go vet) и типы TypeScript
	$(GO) vet ./...
	@test -d $(FRONTEND_DIR)/node_modules || (cd $(FRONTEND_DIR) && $(NPM) ci)
	cd $(FRONTEND_DIR) && ./node_modules/.bin/tsc -b --pretty false
