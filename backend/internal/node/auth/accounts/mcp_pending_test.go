package accounts_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
)

func pendingDigest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func pendingInput(actorID, opID, digest string, now time.Time) accounts.CreateMCPPendingActionInput {
	return accounts.CreateMCPPendingActionInput{
		ActorID: actorID, TokenID: "mcp-token-1", OperationID: opID,
		Tool: "prepare_create_profile", TargetID: "p-" + opID,
		Params: []byte(`{"name":"Laptop","protocol":"awg"}`), ParamsDigest: digest,
		Summary: "Создать профиль «Laptop» (awg, Direct)", TTL: accounts.MCPPendingActionTTL, Now: now,
	}
}

func TestMCPPendingActionCreateIdempotencyConflictAndAudit(t *testing.T) {
	ctx := context.Background()
	store, _ := openMCPTokenStore(t)
	now := time.Unix(1_800_000_000, 0)
	digest := pendingDigest("same-args")

	first, err := store.CreateMCPPendingAction(ctx, pendingInput("user-1", "op-1", digest, now))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(first.ID, "mcpact-") || first.Status != accounts.MCPPendingStatusPending ||
		first.ExpiresAt != now.Add(accounts.MCPPendingActionTTL).Unix() || first.ActorID != "user-1" || first.TokenID != "mcp-token-1" {
		t.Fatalf("created action: %+v", first)
	}
	// Same actor + operation + digest is idempotent and returns the same action.
	replay, err := store.CreateMCPPendingAction(ctx, pendingInput("user-1", "op-1", digest, now.Add(time.Minute)))
	if err != nil {
		t.Fatal(err)
	}
	if replay.ID != first.ID || replay.Status != accounts.MCPPendingStatusPending {
		t.Fatalf("replay action: %+v", replay)
	}
	// Same operation id with different parameters conflicts without mutation.
	if _, err := store.CreateMCPPendingAction(ctx, pendingInput("user-1", "op-1", pendingDigest("other-args"), now)); !errors.Is(err, accounts.ErrMCPActionConflict) {
		t.Fatalf("different digest: %v", err)
	}
	// The operation id scope is per actor, never global.
	other, err := store.CreateMCPPendingAction(ctx, pendingInput("admin-1", "op-1", digest, now))
	if err != nil || other.ID == first.ID {
		t.Fatalf("other actor same op: %+v %v", other, err)
	}
	// Invalid inputs are rejected without storing anything.
	if _, err := store.CreateMCPPendingAction(ctx, accounts.CreateMCPPendingActionInput{
		ActorID: "user-1", TokenID: "t", OperationID: "op-bad", Tool: "prepare_create_profile",
		Params: []byte(`not-json`), ParamsDigest: digest, Summary: "x", Now: now,
	}); !errors.Is(err, accounts.ErrInvalid) {
		t.Fatalf("invalid params accepted: %v", err)
	}
	// Audit contains ids/tool only and never the raw payload or token value.
	text := auditText(t, store)
	for _, want := range []string{
		"mcp_action_prepare|Allowed|action_id=" + first.ID,
		"mcp_action_prepare|Denied|",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("audit missing %q:\n%s", want, text)
		}
	}
	for _, secret := range []string{"Laptop", "mcp-token-1", digest} {
		if strings.Contains(text, secret) {
			t.Fatalf("audit leaked %q:\n%s", secret, text)
		}
	}
}

func TestMCPPendingConfirmationListNotifyAndActorFilters(t *testing.T) {
	ctx := context.Background()
	store, _ := openMCPTokenStore(t)
	now := time.Unix(1_800_000_000, 0)
	b1, err := store.CreateMCPPendingAction(ctx, pendingInput("user-1", "op-a", pendingDigest("a"), now))
	if err != nil {
		t.Fatal(err)
	}
	b2, err := store.CreateMCPPendingAction(ctx, pendingInput("user-1", "op-b", pendingDigest("b"), now.Add(time.Second)))
	if err != nil {
		t.Fatal(err)
	}
	// Unbound account and pending (inactive) account are skipped.
	if _, err := store.CreateMCPPendingAction(ctx, pendingInput("admin-2", "op-c", pendingDigest("c"), now)); err != nil {
		t.Fatal(err)
	}
	// Bind admin-2 then create another for pending-status account: still skipped.
	if err := store.BindTelegram(ctx, "admin-2", 2222); err != nil {
		t.Fatal(err)
	}
	// user-unbound has no telegram; create direct action for it.
	unbound, err := store.CreateMCPPendingAction(ctx, pendingInput("user-unbound", "op-d", pendingDigest("d"), now))
	if err != nil {
		t.Fatal(err)
	}
	_ = unbound

	list, err := store.ListMCPPendingConfirmations(ctx, now.Add(time.Second), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("listed=%+v", list)
	}
	byID := map[string]accounts.MCPPendingConfirmation{}
	for _, item := range list {
		byID[item.ID] = item
	}
	if len(byID) != 3 || byID[b1.ID].TelegramUserID != 1001 || byID[b1.ID].ActorID != "user-1" ||
		byID[b2.ID].TelegramUserID != 1001 || byID[b2.ID].ActorID != "user-1" ||
		byID[b2.ID].CreatedAt != now.Add(time.Second).Unix() {
		t.Fatalf("list projections: %+v", list)
	}
	foundAdmin := false
	for _, item := range list {
		if item.ActorID == "admin-2" {
			foundAdmin = item.TelegramUserID == 2222
		}
	}
	if !foundAdmin || list[2].ID != b2.ID {
		t.Fatalf("list order/bound projections: %+v", list)
	}
	if err := store.MarkMCPPendingNotified(ctx, b1.ID, now.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	// Idempotent repeat.
	if err := store.MarkMCPPendingNotified(ctx, b1.ID, now.Add(3*time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkMCPPendingNotified(ctx, "mcpact-missing", now); !errors.Is(err, accounts.ErrMCPActionNotFound) {
		t.Fatalf("missing notify: %v", err)
	}
	list, err = store.ListMCPPendingConfirmations(ctx, now.Add(3*time.Second), 10)
	if err != nil || len(list) != 2 {
		t.Fatalf("list after notify: %+v %v", list, err)
	}
	remaining := map[string]bool{}
	for _, item := range list {
		remaining[item.ID] = true
	}
	if !remaining[b2.ID] || remaining[b1.ID] || len(remaining) != 2 {
		t.Fatalf("list after notify ids: %+v", list)
	}
	// TTL expiry lazily marks pending actions expired and hides them.
	list, err = store.ListMCPPendingConfirmations(ctx, now.Add(accounts.MCPPendingActionTTL+2*time.Second), 10)
	if err != nil || len(list) != 0 {
		t.Fatalf("expired list: %+v %v", list, err)
	}
	expired, err := store.GetMCPPendingAction(ctx, b2.ID)
	if err != nil || expired.Status != accounts.MCPPendingStatusExpired {
		t.Fatalf("lazy expiry: %+v %v", expired, err)
	}
	if err := store.MarkMCPPendingNotified(ctx, b2.ID, now.Add(accounts.MCPPendingActionTTL+3*time.Second)); !errors.Is(err, accounts.ErrMCPActionExpired) {
		t.Fatalf("notify expired: %v", err)
	}
	if _, err := store.ListMCPPendingConfirmations(ctx, now, 0); !errors.Is(err, accounts.ErrInvalid) {
		t.Fatalf("invalid limit: %v", err)
	}
}

func TestMCPPendingDecisionActorBindingTTLAndIdempotency(t *testing.T) {
	ctx := context.Background()
	store, _ := openMCPTokenStore(t)
	now := time.Unix(1_800_000_000, 0)
	action, err := store.CreateMCPPendingAction(ctx, pendingInput("user-1", "op-decide", pendingDigest("decide"), now))
	if err != nil {
		t.Fatal(err)
	}
	// Wrong Telegram user must not mutate or consume the pending action.
	if _, err := store.DecideMCPPendingAction(ctx, action.ID, "approve", 9999, now); !errors.Is(err, accounts.ErrMCPActionForbidden) {
		t.Fatalf("wrong telegram: %v", err)
	}
	if got, err := store.GetMCPPendingAction(ctx, action.ID); err != nil || got.Status != accounts.MCPPendingStatusPending {
		t.Fatalf("wrong telegram mutated action: %+v %v", got, err)
	}
	// Reject closes without execution and repeated reject is idempotent.
	rejected, err := store.DecideMCPPendingAction(ctx, action.ID, "reject", 1001, now.Add(time.Second))
	if err != nil || rejected.Status != accounts.MCPPendingStatusRejected || rejected.DecidedBy != "telegram:1001" || rejected.ResultJSON == "" {
		t.Fatalf("reject: %+v %v", rejected, err)
	}
	again, err := store.DecideMCPPendingAction(ctx, action.ID, "reject", 1001, now.Add(2*time.Second))
	if err != nil || again.Status != accounts.MCPPendingStatusRejected {
		t.Fatalf("repeat reject: %+v %v", again, err)
	}
	// Rejected action cannot be approved later, and a foreign telegram cannot replay it.
	if _, err := store.DecideMCPPendingAction(ctx, action.ID, "approve", 1001, now.Add(3*time.Second)); !errors.Is(err, accounts.ErrMCPActionConflict) {
		t.Fatalf("approve rejected: %v", err)
	}
	if _, err := store.DecideMCPPendingAction(ctx, action.ID, "reject", 9999, now); !errors.Is(err, accounts.ErrMCPActionForbidden) {
		t.Fatalf("foreign replay: %v", err)
	}

	// Approve atomically claims executing; concurrent/second claim conflicts.
	second, err := store.CreateMCPPendingAction(ctx, pendingInput("user-1", "op-approve", pendingDigest("approve"), now))
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := store.DecideMCPPendingAction(ctx, second.ID, "approve", 1001, now.Add(time.Second))
	if err != nil || claimed.Status != accounts.MCPPendingStatusExecuting || claimed.DecidedBy != "telegram:1001" {
		t.Fatalf("claim: %+v %v", claimed, err)
	}
	if _, err := store.DecideMCPPendingAction(ctx, second.ID, "approve", 1001, now.Add(2*time.Second)); !errors.Is(err, accounts.ErrMCPActionConflict) {
		t.Fatalf("second claim: %v", err)
	}
	if _, err := store.DecideMCPPendingAction(ctx, second.ID, "reject", 1001, now); !errors.Is(err, accounts.ErrMCPActionConflict) {
		t.Fatalf("reject while executing: %v", err)
	}
	done, err := store.FinishMCPPendingAction(ctx, second.ID, accounts.MCPPendingStatusAccepted, []byte(`{"operation_id":"op-approve","status":"AcceptedLocally"}`), now.Add(3*time.Second))
	if err != nil || done.Status != accounts.MCPPendingStatusAccepted || !strings.Contains(done.ResultJSON, "AcceptedLocally") {
		t.Fatalf("finish: %+v %v", done, err)
	}
	// Repeated approve returns the terminal result idempotently; reject conflicts.
	replay, err := store.DecideMCPPendingAction(ctx, second.ID, "approve", 1001, now.Add(4*time.Second))
	if err != nil || replay.Status != accounts.MCPPendingStatusAccepted || replay.ResultJSON != done.ResultJSON {
		t.Fatalf("terminal replay: %+v %v", replay, err)
	}
	if _, err := store.DecideMCPPendingAction(ctx, second.ID, "reject", 1001, now); !errors.Is(err, accounts.ErrMCPActionConflict) {
		t.Fatalf("opposite terminal: %v", err)
	}
	// Finish is idempotent for the same status and conflicts for other statuses.
	if same, err := store.FinishMCPPendingAction(ctx, second.ID, accounts.MCPPendingStatusAccepted, []byte(`{}`), now); err != nil || same.Status != accounts.MCPPendingStatusAccepted {
		t.Fatalf("finish replay: %+v %v", same, err)
	}
	if _, err := store.FinishMCPPendingAction(ctx, second.ID, accounts.MCPPendingStatusFailed, []byte(`{}`), now); !errors.Is(err, accounts.ErrMCPActionConflict) {
		t.Fatalf("finish conflict: %v", err)
	}

	// TTL expiry at decision time returns expired and persists the status.
	third, err := store.CreateMCPPendingAction(ctx, pendingInput("user-1", "op-expire", pendingDigest("expire"), now))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.DecideMCPPendingAction(ctx, third.ID, "approve", 1001, now.Add(accounts.MCPPendingActionTTL+time.Second)); !errors.Is(err, accounts.ErrMCPActionExpired) {
		t.Fatalf("expired decision: %v", err)
	}
	if got, err := store.GetMCPPendingAction(ctx, third.ID); err != nil || got.Status != accounts.MCPPendingStatusExpired {
		t.Fatalf("expired status: %+v %v", got, err)
	}
	if _, err := store.DecideMCPPendingAction(ctx, third.ID, "approve", 1001, now.Add(accounts.MCPPendingActionTTL+2*time.Second)); !errors.Is(err, accounts.ErrMCPActionExpired) {
		t.Fatalf("repeat expired decision: %v", err)
	}
	if _, err := store.GetMCPPendingAction(ctx, "mcpact-missing"); !errors.Is(err, accounts.ErrMCPActionNotFound) {
		t.Fatalf("missing action: %v", err)
	}

	// Audit records confirmation and result events with ids only, never tokens.
	text := auditText(t, store)
	for _, want := range []string{
		"mcp_action_confirm|Denied|action_id=" + action.ID,
		"reason=telegram_mismatch",
		"mcp_action_confirm|Allowed|action_id=" + second.ID,
		"decision=approve status=executing",
		"mcp_action_result|Allowed|action_id=" + second.ID,
		"status=accepted",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("audit missing %q:\n%s", want, text)
		}
	}
	for _, secret := range []string{"mcp-token-1", pendingDigest("approve")} {
		if strings.Contains(text, secret) {
			t.Fatalf("audit leaked %q", secret)
		}
	}
}

func TestMCPPendingTableSurvivesReopen(t *testing.T) {
	ctx := context.Background()
	store, path := openMCPTokenStore(t)
	now := time.Unix(1_800_000_000, 0)
	action, err := store.CreateMCPPendingAction(ctx, pendingInput("user-1", "op-reopen", pendingDigest("reopen"), now))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := accounts.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	got, err := reopened.GetMCPPendingAction(ctx, action.ID)
	if err != nil || got.Status != accounts.MCPPendingStatusPending || got.OperationID != "op-reopen" {
		t.Fatalf("reopened action: %+v %v", got, err)
	}
}
