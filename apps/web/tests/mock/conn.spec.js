import { test, expect } from "@playwright/test";
import * as core from "../../public/assets/js/contracts/core.js";
import { Conn } from "./api.js";

// Single answers of the mock's Conn, held without a socket or a browser: the
// shell never opens what these cases open, so no shell case can reach them.

// totp() holds the task of the four TOTP actions against the trust list. A
// call with a task for any other action is not its to refuse: it must say
// "not mine" and let the next answer decide, or a missing confirmation would
// come back as E_CONFIRM for an action the mock never meant to guard.
test("totp() leaves a call with a task for another action alone", async () => {
  const conn = Object.create(Conn.prototype);
  conn.state = { factor: { on: false, begun: null, fails: 0 }, sent: [] };
  conn.world = {};
  let failed = null;
  const ch = {
    open: { action: core.ACT_APPS, params: null, task: { payload: new Uint8Array(0) }, confirm: null },
    fail: async (code) => { failed = code; },
  };
  const key = `${core.APP_DESKTOP}/${core.SERVICE_API}/${core.ACT_APPS}`;
  expect(await conn.totp(ch, key)).toBe(false);
  expect(failed).toBeNull();
  expect(conn.state.sent).toEqual([]);
});
