package vlessruntime

import (
	"bytes"
	"context"
	"errors"
	"sync"

	_ "github.com/xtls/xray-core/app/dispatcher"
	_ "github.com/xtls/xray-core/app/proxyman/inbound"
	_ "github.com/xtls/xray-core/app/proxyman/outbound"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/inbound"
	"github.com/xtls/xray-core/infra/conf/serial"
	"github.com/xtls/xray-core/proxy"
	"github.com/xtls/xray-core/proxy/vless"
)

var errCore = errors.New("Xray state unavailable")

type engine struct {
	instance *core.Instance
	users    proxy.UserManager
	reality  Reality
	mu       sync.Mutex
	closed   bool
}

func openCore(c Config) (*engine, error) {
	data, e := c.serverJSON(nil)
	if e != nil {
		return nil, e
	}
	defer clear(data)
	cfg, e := serial.LoadJSONConfig(bytes.NewReader(data))
	if e != nil {
		return nil, errCore
	}
	inst, e := core.New(cfg)
	if e != nil {
		return nil, errCore
	}
	ok := false
	defer func() {
		if !ok {
			inst.Close()
		}
	}()
	ctx := context.Background()
	in, e := inst.GetFeature(inbound.ManagerType()).(inbound.Manager).GetHandler(ctx, "managed")
	if e != nil {
		return nil, errCore
	}
	getter, valid := in.(proxy.GetInbound)
	if !valid {
		return nil, errCore
	}
	users, valid := getter.GetInbound().(proxy.UserManager)
	if !valid {
		return nil, errCore
	}
	s := &engine{instance: inst, users: users, reality: c.Reality}
	if inst.Start() != nil {
		return nil, errCore
	}
	ok = true
	return s, nil
}

func (s *engine) close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.shutdownLocked()
}

func (s *engine) shutdownLocked() error {
	if s.closed {
		return nil
	}
	s.closed = true
	ctx := context.Background()
	for _, u := range s.users.GetUsers(ctx) {
		if a, ok := u.Account.(*vless.MemoryAccount); ok && a.Cancel != nil {
			a.Cancel()
		}
	}
	return s.instance.Close()
}

func (s *engine) matches(name, id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.closed && same(s.users.GetUser(context.Background(), profileHandle(name)), id)
}

func same(u *protocol.MemoryUser, id string) bool {
	if u == nil {
		return id == ""
	}
	a, ok := u.Account.(*vless.MemoryAccount)
	return ok && a.ID.String() == id
}

func (s *engine) replace(name, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errCore
	}
	ctx := context.Background()
	label := profileHandle(name)
	old := s.users.GetUser(ctx, label)
	if same(old, id) {
		return nil
	}
	var next *protocol.MemoryUser
	if id != "" {
		if _, e := s.reality.URI(name, id); e != nil {
			return e
		}
		account, e := (&vless.Account{Id: id, Flow: "xtls-rprx-vision"}).AsAccount()
		if e != nil {
			return errProfile
		}
		for _, u := range s.users.GetUsers(ctx) {
			// Enforce the same account uniqueness key as the Xray validator.
			current := u.Account.(*vless.MemoryAccount)
			if vless.ProcessUUID(current.ID.UUID()) == vless.ProcessUUID(account.(*vless.MemoryAccount).ID.UUID()) {
				return errProfile
			}
		}
		next = &protocol.MemoryUser{Email: label, Account: account}
	}
	// Once mutation starts, uncertainty must not look like a confirmed
	// revocation. Fence this instance until replay from durable intent.
	fail := func() error { _ = s.shutdownLocked(); return errCore }
	if old != nil {
		if s.users.RemoveUser(ctx, label) != nil {
			return fail()
		}
		// Xray binds each authenticated stream to its account context.
		// Do not acknowledge retirement without cancellation.
		if old.Account.(*vless.MemoryAccount).Ctx.Err() == nil {
			return fail()
		}
	}
	if next != nil && s.users.AddUser(ctx, next) != nil {
		return fail()
	}
	if !same(s.users.GetUser(ctx, label), id) {
		return fail()
	}
	return nil
}
