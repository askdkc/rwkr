# A project-local Go installation is optional. Prefer the system toolchain when available.
ifeq ($(shell command -v go),)
export PATH := $(CURDIR)/.tools/go/bin:$(PATH)
export GOPATH := $(CURDIR)/.tools/gopath
export GOCACHE := $(CURDIR)/.tools/cache
endif

.PHONY: build frontend test check-ldap run

build: frontend
	go build -trimpath -o bin/rwkr ./cmd/rwkr

frontend: web/node_modules/.installed
	npm --prefix web run build

web/node_modules/.installed: web/package-lock.json web/package.json
	npm --prefix web ci
	touch $@

test: web/node_modules/.installed
	go vet ./...
	go test -race -count=1 ./...
	npm --prefix web run check
	npm --prefix web run build

check-ldap:
	go run ./cmd/rwkr -check-ldap

run: build
	./bin/rwkr
