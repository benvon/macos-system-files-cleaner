#!/bin/sh
set -eu

unformatted=$(gofmt -l .)
if [ -n "$unformatted" ]; then
  printf '%s\n' "Go files need formatting:" "$unformatted" >&2
  exit 1
fi

shellcheck scripts/*.sh
actionlint
prettier --check --prose-wrap never '**/*.md'
goreleaser check
go vet -buildvcs=false ./...
mkdir -p bin
go test -buildvcs=false -race -coverprofile=bin/coverage.out ./...
coverage=$(go tool cover -func=bin/coverage.out)
printf '%s\n' "$coverage" | awk '
  $1 == "total:" {
    print "Go statement coverage: " $NF " (minimum 65%)"
    passed = ($NF + 0 >= 65)
  }
  END { exit !passed }
'
go test -buildvcs=false ./internal/scan -run '^$' -fuzz '^FuzzParseBulkRecord$' -fuzztime=5s
go build -buildvcs=false -o bin/apfsusage ./cmd/apfsusage
govulncheck ./...
gitleaks dir --no-banner --redact .
if git rev-parse --verify HEAD >/dev/null 2>&1; then
  gitleaks git --no-banner --redact .
else
  printf '%s\n' "Commit-history secret scan skipped: no usable Git HEAD." >&2
fi
