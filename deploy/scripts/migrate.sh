#!/usr/bin/env bash
# Applies migrations/*.up.sql that are not yet recorded in public.schema_migrations.
# Same bookkeeping as `make migrate-up`, so both can be used on the same database.
#
#   PSQL            command that opens psql on the target DB (word-split, no eval), e.g.
#                     "psql -h 127.0.0.1 -U postgres -d limen"
#                     "docker exec -i postgres psql -U limen -d limen"
#   MIGRATIONS_DIR  directory with NNNNNN_name.up.sql files (default: ./migrations)
#
#   migrate.sh pending   print the versions that would be applied, exit 0
#   migrate.sh apply     apply them in order, one transaction per file, stop on first error
#
# Only up-migrations are ever executed here. Down-migrations are never run automatically.
set -Eeuo pipefail

mode="${1:-}"
dir="${MIGRATIONS_DIR:-migrations}"
[[ "$mode" == "pending" || "$mode" == "apply" ]] || { echo "usage: PSQL=... $0 pending|apply" >&2; exit 64; }
[[ -n "${PSQL:-}" ]] || { echo "PSQL is not set" >&2; exit 64; }
[[ -d "$dir" ]] || { echo "migrations dir not found: $dir" >&2; exit 66; }
read -r -a psql_cmd <<<"$PSQL"

q()  { "${psql_cmd[@]}" -X -q -tA -v ON_ERROR_STOP=1 -c "$1"; }

if [[ "$(q "SELECT to_regclass('public.schema_migrations') IS NOT NULL")" != "t" ]]; then
  if [[ "$mode" == "pending" ]]; then
    : # nothing recorded yet: every file is pending (reported below)
  else
    q "CREATE TABLE public.schema_migrations (version text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())"
  fi
  have_table=f
else
  have_table=t
fi

shopt -s nullglob
files=("$dir"/*.up.sql)
((${#files[@]} > 0)) || { echo "no migrations found in $dir" >&2; exit 66; }

mapfile -t files < <(printf '%s\n' "${files[@]}" | sort)
count=0
for file in "${files[@]}"; do
  version="$(basename "$file" .up.sql)"
  [[ "$version" =~ ^[0-9]{6}_[a-z0-9_]+$ ]] || { echo "unexpected migration name: $version" >&2; exit 65; }
  if [[ "$have_table" == "t" ]]; then
    applied="$(q "SELECT EXISTS (SELECT 1 FROM public.schema_migrations WHERE version = '$version')")"
  else
    applied=f
  fi
  [[ "$applied" == "t" ]] && continue
  count=$((count + 1))
  if [[ "$mode" == "pending" ]]; then
    echo "$version"
    continue
  fi
  echo "Applying $version"
  {
    printf 'BEGIN;\n'
    cat "$file"
    printf "\nINSERT INTO public.schema_migrations (version) VALUES ('%s');\nCOMMIT;\n" "$version"
  } | "${psql_cmd[@]}" -X -q -v ON_ERROR_STOP=1 >/dev/null
done

if [[ "$mode" == "apply" ]]; then echo "Migrations applied: $count"; fi
