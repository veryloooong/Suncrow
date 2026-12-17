import { initialLoginPageState, loginPageReducer } from "./login-page.reducer.ts";
import assert from "node:assert/strict";
import test from "node:test";

const reduce = (actions, state = initialLoginPageState) => actions.reduce(loginPageReducer, state);

test("login form patches preserve unrelated fields and agree terms clears errors", () => {
  const state = reduce([
    { type: "formChanged", patch: { username: "alice" } },
    { type: "formChanged", patch: { password: "correct-horse-1" } },
    { type: "submitFailed", error: "Incorrect username or password" },
    { type: "termsAgreed" },
  ]);
  assert.equal(state.form.username, "alice");
  assert.equal(state.form.password, "correct-horse-1");
  assert.equal(state.form.agreed, true);
  assert.equal(state.status.error, "");
});

test("login submit lifecycle is idempotent and keeps the form on failure", () => {
  const started = reduce([
    { type: "formChanged", patch: { username: "alice", password: "pw", remember: true } },
    { type: "submitStarted" },
  ]);
  assert.equal(started.status.submitting, true);
  assert.equal(started.status.error, "");
  assert.equal(started.form.remember, true);

  const failed = loginPageReducer(started, { type: "submitFailed", error: "Account disabled" });
  assert.equal(failed.status.submitting, true);
  assert.equal(failed.status.error, "Account disabled");
  assert.equal(failed.form.username, "alice");

  const finished = loginPageReducer(failed, { type: "submitFinished" });
  assert.equal(finished.status.submitting, false);
  assert.equal(finished.status.error, "Account disabled");
});

test("statusChecked ends the initial status check", () => {
  assert.equal(initialLoginPageState.status.checking, true);
  const checked = loginPageReducer(initialLoginPageState, { type: "statusChecked" });
  assert.equal(checked.status.checking, false);
});
