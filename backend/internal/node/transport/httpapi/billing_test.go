package httpapi_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
	"github.com/OstKost/avari-cluster/backend/internal/node/transport/httpapi"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
	"github.com/getkin/kin-openapi/openapi3"
)

type billingFixture struct {
	f         *authFixture
	registry  *fakeClientRegistry
	admin     *http.Cookie
	adminCSRF string
	user      *http.Cookie
	userCSRF  string
}

func newBillingFixture(t *testing.T) *billingFixture {
	t.Helper()
	f := newAuthFixture(t)
	registry := &fakeClientRegistry{active: map[string]bool{}}
	if err := httpapi.RegisterClientRoutes(f.mux, &httpapi.ClientAPI{
		Auth: f.auth, Store: f.storage, Registry: registry, NodeID: "node-a", ClusterID: "lab",
		Now: func() time.Time { return f.now },
	}); err != nil {
		t.Fatal(err)
	}
	// Enforce the same independent grant v3 verification as production composition.
	rootPub := f.root.Public().(ed25519.PublicKey)
	f.auth.VerifyGrant = func(ctx context.Context, token string, cmd trust.SessionCommand, role string) error {
		g, err := trust.VerifySessionCommand(ctx, fixtureRegistry{f}, rootPub, "lab", token, cmd, f.now)
		if err != nil {
			return err
		}
		if role != "" && g.Role != role {
			return trust.ErrUnauthorized
		}
		return nil
	}
	_, adminCookie, adminCSRF := f.login("admin", "correct horse battery staple")
	if adminCookie == nil {
		t.Fatal("admin login failed")
	}
	_, userCookie, userCSRF := f.login("user", "correct horse battery staple")
	if userCookie == nil {
		t.Fatal("user login failed")
	}
	// A second account for foreign-payment/ownership checks.
	if err := f.store.Create(context.Background(), accounts.Account{
		ActorID: "user-2", Login: "user2", PasswordHash: "synthetic-hash-placeholder", Role: "user",
	}); err != nil {
		t.Fatal(err)
	}
	return &billingFixture{f: f, registry: registry, admin: adminCookie, adminCSRF: adminCSRF, user: userCookie, userCSRF: userCSRF}
}

func (b *billingFixture) grant(actorID, role, action string) (string, string) {
	b.f.t.Helper()
	id := "g-" + actorID + "-" + strings.NewReplacer(":", "-", "_", "-").Replace(action)
	g := trust.GrantV3{
		Typ: trust.GrantV3Type, Cluster: "lab", GrantID: id, ActorID: actorID,
		OwnerID: "node-a", ProfileID: "*", Action: action, Role: role,
		NotBefore: b.f.now.Add(-time.Minute).Unix(), NotAfter: b.f.now.Add(time.Hour).Unix(),
	}
	token, err := trust.SignGrantV3(b.f.root, g)
	if err != nil {
		b.f.t.Fatal(err)
	}
	b.f.active[id] = token
	return id, token
}

func (b *billingFixture) command(actorID, role, action string, payload string, cookie *http.Cookie, csrf string, opID string) *httptest.ResponseRecorder {
	b.f.t.Helper()
	gid, token := b.grant(actorID, role, action)
	return b.commandWithGrant(actorID, action, payload, cookie, csrf, opID, gid, token)
}

func (b *billingFixture) commandWithGrant(actorID, action, payload string, cookie *http.Cookie, csrf, opID, grantID, token string) *httptest.ResponseRecorder {
	b.f.t.Helper()
	sum := sha256.Sum256([]byte(payload))
	cmd := trust.SessionCommand{
		V: "avari-session-command-v1", Cluster: "lab", OperationID: opID, ActorID: actorID,
		GrantID: grantID, Action: action, OwnerID: "node-a", ProfileID: "-",
		ExpectedVersion: 0, PayloadSHA256: hex.EncodeToString(sum[:]),
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(map[string]any{"grant": token, "command": cmd, "payload": json.RawMessage(payload)}); err != nil {
		b.f.t.Fatal(err)
	}
	return b.f.do(http.MethodPost, "/api/v1/session/commands", buf.String(), map[string]string{
		"Content-Type": "application/json", "Origin": testOrigin, "X-Avari-CSRF": csrf,
	}, cookie)
}

func decodeBillingJSON(t *testing.T, w *httptest.ResponseRecorder, dst any) {
	t.Helper()
	if err := json.Unmarshal(w.Body.Bytes(), dst); err != nil {
		t.Fatalf("decode %s: %v", w.Body.String(), err)
	}
}

func TestBillingVerticalSliceHTTP(t *testing.T) {
	b := newBillingFixture(t)
	f := b.f
	// Raise rate limit for the long functional flow; dedicated test covers 429.
	f.auth.BillingRateLimit = 100
	f.auth.BillingRateWindow = time.Hour

	// User read without grant -> 403; with grant -> 200 with Node-owned default status.
	if w := f.do(http.MethodGet, "/api/v1/self/billing", "", nil, b.user); w.Code != http.StatusForbidden {
		t.Fatalf("self billing without grant: %d %s", w.Code, w.Body.String())
	}
	if w := f.do(http.MethodGet, "/api/v1/self/billing", "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("self billing without session: %d", w.Code)
	}
	b.registry.active["user-1|self:balance:read"] = true
	w := f.do(http.MethodGet, "/api/v1/self/billing", "", nil, b.user)
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("self billing: %d %s headers=%v", w.Code, w.Body.String(), w.Header())
	}
	var self storage.BillingStatus
	decodeBillingJSON(t, w, &self)
	if self.OwnerID != "node-a" || self.ActorID != "user-1" || self.Status != storage.BillingStatusDue || !self.IsDue ||
		self.Currency != "RUB" || self.RecommendedAmountKopecks != 20000 || self.PeriodDays != 30 || len(self.History) != 0 || self.History == nil {
		t.Fatalf("initial self billing: %+v", self)
	}
	// Admin overview needs admin role + billing:read + grant.
	if w := f.do(http.MethodGet, "/api/v1/billing", "", nil, b.user); w.Code != http.StatusForbidden {
		t.Fatalf("user admin overview: %d", w.Code)
	}
	if w := f.do(http.MethodGet, "/api/v1/billing", "", nil, b.admin); w.Code != http.StatusForbidden {
		t.Fatalf("admin overview without grant: %d", w.Code)
	}
	b.registry.active["admin-1|billing:read"] = true
	w = f.do(http.MethodGet, "/api/v1/billing", "", nil, b.admin)
	if w.Code != http.StatusOK {
		t.Fatalf("admin overview: %d %s", w.Code, w.Body.String())
	}
	var overview storage.BillingAdminOverview
	decodeBillingJSON(t, w, &overview)
	if overview.OwnerID != "node-a" || overview.Summary.Currency != "RUB" || overview.Payments == nil || overview.Topups == nil || len(overview.Payments) != 0 {
		t.Fatalf("initial overview: %+v", overview)
	}

	// Admin configure settings: requires fresh trust (critical), CSRF, trusted Origin, strict JSON.
	configPayload := `{"currency":"RUB","recommended_amount_kopecks":25000,"period_days":30,"sbp_phone":"+7 (900) 000-00-00","sbp_bank":"Т-Банк","payment_note":"Переведите сумму и отправьте подтверждение"}`
	gid, token := b.grant("admin-1", "web-admin", "billing:configure")
	if w := f.do(http.MethodPost, "/api/v1/session/commands", "", map[string]string{}, b.admin); w.Code >= 500 {
		t.Fatalf("unexpected empty command status: %d", w.Code)
	}
	// Missing CSRF / untrusted Origin must be rejected before mutation.
	if w := b.commandWithGrant("admin-1", "billing:configure", configPayload, b.admin, "", "op-config-nocsrf", gid, token); w.Code != http.StatusForbidden {
		t.Fatalf("missing CSRF: %d %s", w.Code, w.Body.String())
	}
	f.fresh = false
	if w := b.commandWithGrant("admin-1", "billing:configure", configPayload, b.admin, b.adminCSRF, "op-config-stale", gid, token); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "stale_trust") {
		t.Fatalf("stale trust configure: %d %s", w.Code, w.Body.String())
	}
	f.fresh = true
	w = b.commandWithGrant("admin-1", "billing:configure", configPayload, b.admin, b.adminCSRF, "op-config", gid, token)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"status":"Applied"`) || !strings.Contains(w.Body.String(), `"operation_id":"op-config"`) {
		t.Fatalf("configure: %d %s", w.Code, w.Body.String())
	}
	// Same operation id and payload is idempotent.
	w = b.commandWithGrant("admin-1", "billing:configure", configPayload, b.admin, b.adminCSRF, "op-config", gid, token)
	if w.Code != http.StatusOK {
		t.Fatalf("configure replay: %d %s", w.Code, w.Body.String())
	}
	// Same operation id with different payload -> 409.
	changedConfig := strings.Replace(configPayload, "25000", "30000", 1)
	if w := b.command("admin-1", "web-admin", "billing:configure", changedConfig, b.admin, b.adminCSRF, "op-config"); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), `"error":"operation ID conflict"`) {
		t.Fatalf("configure conflict: %d %s", w.Code, w.Body.String())
	}
	// Unknown field -> 400; invalid values -> 400.
	if w := b.command("admin-1", "web-admin", "billing:configure", `{"currency":"RUB","recommended_amount_kopecks":25000,"period_days":30,"sbp_phone":"x","sbp_bank":"y","payment_note":"z","admin":true}`, b.admin, b.adminCSRF, "op-bad-field"); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"error":"invalid request"`) {
		t.Fatalf("unknown field: %d %s", w.Code, w.Body.String())
	}
	if w := b.command("admin-1", "web-admin", "billing:configure", `{"currency":"rub","recommended_amount_kopecks":25000,"period_days":30,"sbp_phone":"x","sbp_bank":"y","payment_note":""}`, b.admin, b.adminCSRF, "op-bad-currency"); w.Code != http.StatusBadRequest {
		t.Fatalf("bad currency: %d %s", w.Code, w.Body.String())
	}

	// User sees configured requisites on read.
	w = f.do(http.MethodGet, "/api/v1/self/billing", "", nil, b.user)
	decodeBillingJSON(t, w, &self)
	if self.RecommendedAmountKopecks != 25000 || self.Requisites.SBPPhone != "+7 (900) 000-00-00" || self.Requisites.SBPBank != "Т-Банк" || self.Requisites.PaymentNote == "" {
		t.Fatalf("configured self billing: %+v", self)
	}

	// User snooze while due; repeated operation is idempotent and invalid days rejected.
	snoozePayload := `{"days":3}`
	gid, token = b.grant("user-1", "user", "self:billing:snooze")
	w = b.commandWithGrant("user-1", "self:billing:snooze", snoozePayload, b.user, b.userCSRF, "op-snooze-1", gid, token)
	if w.Code != http.StatusOK {
		t.Fatalf("snooze: %d %s", w.Code, w.Body.String())
	}
	w = f.do(http.MethodGet, "/api/v1/self/billing", "", nil, b.user)
	decodeBillingJSON(t, w, &self)
	if self.Status != storage.BillingStatusSnoozed || self.IsDue || self.SnoozedUntil == nil {
		t.Fatalf("snoozed status: %+v", self)
	}
	if w := b.commandWithGrant("user-1", "self:billing:snooze", `{"days":0}`, b.user, b.userCSRF, "op-snooze-bad", gid, token); w.Code != http.StatusBadRequest {
		t.Fatalf("bad snooze: %d", w.Code)
	}
	if w := b.commandWithGrant("user-1", "self:billing:snooze", snoozePayload, b.user, b.userCSRF, "op-snooze-1", gid, token); w.Code != http.StatusOK {
		t.Fatalf("snooze replay: %d %s", w.Code, w.Body.String())
	}

	// User submits payment: pending, integer kopecks only, strict JSON, rate-limited, single pending.
	gid, token = b.grant("user-1", "user", "self:billing:pay")
	payPayload := `{"amount_kopecks":25000,"note":"<script>alert(1)</script> перевод по СБП"}`
	if w := b.commandWithGrant("user-1", "self:billing:pay", payPayload, b.user, "", "op-pay-nocsrf", gid, token); w.Code != http.StatusForbidden {
		t.Fatalf("pay missing csrf: %d", w.Code)
	}
	if w := b.commandWithGrant("user-1", "self:billing:pay", `{"amount_kopecks":0,"note":""}`, b.user, b.userCSRF, "op-pay-zero", gid, token); w.Code != http.StatusBadRequest {
		t.Fatalf("pay zero: %d %s", w.Code, w.Body.String())
	}
	if w := b.commandWithGrant("user-1", "self:billing:pay", `{"amount_kopecks":-100,"note":""}`, b.user, b.userCSRF, "op-pay-neg", gid, token); w.Code != http.StatusBadRequest {
		t.Fatalf("pay negative: %d", w.Code)
	}
	if w := b.commandWithGrant("user-1", "self:billing:pay", `{"amount_kopecks":100000001,"note":""}`, b.user, b.userCSRF, "op-pay-huge", gid, token); w.Code != http.StatusBadRequest {
		t.Fatalf("pay overflow: %d", w.Code)
	}
	if w := b.commandWithGrant("user-1", "self:billing:pay", `{"amount_kopecks":200.5,"note":""}`, b.user, b.userCSRF, "op-pay-float", gid, token); w.Code != http.StatusBadRequest {
		t.Fatalf("pay float: %d", w.Code)
	}
	if w := b.commandWithGrant("user-1", "self:billing:pay", `{"amount_kopecks":25000,"note":"x","extra":1}`, b.user, b.userCSRF, "op-pay-unknown", gid, token); w.Code != http.StatusBadRequest {
		t.Fatalf("pay unknown field: %d", w.Code)
	}
	w = b.commandWithGrant("user-1", "self:billing:pay", payPayload, b.user, b.userCSRF, "op-pay-1", gid, token)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"status":"Applied"`) || !strings.Contains(w.Body.String(), `"payment_id":1`) {
		t.Fatalf("pay: %d %s", w.Code, w.Body.String())
	}
	w = b.commandWithGrant("user-1", "self:billing:pay", payPayload, b.user, b.userCSRF, "op-pay-1", gid, token)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"payment_id":1`) {
		t.Fatalf("pay replay: %d %s", w.Code, w.Body.String())
	}
	if w := b.commandWithGrant("user-1", "self:billing:pay", strings.Replace(payPayload, "25000", "26000", 1), b.user, b.userCSRF, "op-pay-1", gid, token); w.Code != http.StatusConflict {
		t.Fatalf("pay replay different payload: %d %s", w.Code, w.Body.String())
	}
	if w := b.command("user-1", "user", "self:billing:pay", `{"amount_kopecks":25000,"note":"second"}`, b.user, b.userCSRF, "op-pay-2"); w.Code != http.StatusConflict {
		t.Fatalf("second pending: %d %s", w.Code, w.Body.String())
	}
	// A user cannot perform admin mutations even with a signed grant attempt: the role/action scope is validated at issuance.
	if _, err := trust.SignGrantV3(f.root, trust.GrantV3{
		Typ: trust.GrantV3Type, Cluster: "lab", GrantID: "g-bad-admin-self", ActorID: "admin-1", OwnerID: "node-a", ProfileID: "*",
		Action: "self:billing:pay", Role: "web-admin", NotBefore: f.now.Unix() - 60, NotAfter: f.now.Add(time.Hour).Unix(),
	}); err == nil {
		t.Fatal("admin grant with user-only action must be rejected")
	}
	if _, err := trust.SignGrantV3(f.root, trust.GrantV3{
		Typ: trust.GrantV3Type, Cluster: "lab", GrantID: "g-bad-user-review", ActorID: "user-1", OwnerID: "node-a", ProfileID: "*",
		Action: "billing:review", Role: "user", NotBefore: f.now.Unix() - 60, NotAfter: f.now.Add(time.Hour).Unix(),
	}); err == nil {
		t.Fatal("user grant with admin action must be rejected")
	}

	// Pending status and history contain the raw note; the client escapes it (no HTML interpretation).
	w = f.do(http.MethodGet, "/api/v1/self/billing", "", nil, b.user)
	decodeBillingJSON(t, w, &self)
	if self.Status != storage.BillingStatusPending || self.IsDue || len(self.History) != 1 ||
		self.History[0].Status != storage.BillingPaymentPending || self.History[0].Note != `<script>alert(1)</script> перевод по СБП` {
		t.Fatalf("pending self status: %+v", self)
	}
	paymentID := self.History[0].ID

	// Admin overview shows pending claim and settings.
	w = f.do(http.MethodGet, "/api/v1/billing", "", nil, b.admin)
	decodeBillingJSON(t, w, &overview)
	if overview.Summary.PendingCount != 1 || overview.Summary.UsersWithPending != 1 || len(overview.Payments) != 1 ||
		overview.Payments[0].ID != paymentID || overview.Settings.RecommendedAmountKopecks != 25000 {
		t.Fatalf("overview pending: %+v", overview)
	}

	// Admin review: grant + fresh trust; confirm and idempotent replay; no re-confirm.
	gid, token = b.grant("admin-1", "web-admin", "billing:review")
	f.fresh = false
	confirmPayload := `{"payment_id":1,"decision":"confirm","reason":""}`
	if w := b.commandWithGrant("admin-1", "billing:review", confirmPayload, b.admin, b.adminCSRF, "op-review-stale", gid, token); w.Code != http.StatusForbidden {
		t.Fatalf("review stale: %d %s", w.Code, w.Body.String())
	}
	f.fresh = true
	w = b.commandWithGrant("admin-1", "billing:review", confirmPayload, b.admin, b.adminCSRF, "op-review-1", gid, token)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"status":"Applied"`) {
		t.Fatalf("review confirm: %d %s", w.Code, w.Body.String())
	}
	if w := b.commandWithGrant("admin-1", "billing:review", confirmPayload, b.admin, b.adminCSRF, "op-review-1", gid, token); w.Code != http.StatusOK {
		t.Fatalf("review replay: %d %s", w.Code, w.Body.String())
	}
	if w := b.command("admin-1", "web-admin", "billing:review", confirmPayload, b.admin, b.adminCSRF, "op-review-2"); w.Code != http.StatusConflict {
		t.Fatalf("second review: %d %s", w.Code, w.Body.String())
	}
	// Confirm with non-empty reason rejected.
	w = f.do(http.MethodGet, "/api/v1/self/billing", "", nil, b.user)
	decodeBillingJSON(t, w, &self)
	if self.Status != storage.BillingStatusPaid || self.IsDue || self.DaysRemaining != 30 || self.LastPaidAt == nil ||
		self.History[0].Status != storage.BillingPaymentConfirmed || self.History[0].ReviewedBy != "admin-1" || self.History[0].PeriodStart == nil || self.History[0].PeriodEnd == nil {
		t.Fatalf("paid self status: %+v", self)
	}
	confirmedID := self.History[0].ID

	// Reject flow: submit a new payment, reject without reason -> 400, with reason -> 200.
	rejectPayPayload := `{"amount_kopecks":10000,"note":"ошибочный перевод"}`
	gid, token = b.grant("user-1", "user", "self:billing:pay")
	if w := b.commandWithGrant("user-1", "self:billing:pay", rejectPayPayload, b.user, b.userCSRF, "op-pay-reject", gid, token); w.Code != http.StatusOK {
		t.Fatalf("second user pay: %d %s", w.Code, w.Body.String())
	}
	w = f.do(http.MethodGet, "/api/v1/self/billing", "", nil, b.user)
	decodeBillingJSON(t, w, &self)
	if self.Status != storage.BillingStatusPending || len(self.History) != 2 {
		t.Fatalf("second pending status: %+v", self)
	}
	rejectID := self.History[0].ID
	gid, token = b.grant("admin-1", "web-admin", "billing:review")
	f.fresh = true
	if w := b.commandWithGrant("admin-1", "billing:review", `{"payment_id":2,"decision":"reject","reason":"  "}`, b.admin, b.adminCSRF, "op-reject-empty", gid, token); w.Code != http.StatusBadRequest {
		t.Fatalf("reject empty reason: %d %s", w.Code, w.Body.String())
	}
	rejectPayload := `{"payment_id":2,"decision":"reject","reason":"Не найден перевод"}`
	w = b.commandWithGrant("admin-1", "billing:review", rejectPayload, b.admin, b.adminCSRF, "op-reject-1", gid, token)
	if w.Code != http.StatusOK {
		t.Fatalf("reject: %d %s", w.Code, w.Body.String())
	}
	w = f.do(http.MethodGet, "/api/v1/self/billing", "", nil, b.user)
	decodeBillingJSON(t, w, &self)
	if self.Status != storage.BillingStatusPaid { // previous confirmed payment keeps period paid
		t.Fatalf("status after reject while paid: %+v", self)
	}
	if self.History[0].ID != rejectID || self.History[0].Status != storage.BillingPaymentRejected || self.History[0].RejectionReason != "Не найден перевод" || self.History[0].ReviewedAt == nil {
		t.Fatalf("rejected history: %+v", self.History[0])
	}

	// Payment detail ownership: user reads own; admin reads any; foreign user gets 403.
	w = f.do(http.MethodGet, "/api/v1/billing/payments/"+itoa(confirmedID), "", nil, b.user)
	if w.Code != http.StatusOK {
		t.Fatalf("own payment detail: %d %s", w.Code, w.Body.String())
	}
	if w := f.do(http.MethodGet, "/api/v1/billing/payments/9999", "", nil, b.user); w.Code != http.StatusNotFound {
		t.Fatalf("missing payment detail: %d", w.Code)
	}
	if w := f.do(http.MethodGet, "/api/v1/billing/payments/abc", "", nil, b.user); w.Code != http.StatusBadRequest {
		t.Fatalf("bad payment id: %d", w.Code)
	}

	// Manual admin payment for another actor (requires billing:adjust + fresh trust), then foreign access 403.
	f.fresh = true
	manualPayload := `{"actor_id":"user-2","amount_kopecks":30000,"note":"наличные","period_days":0}`
	w = b.command("admin-1", "web-admin", "billing:adjust", manualPayload, b.admin, b.adminCSRF, "op-manual-1")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"payment_id"`) {
		t.Fatalf("manual payment: %d %s", w.Code, w.Body.String())
	}
	var manualResult struct {
		PaymentID int64 `json:"payment_id"`
	}
	decodeBillingJSON(t, w, &manualResult)
	if manualResult.PaymentID <= 0 {
		t.Fatalf("manual payment id: %s", w.Body.String())
	}
	if w := b.command("admin-1", "web-admin", "billing:adjust", manualPayload, b.admin, b.adminCSRF, "op-manual-1"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"payment_id":`+itoa(manualResult.PaymentID)) {
		t.Fatalf("manual replay: %d %s", w.Code, w.Body.String())
	}
	if w := b.command("admin-1", "web-admin", "billing:adjust", `{"actor_id":"missing-actor","amount_kopecks":100,"note":"","period_days":0}`, b.admin, b.adminCSRF, "op-manual-missing"); w.Code != http.StatusNotFound {
		t.Fatalf("manual missing actor: %d %s", w.Code, w.Body.String())
	}
	if w := b.command("admin-1", "web-admin", "billing:adjust", `{"actor_id":"user-1","amount_kopecks":-1,"note":"","period_days":0}`, b.admin, b.adminCSRF, "op-manual-neg"); w.Code != http.StatusBadRequest {
		t.Fatalf("manual negative: %d %s", w.Code, w.Body.String())
	}
	w = f.do(http.MethodGet, "/api/v1/billing/payments/"+itoa(manualResult.PaymentID), "", nil, b.user)
	if w.Code != http.StatusForbidden {
		t.Fatalf("foreign payment detail: %d %s", w.Code, w.Body.String())
	}
	if w := f.do(http.MethodGet, "/api/v1/billing/payments/"+itoa(manualResult.PaymentID), "", nil, b.admin); w.Code != http.StatusOK {
		t.Fatalf("admin payment detail: %d", w.Code)
	}

	// Billing audit endpoint: admin grant only, records actor/action/payment without secrets/notes.
	if w := f.do(http.MethodGet, "/api/v1/billing/audit", "", nil, b.user); w.Code != http.StatusForbidden {
		t.Fatalf("user audit: %d", w.Code)
	}
	w = f.do(http.MethodGet, "/api/v1/billing/audit", "", nil, b.admin)
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("billing audit: %d %s", w.Code, w.Body.String())
	}
	var audit struct {
		OwnerID string                      `json:"owner_id"`
		Entries []storage.BillingAuditEntry `json:"entries"`
	}
	decodeBillingJSON(t, w, &audit)
	if audit.OwnerID != "node-a" || len(audit.Entries) < 6 {
		t.Fatalf("audit body: %+v", audit)
	}
	rawAudit := w.Body.String()
	actions := map[string]bool{}
	for _, e := range audit.Entries {
		actions[e.Action] = true
	}
	for _, want := range []string{"settings_updated", "payment_submitted", "payment_confirmed", "payment_rejected", "payment_recorded_admin", "reminder_snoozed"} {
		if !actions[want] {
			t.Fatalf("audit missing %s: %+v", want, actions)
		}
	}
	for _, forbidden := range []string{"script", "по СБП", "ошибочный перевод", "grant", "csrf", cookieValue(b.admin), cookieValue(b.user), "correct horse"} {
		if forbidden != "" && strings.Contains(rawAudit, forbidden) {
			t.Fatalf("audit leaked %q: %s", forbidden, rawAudit)
		}
	}
}

func TestBillingRateLimitHTTP(t *testing.T) {
	b := newBillingFixture(t)
	b.f.auth.BillingRateLimit = 2
	b.f.auth.BillingRateWindow = time.Minute
	gid, token := b.grant("user-1", "user", "self:billing:pay")
	payload := `{"amount_kopecks":10000,"note":"rate"}`
	for i, op := range []string{"op-rate-1", "op-rate-2"} {
		w := b.commandWithGrant("user-1", "self:billing:pay", payload, b.user, b.userCSRF, op, gid, token)
		if i == 0 && w.Code != http.StatusOK {
			t.Fatalf("first rate payment: %d %s", w.Code, w.Body.String())
		}
		// Second gets 409 pending (counted by limiter), still not 429.
		if i == 1 && w.Code != http.StatusConflict {
			t.Fatalf("second rate payment: %d %s", w.Code, w.Body.String())
		}
	}
	w := b.commandWithGrant("user-1", "self:billing:pay", payload, b.user, b.userCSRF, "op-rate-3", gid, token)
	if w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), "rate_limited") {
		t.Fatalf("rate limited: %d %s", w.Code, w.Body.String())
	}
	// After the window it is allowed again (pending conflict, not 429).
	b.f.now = b.f.now.Add(2 * time.Minute)
	w = b.commandWithGrant("user-1", "self:billing:pay", payload, b.user, b.userCSRF, "op-rate-4", gid, token)
	if w.Code != http.StatusConflict {
		t.Fatalf("after window: %d %s", w.Code, w.Body.String())
	}
}

func TestBillingOpenAPIContract(t *testing.T) {
	ctx := context.Background()
	doc, err := openapi3.NewLoader().LoadFromFile(filepath.Join("..", "..", "..", "..", "api", "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Validate(ctx); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		"/api/v1/billing", "/api/v1/self/billing", "/api/v1/billing/payments/{id}",
		"/api/v1/billing/audit", "/api/v1/session/commands",
	} {
		if doc.Paths.Find(path) == nil {
			t.Fatalf("missing OpenAPI path %s", path)
		}
	}
	validate := func(name string, body []byte) {
		t.Helper()
		var value any
		if err := json.Unmarshal(body, &value); err != nil {
			t.Fatalf("%s decode: %v (%s)", name, err, body)
		}
		schema := doc.Components.Schemas[name]
		if schema == nil || schema.Value == nil {
			t.Fatalf("missing schema %s", name)
		}
		if err := schema.Value.VisitJSON(value); err != nil {
			t.Fatalf("%s schema: %v (%s)", name, err, body)
		}
	}
	b := newBillingFixture(t)
	f := b.f
	f.auth.BillingRateLimit = 100
	b.registry.active["user-1|self:balance:read"] = true
	w := f.do(http.MethodGet, "/api/v1/self/billing", "", nil, b.user)
	if w.Code != http.StatusOK {
		t.Fatalf("self billing: %d %s", w.Code, w.Body.String())
	}
	validate("BillingStatus", w.Body.Bytes())
	b.registry.active["admin-1|billing:read"] = true
	w = f.do(http.MethodGet, "/api/v1/billing", "", nil, b.admin)
	if w.Code != http.StatusOK {
		t.Fatalf("admin billing: %d %s", w.Code, w.Body.String())
	}
	validate("BillingAdminOverview", w.Body.Bytes())
	w = f.do(http.MethodGet, "/api/v1/billing/audit", "", nil, b.admin)
	if w.Code != http.StatusOK {
		t.Fatalf("billing audit: %d %s", w.Code, w.Body.String())
	}
	validate("BillingAuditList", w.Body.Bytes())
	f.fresh = true
	configPayload := `{"currency":"RUB","recommended_amount_kopecks":25000,"period_days":30,"sbp_phone":"+7 (900) 000-00-00","sbp_bank":"Т-Банк","payment_note":"Перевод"}`
	w = b.command("admin-1", "web-admin", "billing:configure", configPayload, b.admin, b.adminCSRF, "op-contract-config")
	if w.Code != http.StatusOK {
		t.Fatalf("configure: %d %s", w.Code, w.Body.String())
	}
	validate("BillingMutationApplied", w.Body.Bytes())
	payPayload := `{"amount_kopecks":25000,"note":"оплата"}`
	w = b.command("user-1", "user", "self:billing:pay", payPayload, b.user, b.userCSRF, "op-contract-pay")
	if w.Code != http.StatusOK {
		t.Fatalf("pay: %d %s", w.Code, w.Body.String())
	}
	validate("BillingMutationApplied", w.Body.Bytes())
	var applied struct {
		PaymentID int64 `json:"payment_id"`
	}
	decodeBillingJSON(t, w, &applied)
	w = f.do(http.MethodGet, "/api/v1/billing/payments/"+itoa(applied.PaymentID), "", nil, b.user)
	if w.Code != http.StatusOK {
		t.Fatalf("payment detail: %d %s", w.Code, w.Body.String())
	}
	validate("BillingPayment", w.Body.Bytes())
}

func itoa(n int64) string {
	raw, _ := json.Marshal(n)
	return string(raw)
}

func cookieValue(c *http.Cookie) string {
	if c == nil {
		return ""
	}
	return c.Value
}
