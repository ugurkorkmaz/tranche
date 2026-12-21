# Tranche web client

Flutter web client for member, operator, and admin views. The code lives
under `frontend/` and targets the web platform only. Native mobile and desktop
platforms will be added later.

The client calls the Tranche gRPC-Gateway REST API using the generated
OpenAPI contract (snake_case field names, scaled integer money, protobuf JSON
timestamps and durations).

The product UI ships Turkish and English copy. Primary screens lead with
money, installments, participation fee, payment status, and delivery status;
raw IDs, reason codes, and policy versions are kept out of the main flows.

## Requirements

- Flutter 3.50.1 or newer on the stable channel (Dart 3.14 or newer).
- A running Tranche API server (`go run ./cmd/tranche serve`).

## Run locally

Start PostgreSQL, apply migrations, and start the API:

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
- **Demo mode**: simulation tooling is not part of the product UI. Demo-only
  APIs stay gated server-side by `TRANCHE_DEMO_MODE`.
- **Language**: Turkish and English are available from the login screen and the
  top bar. The choice is persisted in `localStorage`; browsers with a Turkish
  locale default to Turkish, others to English.
- Role hierarchy is `member < operator < admin`. The product has three
  role-gated panels: Member (`member`), Operator (`operator`), and Admin
  (`admin`); admins satisfy operator permissions and can open both the Operator
  and Admin panels.
- Signing out from the account dialog clears the stored browser token.

## Overview and guided demo

`Genel Bakış` is the default landing view. It explains the savings-pool model in
plain Turkish or English: participants pay installments into a pool, a lottery
or order selects who receives a delivery, participation fee is the company's
income, and liquidity layers protect the pool. A banner makes clear that no
payment channel is connected and collections are recorded manually in the demo.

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

The overview then shows the winner, funding bars, story steps, balance check,
and participant cards. **Planı aç** opens that participant's plan in the Member
view. Below the guided story, **Kayıtlı kayıtlar** shows the live lists loaded
from the API: pools, member plans, deliveries, bridge funding, collateral, and
defaults with current states and amounts. The action cards link directly to the
relevant operator tabs.

## Views

- **Genel Bakış (Overview)**: product explanation, one-click demo story,
  funding breakdown, balance check, member shortcuts, and the live saved
  records.
- **Katılımcı (Member)** – **Katılımcı paneli**: pick a saved plan and see
  target amount, paid/remaining installments, monthly installment, total and
  collected/outstanding participation fee, total cost, next payment date, and
  delivery status. The installment table separates installment, participation
  fee, and total payment per period. Operators see **Tahsilat kaydet** on
  `PLANNED`/`DUE` rows; recording splits the payment between participant
  savings and `org_fee_revenue` on the server and marks it clearly as a manual
  demo collection. Early exit uses plain-language forms; installment-based exit
  plans can settle each installment with **Taksiti öde**.
- **Operatör (Operator)** – **Operatör paneli**:
  - **Kampanyalar (görüntüle)**: read-only list of active campaigns with
    participation fee terms; **Bu kampanyayı kullan** preselects the campaign
    and fills the new plan form. Campaign and fee pricing is edited in Admin.
  - **Havuzlar & Planlar**: create, activate, and close pools; select live
    pools and plans; create member plans with target, installment, term,
    delivery method, and participation fee; transition states; revise future
    terms; transfer to a new or existing member; create delivery plans and run
    lottery draws. Raw UUID lookups stay under collapsed advanced sections.
  - **Likidite & Kapanış**: liquidity position, reserve target, bridge
    facilities, open/draw/repay bridge tranches, and period close with the
    balance report.
  - **Teminat & Temerrüt**: collateral, valuations, liens, release, defaults,
    and audited default actions.
  - **Kayıt & Denetim**: audit log, policy evaluation traces, chart of
    accounts, ledger transaction lookup, and outbox event replay.
- **Yönetim (Admin)** – **Yönetim paneli**:
  - **Şirket Özeti**: collected/expected/outstanding participation fee, total
    collections, active campaigns and pools, member plans, deliveries, and
    open defaults.
  - **Kampanyalar ve Fiyatlandırma**: create/edit/activate/archive campaigns,
    one-click sample campaigns (`KONUT-24`, `TASIT-60`, `GENEL-120`), and
    define term, installment/target, delivery method, permissions, reserve and
    bridge assumptions, and participation fee (fixed and/or percentage) with a
    live total-fee and total-member-cost preview.
  - **Kullanıcılar ve Yetkiler**: signed-in account, role hierarchy, role
    capabilities, GitHub role-mapping configuration, and local preview role
    switch when auth is disabled.
  - **Kayıtlar ve Denetim**: the audit/ledger/outbox workspace.
  - **Sistem Durumu**: server connection, auth mode, GitHub OAuth and demo
    flags, language, saved record counts, and the manual-collection notice.

## Money and contracts

All amounts use integer minor units. `lib/core/money.dart` formats money in
Turkish style (`12.000,00 TRY`) and parses both Turkish (`12.345,67`) and
dot-decimal (`12345.67`) input with integer math only; no floating-point
arithmetic is used for money. API int64 values are accepted as protojson
strings. Mutations include a fresh `idempotency_key` per attempt.

Shared formatters in `lib/core/formatting.dart` translate API states,
strategies, actions, and reason codes into Turkish or English labels.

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
- OAuth access tokens are not refreshed yet; when a session expires, the user
  signs in again with GitHub.
- Native platforms are intentionally out of scope for now.
