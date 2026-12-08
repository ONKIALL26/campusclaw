SHELL = /bin/sh
NPM ?= npm

.PHONY: check check-security build demo compose-test
check:
	go vet ./backend
	mkdir -p var
	go test -count=1 -v -coverprofile=var/coverage.out ./backend
	python3 scripts/check_coverage.py
	$(NPM) --prefix frontend run build

check-security:
	go test -count=1 -v -run 'TestSecurityBoundary|TestNoRawTeacherRubric' ./backend
	go run golang.org/x/vuln/cmd/govulncheck@v1.1.4 ./backend
	$(NPM) --prefix frontend audit --audit-level=high
	python3 scripts/scan_secrets.py

build:
	mkdir -p var
	go build -o var/campusclaw ./backend
	$(NPM) --prefix frontend run build

demo: build
	sh scripts/demo.sh

compose-test:
	sh scripts/compose-test.sh
