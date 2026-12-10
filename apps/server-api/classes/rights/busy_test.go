package rights

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/reason"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// failingRows is a store whose rows of rights cannot be read.
type failingRows struct {
	dbapi.Store
	err error
}

func (s failingRows) BlobGet(context.Context, string, string) (dbapi.Blob, error) {
	return dbapi.Blob{}, s.err
}

// TestABusyStoreAtTheRightsIsBusy is U7 at the first read of every channel:
// a busy store closes it E_BUSY, a store that is away E_UNREACHABLE, and the
// sentence is reason.DB for both. Code and sentence are compared one by one.
func TestABusyStoreAtTheRightsIsBusy(t *testing.T) {
	for _, c := range []struct {
		err  error
		want wire.Code
	}{
		{fmt.Errorf("x: %w", dbapi.ErrBusy), wire.CodeBusy},
		{errors.New("x"), wire.CodeUnreachable},
	} {
		fx := newFixture(t)
		fx.DB = failingRows{fx.DB, c.err}
		_, code, why := fx.checkAppOpen(t, fx.OfficeUser,
			wire.Open{App: termApp, Service: termSvc, Action: termAct, Window: wire.MinWindow})
		if code != c.want || why != reason.DB {
			t.Errorf("%v: code %s reason %q, want %s %q", c.err, code, why, c.want, reason.DB)
		}
	}
}
