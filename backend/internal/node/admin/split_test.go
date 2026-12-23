package admin

import (
	"errors"
	"testing"
)

func TestRoutingProposalLifecycle(t *testing.T) {
	env := newTestEnv(t)
	ctx := env.ctx
	s := env.store
	p, err := s.CreateRoutingProposal(ctx, "user-1", "cascade-awg-1", " IP-CIDR ", "203.0.113.7/24", "Direct", "bank")
	if err != nil || p.Value != "203.0.113.0/24" || p.Status != "pending" || p.Kind != "ip-cidr" {
		t.Fatalf("create: %+v %v", p, err)
	}
	mine, err := s.ListRoutingProposals(ctx, "user-1")
	if err != nil || len(mine) != 1 {
		t.Fatalf("list mine: %+v %v", mine, err)
	}
	if err := s.DeleteRoutingProposal(ctx, p.ID, "user-2", false); !errors.Is(err, ErrForbidden) {
		t.Fatalf("foreign delete: %v", err)
	}
	decided, err := s.DecideRoutingProposal(ctx, p.ID, "approved", "admin-1", "ok")
	if err != nil || decided.Status != "approved" || decided.DecidedBy != "admin-1" {
		t.Fatalf("decide: %+v %v", decided, err)
	}
	if _, err := s.DecideRoutingProposal(ctx, p.ID, "rejected", "admin-1", ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("repeat decide: %v", err)
	}
	if err := s.DeleteRoutingProposal(ctx, p.ID, "admin-1", true); err != nil {
		t.Fatal(err)
	}
	for _, tc := range [][3]string{{"domain-suffix", "-bad.example", "Direct"}, {"ip-cidr", "2001:db8::/32", "Direct"}, {"domain", "example.com", "Drop"}} {
		if _, err := s.CreateRoutingProposal(ctx, "user-1", "cascade-awg-1", tc[0], tc[1], tc[2], ""); !errors.Is(err, ErrInvalid) {
			t.Fatalf("accepted %v: %v", tc, err)
		}
	}
	for i := 0; i < 20; i++ {
		if _, err := s.CreateRoutingProposal(ctx, "user-1", "cascade-awg-1", "domain-suffix", "example.com", "Direct", ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.CreateRoutingProposal(ctx, "user-1", "cascade-awg-1", "domain-suffix", "example.com", "Direct", ""); !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("limit: %v", err)
	}
}
