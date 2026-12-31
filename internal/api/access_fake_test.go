package api

import (
	"context"

	"github.com/no-emr/platform/internal/access"
)

// fakeAccess applies the real key policy (access.KeyMay) to the one test
// patient and records every authorization, so tests can check what is logged
type fakeAccess struct {
	calls   []fakeAuthorization
	failLog bool
}

type fakeAuthorization struct {
	action   access.Action
	resource string
	target   string
}

func (f *fakeAccess) Authorize(_ context.Context, c access.Caller, a access.Action, req access.Request) (*access.Decision, error) {
	// The signed-in test person (p1) owns the record; keys go by scope
	if c.PrincipalID != "p1" {
		if err := access.KeyMay(c, a); err != nil {
			return nil, err
		}
	}
	if req.PatientID != patientID {
		return nil, access.ErrNotFound
	}
	if access.Logged(a) && f.failLog {
		return nil, errFakeLog
	}
	f.calls = append(f.calls, fakeAuthorization{a, req.Resource, req.TargetID})
	return &access.Decision{TenantID: c.TenantID, PatientID: req.PatientID, Caller: c}, nil
}

var errFakeLog = fakeError("access log unavailable")

type fakeError string

func (e fakeError) Error() string { return string(e) }

func (f *fakeAccess) SignIn(context.Context, string, string) (string, error) { return "p1", nil }
func (f *fakeAccess) Records(context.Context, access.Caller) ([]access.RecordAccess, error) {
	return []access.RecordAccess{{PatientID: patientID, Role: access.RoleOwner}}, nil
}
func (f *fakeAccess) StartRecord(_ context.Context, _ access.Caller, r access.NewRecord) (*access.RecordAccess, error) {
	return &access.RecordAccess{PatientID: patientID, Role: r.Role}, nil
}
func (f *fakeAccess) Grant(context.Context, access.Caller, string, access.NewGrant) (*access.Grant, error) {
	return nil, access.ErrForbidden
}
func (f *fakeAccess) Grants(context.Context, access.Caller, string) ([]access.Grant, error) {
	return nil, access.ErrForbidden
}
func (f *fakeAccess) Revoke(context.Context, access.Caller, string, string) (*access.Grant, error) {
	return nil, access.ErrForbidden
}
func (f *fakeAccess) AccessLog(context.Context, access.Caller, string, int, int) ([]access.LogEntry, int, error) {
	return nil, 0, access.ErrForbidden
}
func (f *fakeAccess) InviteOwner(context.Context, access.Caller, string) (*access.Invitation, error) {
	return nil, access.ErrForbidden
}
func (f *fakeAccess) AcceptClaim(context.Context, access.Caller, string, string) error {
	return access.ErrForbidden
}
func (f *fakeAccess) ConfirmClaim(context.Context, access.Caller, string) (*access.Grant, error) {
	return nil, access.ErrForbidden
}
