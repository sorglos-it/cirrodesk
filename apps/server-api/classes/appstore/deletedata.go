package appstore

import (
	"context"
	"encoding/json"

	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// DeleteDataRequest deletes the data an uninstall with KeepData left behind.
type DeleteDataRequest struct {
	Carried
	Params *core.AppParams
}

// DeleteData deletes the kept data of an app on its controller
// (cd.store/controller/delete-data) and then the row that recorded it.
//
// Only a row without a version qualifies: that is the row Uninstall with
// KeepData leaves, and the only one whose data no app is using. An installed
// app is E_FORBIDDEN, because its data is the data it runs on.
//
// The order is controller, then the row, as in Uninstall: a failure after the
// controller leaves the row, and a repeat deletes again on the controller and
// then the row. A repeat that finds no row any more answers ok without asking
// the controller, because the row only goes after the controller said yes,
// and it writes no log line, because nothing was deleted this time.
func (st *Stores) DeleteData(ctx context.Context, rq DeleteDataRequest) (wire.Code, error) {
	if st.Send == nil || rq.Params == nil {
		return wire.CodeInternal, nil
	}
	if rq.Params.Validate() != nil {
		return wire.CodeVerify, nil
	}
	row, code, err := st.rowFor(ctx, rq.Carried, rq.Params.App)
	if code == wire.CodeNotFound && err == nil {
		return "", nil
	}
	if code != "" || err != nil {
		return code, err
	}
	if row.Version != "" {
		return wire.CodeForbidden, nil
	}
	params, err := json.Marshal(rq.Params)
	if err != nil {
		return wire.CodeInternal, err
	}
	if _, code := st.Send.Call(context.WithoutCancel(ctx), rq.Node, core.ActDeleteData, params,
		rq.Task, rq.Client, rq.Proof, rq.Confirm); code != "" {
		return code, nil
	}
	wctx, cancel := afterRemoval(ctx)
	defer cancel()
	if err := st.S.DB.AppDelete(wctx, row.ID); err != nil {
		return wire.CodeInternal, err
	}
	return st.noteApp(wctx, rq.Carried, row.ID, "aufgehobene Daten gelöscht")
}
