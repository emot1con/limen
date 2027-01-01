# Repository guidance

## Structure and boundaries
- Go module `limen` (version in `go.mod`). `cmd/api` is app entrypoint; `internal/domain` owns domain types/contracts, `internal/usecase` application rules, `internal/adapter` HTTP/persistence, `internal/platform` infrastructure.
- Keep dependencies flowing inward: domain must not import adapters or infrastructure.
- `openapi.yaml` can include proposed endpoints; router registrations and handlers define active API behavior.

## Verification
- Focused package: `go test ./internal/usecase/<package> ./internal/adapter/http/handler/<package>`; one test: `go test ./internal/usecase/<package> -run '^TestName$'`.
- Full unit suite: `go test ./... -race -count=1` (or `make test`). PostgreSQL integration tests skip unless `LIMEN_TEST_DSN` is set.
- For database integration tests, provide PostgreSQL 15 and Redis 7, set `LIMEN_TEST_DSN`, apply migrations with `deploy/scripts/migrate.sh apply`, then run `go test ./... -race -count=1`.
- Mandatory on every new feature: write unit tests (especially in `internal/usecase`) and/or integration tests (especially in `internal/adapter/http/handler` and persistence adapters) with at least **80% statement coverage** on the feature's packages/files before finishing. Verify coverage with `go test -coverprofile=coverage.out ./internal/usecase/<package> ./internal/adapter/http/handler/<package> && go tool cover -func=coverage.out` (remove `coverage.out` afterward). CI currently enforces 40% whole-repository statement coverage; this mandatory 80% per-feature rule is stricter and is not replaced by that global threshold.
- CI quality checks: `gofmt -l cmd internal`, `go mod verify`, `go mod tidy -diff`, `go build ./...`, `go vet ./...`, and `go run honnef.co/go/tools/cmd/staticcheck@v0.7.0 ./...`.

## Database changes
- Add forward and rollback SQL migrations under `migrations/`; keep schema changes explicit rather than relying on ORM auto-migration.
- `make migrate-up` expects PostgreSQL in Docker container named `postgres`; it reads database credentials from `.env`. For CI/integration, use `deploy/scripts/migrate.sh apply` with `PSQL` configured as documented by the script/workflow.

## Environment
- Local app needs PostgreSQL and Redis plus variables from `.env` (`cp .env.example .env`). Do not commit `.env` or credentials.
- `make up-build` starts Compose app and Redis; PostgreSQL is not included in `docker-compose.yml`, so provide it separately.
