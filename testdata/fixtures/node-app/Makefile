JQ ?= jq

.PHONY: seed report test

seed:
	@psql "$$DATABASE_URL" -f db/seed.sql

report:
	curl -s localhost:3000/stats | $(JQ) '.users' > report.json
	envsubst < report.tmpl > report.txt

test:
	pnpm test
