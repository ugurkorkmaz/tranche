# Tranche web client

Flutter web client for member, operator, and simulation views. The code lives
under `frontend/` and targets the web platform only. Native mobile and desktop
platforms will be added later.

The client calls the Tranche gRPC-Gateway REST API using the generated
OpenAPI contract (snake_case field names, scaled integer money, protobuf JSON
timestamps and durations).

The visible UI copy is Turkish so the product story is easy to follow. API
reason codes, policy versions, and IDs stay visible as supporting technical
detail. A full ARB localization layer is a later step; the code stays in
English.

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
- **JWT auth** (`TRANCHE_AUTH_MODE=jwt`): when the server also advertises
  `github_oauth_enabled`, the connection screen shows **GitHub ile giriş yap**
  / **Sign in with GitHub** as the primary action. The browser goes to
  `/v1/auth/github/login`, returns to the web client with
  `#access_token=<jwt>`, stores the token in `localStorage`, and strips it from
  the address bar. On reload the client restores the saved session. If GitHub
  OAuth is not configured, the screen falls back to pasting a bearer token.
  The client only decodes `sub`, `roles`, `role`, `name`, and `avatar_url` to
  show or lock views; the API verifies the signature, issuer, audience, and
  expiry on every request.
- **Developer connection**: API URL and manual bearer token fields live under
  a collapsed advanced section on the login screen.
- **Demo mode off**: Simulation controls are hidden; demo APIs are still gated
  server-side. (Simulation UI is being removed from the product; see the demo
  polish issue.)
- **Language**: Turkish and English are available from the login screen and the
  top bar. The choice is persisted in `localStorage`; browsers with a Turkish
  locale default to Turkish, others to English.
- Role hierarchy is `member < operator < admin`. The Member view needs `member`
  and the Operator view needs `operator`; admins satisfy both.
- Signing out from the connection dialog clears the stored browser token.

## Overview and guided demo

`Genel Bakış` is the default landing view. It explains the savings-pool model in
plain Turkish: participants pay installments into a pool, a lottery or order
selects who receives a delivery, and liquidity layers protect the pool.

The **Demo havuzunu oluştur** button (operator role) runs a complete story
through the public API with one click:

1. Creates and activates a lottery pool.
2. Creates four named participants and active quotas (Ayşe, Mehmet, Zeynep,
   Ali), each with a 12.000,00 TRY target and 1.000,00 TRY monthly installment.
3. Configures a 5.000,00 TRY reserve and closes period 1 to pre-fund it.
4. Runs a seeded lottery draw for period 2.
5. Registers a demo bridge facility and creates the winner's delivery plan.
6. Closes period 2, showing how the 12.000,00 TRY delivery is funded from pool
   cash, reserve, and bridge, plus the zero-tolerance conservation report.

The overview then shows the winner, funding bars, story steps, conservation
equation, and participant cards. **Kotayı aç** opens that participant's quota
in the Member view. Below the guided story, **Kayıtlı çalışma alanı** shows the
live lists loaded from the API: pools, quotas, delivery allocations, bridge
facilities, collateral, and defaults with current states and amounts. The tour
cards at the top of the page link directly to the relevant operator tabs.

## Views

- **Genel Bakış (Overview)**: product explanation, one-click demo story,
  funding breakdown, conservation report, participant shortcuts, and the live
  registered workspace lists.
- **Katılımcı (Member)**: choose a quota from the live API list (or use the
  advanced UUID lookup), review the pool, schedule, and payment status, and
  request an early exit from real paid-in principal. Operators see a
  **Tahsilat kaydet** action on every `PLANNED` or `DUE` installment that
  records the payment with an optional reference, updates the schedule and
  paid amount, and posts the ledger transaction. For installment-based exit
  plans, operators can settle each `PLANNED`/`DUE` exit installment with
  **Taksiti öde**; the plan and quota state refresh from the API response. Exit
  forms show Turkish reason labels with the raw `reason_code`,
  `policy_version`, and full API error details.
- **Operatör (Operator)**
  - **Kampanyalar**: create/edit DRAFT product campaigns, activate/archive,
    one-click sample campaigns (`KONUT-24`, `TASIT-60`, `GENEL-120`), and
    configure term, installment/target, delivery strategy, permissions, reserve
    target, and bridge assumptions.
  - **Havuzlar & Katılımcılar**: create, activate, and close pools; select
    live pools and quotas from dropdowns (advanced UUID lookup stays
    available); create quotas with a participant name (the client generates
    the UUID); transition quota states; revise future quota terms; transfer a
    quota to a new or existing participant with fee payer selection; create
    and list delivery allocation plans; run lottery draws on live pools.
  - **Likidite & Kapanış**: select pools from the live list, auto-load the
    liquidity position, configure the reserve target, list and create bridge
    facilities, open/draw/repay bridge tranches with Turkish action buttons,
    and close periods with the conservation report.
  - **Teminat & Temerrüt**: select live collateral and defaults, create
    collateral and default cases from quota/collateral dropdowns, record
    valuations and liens, release liens/collateral, and record audited default
    actions.
  - **Kayıt & Denetim**: audit log listing with actor/action/entity filters,
    policy evaluation trace listing with policy/version/decision filters,
    chart of accounts, ledger transaction lookup, and outbox event lookup/
    replay.
- **Simülasyon (Simulation)**: **Kampanya Simülasyon Stüdyosu** runs selected
  active campaigns under a deterministic scenario/seed/period/participant
  configuration against the isolated simulation database and compares cash,
  reserve, bridge, payouts, events, period tables, invariants, and report
  fingerprints; plus virtual clock controls (`+1 saat`, `+1 gün`, `+30 gün`),
  simulation-run lifecycle records, and invariant report JSON. Hidden and
  API-gated when demo mode is off (see `docs/simulator.md`).

## Money and contracts

All amounts use integer minor units. `lib/core/money.dart` formats money in
Turkish style (`12.000,00 TRY`) and parses both Turkish (`12.345,67`) and
dot-decimal (`12345.67`) input with integer math only; no floating-point
arithmetic is used for money. API int64 values are accepted as protojson
strings. Mutations include a fresh `idempotency_key` per attempt.

Shared formatters in `lib/core/formatting.dart` translate API states,
strategies, actions, and reason codes into Turkish labels while keeping the raw
API values available in technical badges and the overview's expandable
"Teknik kayıtlar" section.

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

- Cursor pagination is not in the public list APIs yet, so list selectors show
  every matching record returned by the server.
- No token persistence, refresh flow, or login screen yet.
- Native platforms are intentionally out of scope for now.
