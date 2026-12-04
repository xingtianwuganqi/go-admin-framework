SHELL := /bin/bash
GO ?= go
TEMPL ?= $(shell if [ -x .bin/templ ]; then echo ./.bin/templ; else echo "$(GO) run github.com/a-h/templ/cmd/templ@v0.3.1001"; fi)
ADMIN_MYSQL_DSN ?=
GO_FILES := $(shell find . -name '*.go' -not -path './node_modules/*' -not -path './.git/*')

.PHONY: help generate assets fmt fmt-check vet lint test race test-e2e test-mysql build verify-generated verify demo demo-nethttp demo-gin clean

help:
	@echo "generate          regenerate templ Go files"
	@echo "assets            rebuild Tailwind CSS from ui/assets/src/app.css"
	@echo "fmt               gofmt + templ fmt"
	@echo "fmt-check         fail if any Go file is unformatted"
	@echo "vet / lint        go vet"
	@echo "test              go test ./..."
	@echo "race              go test -race ./..."
	@echo "test-e2e          browser smoke tests (requires Chrome/Chromium)"
	@echo "test-mysql        MySQL 8 integration test (set ADMIN_MYSQL_DSN)"
	@echo "verify-generated  regenerate assets/templates and fail on diff"
	@echo "verify            fmt-check vet test race build verify-generated"
	@echo "demo              alias for demo-nethttp"
	@echo "demo-nethttp      run the standard-library demo (requires ADMIN_PASSWORD_HASH)"
	@echo "demo-gin          run the Gin+GORM demo (requires ADMIN_PASSWORD_HASH)"

generate:
	$(TEMPL) generate

assets:
	npm run assets

fmt:
	gofmt -w $(GO_FILES)
	$(TEMPL) fmt
	$(TEMPL) generate

fmt-check:
	@files="$$(gofmt -l $(GO_FILES))"; if [ -n "$$files" ]; then echo "unformatted Go files:"; echo "$$files"; exit 1; fi

vet:
	$(GO) vet ./...

lint: vet

test:
	$(GO) test ./... -count=1

race:
	$(GO) test -race ./... -count=1

test-e2e:
	$(GO) test ./tests/e2e -count=1 -timeout 10m

test-mysql:
	@if [ -z "$(ADMIN_MYSQL_DSN)" ]; then echo "ADMIN_MYSQL_DSN is required, e.g. root@tcp(127.0.0.1:3306)/admin_test?parseTime=true&loc=UTC"; exit 1; fi
	ADMIN_MYSQL_DSN='$(ADMIN_MYSQL_DSN)' $(GO) test ./providers/gormprovider -run TestMySQLProviderIntegration -count=1 -v

build:
	$(GO) build ./...
	$(GO) build ./examples/...

verify-generated:
	npm ci --no-audit --no-fund
	npm run assets
	$(TEMPL) generate
	@if ! git diff --exit-code -- ui/assets/dist/app.css '*_templ.go'; then echo "generated files are out of date"; exit 1; fi

verify: fmt-check vet test race build verify-generated

demo: demo-nethttp

demo-nethttp:
	@if [ -z "$$ADMIN_PASSWORD_HASH" ]; then echo "set ADMIN_PASSWORD_HASH; generate one with: go run ./examples/nethttp -hash 'password'"; exit 2; fi
	$(GO) run ./examples/nethttp

demo-gin:
	@if [ -z "$$ADMIN_PASSWORD_HASH" ]; then echo "set ADMIN_PASSWORD_HASH; generate one with: go run ./examples/gin-gorm -hash 'password'"; exit 2; fi
	$(GO) run ./examples/gin-gorm

clean:
	rm -rf node_modules demo-gin-gorm.db coverage.out
