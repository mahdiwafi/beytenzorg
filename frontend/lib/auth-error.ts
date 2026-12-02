// R1.10/D111 — what a failed sign-in says.
//
// The API refuses a sign-in for a handful of different reasons, and it names
// the kind in a stable `code`: the password was wrong, the account is switched
// off, or the caller has spent their attempts. One sentence for all of them
// ("authentication failed") told the reader nothing and, being the server's
// English, did not even arrive in their language.
//
// The rule that keeps the form from becoming an account oracle: a wrong email
// and a wrong password are the SAME code, so they read the same here. Only a
// disabled account names itself, and the server reaches that branch after the
// password has verified, so it reveals nothing a successful sign-in would not.

import { ApiAuthError, ApiError } from "@/lib/api";
import type { Translate } from "@/lib/i18n";

export function authFailureMessage(err: unknown, t: Translate): string {
  if (err instanceof ApiAuthError) return t("Your session expired — sign in again.");

  if (err instanceof ApiError) {
    switch (err.code) {
      case "wrong_credentials":
        return t("Email or password is wrong. If you have forgotten it, ask the admin for a reset.");
      case "account_disabled":
        return t("This account is disabled. Ask an admin to switch it back on.");
      case "too_many_attempts":
        // The wait comes from Retry-After, so the sentence quotes the server's
        // own number instead of guessing one.
        return t("Too many tries. Wait {seconds} seconds, then try again.", {
          seconds: err.retryAfter ?? 60,
        });
      case "google_unavailable":
        // D110 — Google sign-in is shelved and no screen may mention it, so the
        // code exists only to keep the route from reporting a credential
        // failure. The reader gets the plain line.
        return t("Could not sign in. Try again in a moment.");
      default:
        // A coded refusal with nothing finer to say than its status.
        if (err.code) return t("Could not sign in. Try again in a moment.");
    }
    if (err.status >= 500) return t("The server had a problem. Try again in a moment.");
    // Uncoded 4xx: the API's own field-named rule ("password must be at least
    // 8 characters") is already written for a person, so keep it — through `t`
    // so it translates the day the sentence is added to the dictionary.
    if (err.message && !err.message.startsWith("HTTP")) return t(err.message);
  }

  const msg = err instanceof Error ? err.message : "";
  if (!msg || msg === "Failed to fetch" || msg.startsWith("HTTP")) {
    return t("Could not reach the server. Check your connection and try again.");
  }
  return msg;
}
