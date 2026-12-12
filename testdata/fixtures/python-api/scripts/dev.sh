#!/bin/sh
pg_dump --schema-only "$DATABASE_URL" > schema.sql
redis-cli ping
poetry run uvicorn app.main:app --reload
wkhtmltopdf report.html report.pdf
