#!/usr/bin/env bash
# Applies migrations/*.up.sql that are not yet recorded in a tracking table.
#
#   PSQL              command that opens psql on the target DB (word-split, no eval), e.g.
#                       "psql -h 127.0.0.1 -U postgres -d limen"
#                       "docker exec -i postgres psql -U limen -d limen"
#   MIGRATIONS_DIR    directory with NNNNNN_name.up.sql files (default: ./migrations)
#   MIGRATIONS_TABLE  tracking table (default: schema_migrations; the deploy uses limen_schema_migrations
#                     because production already has an unrelated schema_migrations with numeric versions)
#   REQUIRE_BASELINE  1 = refuse to run when the tracking table does not exist yet (production)
#
#   migrate.sh pending            print the versions that would be applied
#   migrate.sh apply              apply them in order, one transaction per file, stop on first error
#   migrate.sh baseline <version> record every migration up to and including <version> as already applied,
#                                 WITHOUT running it. Use once, after verifying the database really has them.
#
# Only up-migrations are ever executed here. Down-migrations are never run automatically.
set -Eeuo pipefail

mode="${1:-}"
dir="${MIGRATIONS_DIR:-migrations}"
table="${MIGRATIONS_TABLE:-schema_migrations}"
usage() { echo "usage: PSQL=... $0 pending|apply|baseline <NNNNNN>" >&2; exit 64; }
[[ "$mode" == "pending" || "$mode" == "apply" || "$mode" == "baseline" ]] || usage
[[ "$table" =~ ^[a-z_][a-z0-9_]*$ ]] || { echo "invalid MIGRATIONS_TABLE: $table" >&2; exit 64; }
[[ -n "${PSQL:-}" ]] || { echo "PSQL is not set" >&2; exit 64; }
[[ -d "$dir" ]] || { echo "migrations dir not found: $dir" >&2; exit 66; }
read -r -a psql_cmd <<<"$PSQL"

q() { "${psql_cmd[@]}" -X -q -tA -v ON_ERROR_STOP=1 -c "$1"; }
create_table() { q "CREATE TABLE IF NOT EXISTS public.$table (version text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())" >/dev/null; }

shopt -s nullglob
files=("$dir"/*.up.sql)
((${#files[@]} > 0)) || { echo "no migrations found in $dir" >&2; exit 66; }
mapfile -t files < <(printf '%s\n' "${files[@]}" | sort)
for f in "${files[@]}"; do
  [[ "$(basename "$f" .up.sql)" =~ ^[0-9]{6}_[a-z0-9_]+$ ]] || { echo "unexpected migration name: $(basename "$f")" >&2; exit 65; }
done

have_table="$(q "SELECT to_regclass('public.$table') IS NOT NULL")"

if [[ "$mode" == "baseline" ]]; then
  upto="${2:-}"
  [[ "$upto" =~ ^[0-9]{6}$ ]] || usage
  ls "$dir"/"${upto}"_*.up.sql >/dev/null 2>&1 || { echo "no migration numbered $upto in $dir" >&2; exit 66; }
  create_table
  recorded=0
  for f in "${files[@]}"; do
    v="$(basename "$f" .up.sql)"
    [[ "${v:0:6}" > "$upto" ]] && break
    q "INSERT INTO public.$table (version) VALUES ('$v') ON CONFLICT DO NOTHING" >/dev/null
    recorded=$((recorded + 1))
  done
  echo "Baseline: $recorded migrations up to $upto recorded as applied in public.$table (nothing was executed)"
  exit 0
fi

if [[ "$have_table" != "t" ]]; then
  if [[ "${REQUIRE_BASELINE:-0}" == "1" ]]; then
    echo "tracking table public.$table does not exist. Verify the database has the existing migrations, then run once:" >&2
    echo "  migrate.sh baseline <last-applied-version>   (see docs/CI-CD.md, 'Baseline migrasi')" >&2
    exit 78
  fi
  [[ "$mode" == "apply" ]] && create_table
fi

count=0
for file in "${files[@]}"; do
  version="$(basename "$file" .up.sql)"
  if [[ "$have_table" == "t" || "$mode" == "apply" ]]; then
    applied="$(q "SELECT EXISTS (SELECT 1 FROM public.$table WHERE version = '$version')")"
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
    printf "\nINSERT INTO public.%s (version) VALUES ('%s');\nCOMMIT;\n" "$table" "$version"
  } | "${psql_cmd[@]}" -X -q -v ON_ERROR_STOP=1 >/dev/null
done

if [[ "$mode" == "apply" ]]; then echo "Migrations applied: $count"; fi
