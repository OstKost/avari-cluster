# Password reset and simplified password policy — 2026-12-23

- **Scope:** административное одобрение/отклонение сброса пароля, публичная заявка сброса, упрощение политики пароля до 6–256 символов с минимум одной буквой и одной цифрой; SDK, fixtures, Web ЛК/Admin LoginScreen, Admin/TMA «Заявки».
- **Environment:** macOS arm64, Go 1.27.5, isolated local fixtures/real single-node Node + synthetic data only.
- **Contract:** additive update; notice `_docs/development/release/e06-contract-v13-notice.md`, tag `contracts/e06-v13` not created. OpenAPI `backend/api/openapi.yaml` validates in `TestAuthOpenAPIContract`; Proto not changed; `node_storage_schema` unchanged (`auth.db` gets additive `auth_password_resets`).

## Commands and results

1. From `backend`:
   - `sh scripts/check-boundaries.sh` — PASS.
   - `go vet ./...` — PASS.
   - `go test -race ./...` — PASS (all packages; includes `TestValidatePasswordPolicy`, `TestPasswordResetStoreLifecycle`, `TestPasswordResetApprovalRejectPolicyAndSessionRevocation`, updated `TestRegistration*` and `TestAuthOpenAPIContract` with reset request validation).
2. From repository root:
   - `npm run verify` — PASS: lint 0 errors (11 pre-existing warnings), `tsc -b`, SDK unit 41/41, UI unit 10/10, builds `@avari/admin`, `@avari/web-lk`, `@avari/tma-user`.
   - `npm run e2e:fixtures` — PASS 25/25, including new `P10-LK-PASSWORD-RESET`, extended `P10-S02-05` (Admin password-reset kind + approve confirmation/history), and existing `P10-TMA-ADMIN`.
   - `npm run e2e:real:single` — PASS 19/19 against real synthetic `avari-node`; `P10-REAL-14`/`P10-REAL-15` updated for the new 6–256 password policy.
   - `git diff --check` — PASS (no whitespace errors).

## Not run / limitations

- `backend/scripts/check-compatibility.sh` was not run: `oasdiff` is not installed in the environment and the baseline `backend/api` path needs to be extracted from the chosen base commit. OpenAPI request/response contract is covered by `TestAuthOpenAPIContract`.
- No dedicated real-API browser E2E scenario was added specifically for password reset; the flow is covered by Go HTTP/store tests (including session revocation, audit no-secrets, generic unknown/inactive response, stale trust and conflict/idempotency) and by fixtures SDK/UI tests.
- Multinode real E2E was not run for this change.
- SQLite migration is additive (`CREATE TABLE/INDEX IF NOT EXISTS` in `auth.db`); no VM upgrade rehearsal was run because `node_storage_schema` (`node.db`) did not change.
