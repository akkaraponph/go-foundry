#!/bin/sh
set -eu

if [ -z "${TEST_DATABASE_ADMIN_DSN:-}" ]; then
	printf '%s\n' 'Set TEST_DATABASE_ADMIN_DSN to a disposable loopback PostgreSQL database whose name ends in _test.' >&2
	exit 2
fi

cd "$(dirname "$0")/../.."
go test -tags=integration -run '^TestGoAPIJourney$' -count=1 ./tests/integration/...
