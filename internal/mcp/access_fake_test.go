package mcp

import (
	"context"

	"github.com/no-emr/platform/internal/access"
)

// fakeAuthz applies the real key policy and records every authorization
type fakeAuthz struct {
	calls []access.Request
	acts  []access.Action
}

func (f *fakeAuthz) Authorize(_ context.Context, c access.Caller, a access.Action, req access.Request) (*access.Decision, error) {
	if err := access.KeyMay(c, a); err != nil {
		return nil, err
	}
	f.calls, f.acts = append(f.calls, req), append(f.acts, a)
	return &access.Decision{TenantID: c.TenantID, PatientID: req.PatientID, Caller: c}, nil
}
