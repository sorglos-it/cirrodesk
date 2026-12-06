// The rule for a password that is being SET - the first admin's
// (auth/setup.js) and a new user's (apps/users.js) - and never for one that is
// typed to log in: a password chosen before this rule keeps working
// (U19, decided 06.12.2026, docs/superpowers/specs/2026-12-06-u19-pruefwerte.md).
//
// WHY THERE IS A RULE AT ALL: every session can read the public password key
// and the KDF of every account in the trust list, and every signature in its
// chain, and each of them lets whoever holds it test guesses offline, with no
// lock and no log. Measured: one Argon2id at the contract's defaults costs
// about 230 ms on one core. A common password falls in hours, a long one does
// not. The API cannot hold anybody to this: it never sees the password, only
// the key derived from it - so this is the one place the rule can live.
//
// It is counted the way the key is derived (contracts/proof.js deriveSeed):
// in code points of the NFC form, so an "e" with a combining accent is one
// character and an emoji is one, whatever UTF-16 makes of either.
export const MIN_PASSWORD = 12;

// passwordProblem says what is wrong with password as a new password for the
// login name name: "short", "name" (the login name itself, in any case and any
// normal form), or "" where nothing is.
export function passwordProblem(password, name) {
  const p = password.normalize("NFC");
  if ([...p].length < MIN_PASSWORD) return "short";
  return folded(p) === folded(name) ? "name" : "";
}

// NFC on both sides of toLowerCase: lowering can leave a form that is not NFC
// ("İ" becomes "i" and a combining dot), so the same steps run on both strings.
function folded(s) {
  return String(s).normalize("NFC").toLowerCase().normalize("NFC");
}
