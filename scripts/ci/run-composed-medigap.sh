#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/../.."
: "${KAPSORA_TEST_ADMIN_DATABASE_URL:?set the disposable PostgreSQL maintenance URL}"
: "${KAPSORA_COMPOSED_SERVER:?set the path to the native server with embedded web assets}"
export KAPSORA_COMPOSED_PSQL="${KAPSORA_COMPOSED_PSQL:-psql}"

node --input-type=module -e '
  const url = new URL(process.env.KAPSORA_TEST_ADMIN_DATABASE_URL);
  if (url.protocol !== "postgres:" || url.hostname !== "127.0.0.1" || url.pathname !== "/postgres") {
    throw new Error("A loopback disposable PostgreSQL maintenance URL is required");
  }
'

fixture_db="medigap_$(node -p 'require("node:crypto").randomBytes(6).toString("hex")')"
fixture_password="$(node -p 'require("node:crypto").randomBytes(18).toString("hex")')"
export KAPSORA_COMPOSED_FIXTURE="$(mktemp -d)"
if command -v cygpath >/dev/null; then
  KAPSORA_COMPOSED_FIXTURE="$(cygpath -am "$KAPSORA_COMPOSED_FIXTURE")"
fi
export KAPSORA_COMPOSED_HOME="$KAPSORA_COMPOSED_FIXTURE/home"
mkdir -p "$KAPSORA_COMPOSED_HOME"
export E2E_REAL_API=1
export E2E_EXISTING_UI_URL="http://127.0.0.1:${KAPSORA_COMPOSED_PORT:-58781}"
export KAPSORA_SEED_DEMO_PASSWORD="$(node -p 'require("node:crypto").randomBytes(18).toString("hex")')"
export KAPSORA_CHECK_DEMO_PASSWORD="$KAPSORA_SEED_DEMO_PASSWORD"
export KAPSORA_COMPOSED_DB="$fixture_db"
export KAPSORA_COMPOSED_DB_PASSWORD="$fixture_password"
created_role=false
created_database=false

psql_admin() {
  "$KAPSORA_COMPOSED_PSQL" -X "$KAPSORA_TEST_ADMIN_DATABASE_URL" -v ON_ERROR_STOP=1 "$@"
}

cleanup() {
  local result=$?
  if [[ -n "${server_pid:-}" ]]; then
    kill "$server_pid" 2>/dev/null || true
    wait "$server_pid" 2>/dev/null || true
  fi
  if (( result != 0 )); then
    if [[ -f "$KAPSORA_COMPOSED_FIXTURE/server.log" ]]; then
      tail -n 60 "$KAPSORA_COMPOSED_FIXTURE/server.log"
    fi
    for receipt in "$KAPSORA_COMPOSED_FIXTURE"/evidence/*.json; do
      if [[ -f "$receipt" ]]; then cat "$receipt"; fi
    done
  fi
  rm -f -- "$KAPSORA_COMPOSED_FIXTURE/runtime.secret.json"
  if "$created_database"; then
    psql_admin -c "DROP DATABASE $fixture_db WITH (FORCE)" >/dev/null
  fi
  if "$created_role"; then
    psql_admin -c "DROP ROLE $fixture_db" >/dev/null
  fi
}
trap cleanup EXIT

psql_admin -c "CREATE ROLE $fixture_db LOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE PASSWORD '$fixture_password'"
created_role=true
psql_admin -c "CREATE DATABASE $fixture_db OWNER $fixture_db"
created_database=true

fixture_url() {
  node --input-type=module -e '
    const url = new URL(process.env.KAPSORA_TEST_ADMIN_DATABASE_URL);
    url.pathname = "/" + process.env.KAPSORA_COMPOSED_DB;
    if (process.argv[1] === "owner") {
      url.username = process.env.KAPSORA_COMPOSED_DB;
      url.password = process.env.KAPSORA_COMPOSED_DB_PASSWORD;
    }
    console.log(url.href);
  ' "$1"
}
export KAPSORA_COMPOSED_ADMIN_URL="$(fixture_url admin)"
node --input-type=module -e '
  import { writeFileSync } from "node:fs";
  import { join } from "node:path";
  writeFileSync(join(process.env.KAPSORA_COMPOSED_FIXTURE, "runtime.secret.json"), JSON.stringify({
    adminURL: process.env.KAPSORA_COMPOSED_ADMIN_URL,
    home: process.env.KAPSORA_COMPOSED_HOME,
  }), { mode: 0o600 });
'

KAPSORA_COMPOSED_OWNER_URL="$(fixture_url owner)" node --input-type=module -e '
  import { spawn } from "node:child_process";
  import { randomBytes } from "node:crypto";
  const server = spawn(process.env.KAPSORA_COMPOSED_SERVER, {
    stdio: "inherit",
    env: {
      ...process.env,
      HOST: "127.0.0.1",
      PORT: new URL(process.env.E2E_EXISTING_UI_URL).port,
      HOME: process.platform === "win32"
        ? process.env.KAPSORA_COMPOSED_HOME.replace(/^[A-Z]:/i, "")
        : process.env.KAPSORA_COMPOSED_HOME,
      DATABASE_URL: process.env.KAPSORA_COMPOSED_OWNER_URL,
      KAPSORA_DATABASE_URL: "",
      KAPSORA_ENV: "test",
      KAPSORA_DEMO_ENABLED: "true",
      KAPSORA_DEMO_PASSWORD: process.env.KAPSORA_SEED_DEMO_PASSWORD,
      KAPSORA_COOKIE_SIGNING_KEY: randomBytes(32).toString("hex"),
      KAPSORA_COOKIE_SECURE: "false",
      KAPSORA_FIELD_ENCRYPTION_ENABLED: "true",
      KAPSORA_LOCAL_MASTER_KEY: randomBytes(32).toString("hex"),
      STORAGE_BACKEND: "local",
    },
  });
  process.on("SIGTERM", () => server.kill());
  server.on("exit", (code) => { process.exitCode = code ?? 1; });
' >"$KAPSORA_COMPOSED_FIXTURE/server.log" 2>&1 &
server_pid=$!

# The local scan fixture deliberately has no daemon, so probe the initialized API.
for attempt in {1..180}; do
  if curl -fsS "$E2E_EXISTING_UI_URL/api/v1/demo" > /dev/null 2>&1; then break; fi
  kill -0 "$server_pid"
  sleep 1
done
curl -fsS "$E2E_EXISTING_UI_URL/api/v1/demo" > /dev/null

"$KAPSORA_COMPOSED_PSQL" -X "$KAPSORA_COMPOSED_ADMIN_URL" -v ON_ERROR_STOP=1 -qAt \
  -f tests/e2e/composed-medigap-fixture.sql > "$KAPSORA_COMPOSED_FIXTURE/config.json"
test -s "$KAPSORA_COMPOSED_FIXTURE/config.json"

# The claim and the invoice share a cohort and must run in this exact order.
for spec in fixture browser invoice; do
  pnpm e2e --project=chromium --retries=0 "composed-medigap-$spec.spec.ts"
done
