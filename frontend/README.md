# Tranche web client

Flutter web client for member, operator, and simulation views. The code lives
under `frontend/` and targets the web platform only. Native mobile and desktop
platforms will be added later.

The client calls the Tranche gRPC-Gateway REST API using the generated
OpenAPI contract (snake_case field names, scaled integer money, protobuf JSON
timestamps and durations).

## Requirements

- Flutter 3.50.1 or newer on the stable channel (Dart 3.14 or newer).
- A running Tranche API server (`go run ./cmd/tranche serve`).

## Run locally

Start PostgreSQL, apply migrations, and start the API with demo mode enabled so
the simulation view is visible:

```sh
# repository root
make db-up
make migrate
TRANCHE_DATABASE_URL='postgres://postgres:postgres@localhost:5432/tranche?sslmode=disable' \
TRANCHE_DEMO_MODE=true \
go run ./cmd/tranche serve
```

In a second terminal, start the web client on port 3000:

```sh
cd frontend
flutter pub get
flutter run -d chrome --web-port=3000 \
  --dart-define=API_BASE_URL=http://localhost:8080
```

The connection screen lets you change the API base URL before connecting. The
default API CORS origins are `http://localhost:3000` and
`http://127.0.0.1:3000`. For another origin, set `TRANCHE_CORS_ORIGINS` on the
API server, for example:

```sh
TRANCHE_CORS_ORIGINS='http://localhost:3001,http://127.0.0.1:3001' go run ./cmd/tranche serve
```

Use `TRANCHE_CORS_ORIGINS='*'` only for local experiments. It allows any web
origin to call the API.

Build static web files instead of running the dev server:

```sh
cd frontend
flutter build web --release --dart-define=API_BASE_URL=http://localhost:8080
python3 -m http.server 3000 --directory build/web
```

## Connection, auth, and roles

`GET /v1/client-config` returns `auth_mode` and `demo_mode`. The client uses
this public metadata to decide how to connect and which views to show.

- **Auth disabled** (`TRANCHE_AUTH_MODE=disabled`, default): no token is
  needed. A local preview role menu in the top bar lets you test `member`,
  `operator`, and `admin` gates. The API still enforces its own rules when auth
  is enabled.
- **JWT auth** (`TRANCHE_AUTH_MODE=jwt`): paste a bearer token from your
  identity provider on the connection screen. The client decodes `sub`, `roles`,
  and `role` claims only to show or lock views; the API verifies the signature,
  issuer, audience, and expiry on every request. There is no login flow yet.
- **Demo mode off**: the Simulation view and its controls are hidden. When the
  API runs with `TRANCHE_DEMO_MODE=true`, operators and admins can use the
  virtual clock and simulation runs.
- Role hierarchy is `member < operator < admin`. The Member view needs `member`,
  the Operator view needs `operator`, and the Simulation view needs `operator`
  plus demo mode.

Tokens and recent ids live in browser memory for the current session. A page
refresh starts a new session and asks you to connect again.

## Views

- **Member view**: load a quota by id or from recent session items, review its
  pool header, schedule and payment status, and request an early exit. Exit
  forms show `reason_code`, `policy_version`, and full API error details from
  responses instead of hard-coded policy rules.
- **Operator view**
  - **Pools & quotas**: create, activate, and close pools; create, load, and
    transition quotas; run deterministic lottery draws.
  - **Liquidity**: load liquidity positions, configure the reserve target, and
    close periods with the cash conservation report.
  - **Collateral & defaults**: create and load collateral, append valuations,
    create/release liens, release collateral, open defaults, and record
    audited default actions.
  - **Audit & ledger**: chart of accounts, ledger transaction lookup, and
    outbox event lookup/replay.
- **Simulation view**: read and advance the virtual clock, create, start,
  finish, and load simulation runs, and inspect invariant report JSON. Scenario
  names are stored with each run; the scenario engine is tracked in #13.

## Money and contracts

All amounts use integer minor units. `lib/core/money.dart` formats and parses
money with integer math only; no floating-point arithmetic is used for money.
API int64 values are accepted as protojson strings. Mutations include a fresh
`idempotency_key` per attempt.

The REST client lives in `lib/core/api_client.dart` and its models live in
`lib/core/models.dart`. It is hand-written against the generated OpenAPI
document for now. Dart client generation from OpenAPI is a possible follow-up;
it is intentionally out of this first slice to keep the generated surface small.

## Checks

From `frontend/`:

```sh
dart format --output=none --set-exit-if-changed lib test
flutter analyze
flutter test
flutter build web --release
```

From the repository root:

```sh
make web-check
```

## Known gaps

- Payment capture and list endpoints for pools, quotas, collateral, and
  defaults are not in the public API yet, so those views use lookup by id and
  session recents.
- Quota revision, quota transfer, allocation creation, and bridge facility
  management forms are not in the web UI yet.
- Audit log listing and policy evaluation trace listing are internal APIs for
  now; the operator audit tab shows ledger and outbox records instead.
- No token persistence, refresh flow, or login screen yet.
- Native platforms are intentionally out of scope for now.
