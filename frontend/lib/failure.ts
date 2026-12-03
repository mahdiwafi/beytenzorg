// R1.11/D112 — what a refusal says.
//
// The API answers with a stable `code` beside its English message. Screens used
// to print that message straight into the alert, so an Indonesian reader met
// "event is not open for registration" in the middle of an Indonesian page. The
// sentence now comes from here: English is the source of truth, `t` translates
// it when the reader's language is Indonesian, and the code decides which one.
//
// The table is deliberately a flat map of code -> sentence. Adding a refusal is
// one line here, one translation, and the code in `writeDomainError`.
//
// Nothing in this file reveals whether an account exists: an unknown email and
// a wrong password share `wrong_credentials` (D111).

import { ApiAuthError, ApiError } from "@/lib/api";
import type { Translate } from "@/lib/i18n";

const FAILURES: Record<string, string> = {
  // Sign-in and sign-up.
  wrong_credentials: "Email or password is wrong. If you have forgotten it, ask the admin for a reset.",
  account_disabled: "This account is disabled. Ask an admin to switch it back on.",
  too_many_attempts: "Too many tries. Wait {seconds} seconds, then try again.",
  // D110 — Google sign-in is shelved and no screen may mention it, so the code
  // exists only to keep the route from reporting a credential failure.
  google_unavailable: "Could not sign in. Try again in a moment.",
  email_taken: "That email already has an account. Sign in instead, or ask the admin for a reset.",
  username_taken: "That username is already taken. Try another.",
  invalid_email: "Enter a valid email address.",
  invalid_username:
    "The username must be 3–20 characters: letters, numbers, spaces, dots, dashes, apostrophes or underscores, starting and ending with a letter, number or underscore.",
  weak_password: "The password must be at least 8 characters.",
  invalid_input: "Some of those details are not valid. Check them and try again.",
  current_password_wrong: "That is not your current password.",

  // Events, registration and the player's own marks.
  event_not_open: "This event is not open for registration.",
  already_registered: "You are already registered for this event.",
  not_cancellable: "This registration can no longer be cancelled — the desk has already confirmed it.",
  late_mark_closed: "Arriving late can no longer be marked for this registration.",
  at_desk_closed: "The at-desk mark is not open for this registration.",
  not_confirmed: "That registration is not confirmed yet.",
  registration_changed: "Someone at the desk already handled this player. Refresh the queue.",

  // The deck.
  part_unavailable: "One of those parts is not in the catalog any more. Pick another.",
  invalid_image: "That photo must be a png, jpeg, gif or webp image up to 5 MB.",
  bey_not_editable: "This registration can no longer change its beys.",
  deck_full: "This event's format is already full — no more beys can be added.",
  bey_composition: "Those parts do not make a legal bey.",
  over_blade_needs_expand: "An Over Blade only fits a CX Expand (Metal) main blade.",
  ratchet_restricted: "That blade takes a different kind of ratchet.",
  part_repeated: "A part may only be used once per deck.",

  // Family.
  already_in_family: "This account already belongs to a family.",
  already_family_manager: "This account already manages a family.",
  family_not_draft: "The family can no longer be changed in its current state.",
  family_not_active: "The family is not active yet.",
  family_pending: "The family is already waiting for admin review.",
  family_leader: "The family leader cannot join as a member.",
  family_member_inactive: "That family member is not active yet.",
  family_review_locked: "The family is waiting for admin review — try again after it.",
  family_leader_remove: "The leader cannot be removed from their own family.",
  family_needs_member: "Confirm at least one other member before submitting the family.",
  family_update_empty: "There are no pending family members to submit.",
  family_manager_only: "Only the family manager can change this family.",
  invite_expired: "This invite has expired. Ask the family manager for a new link.",
  invite_used: "This invite has already been used. Ask the family manager for a new link.",
  invite_revoked: "This invite was replaced by a newer link. Use the newest one from the family manager.",
  invite_unavailable: "This invite is no longer usable. Ask the family manager for a new link.",

  // Admin.
  season_name_taken: "That season name is already used.",
  part_name_taken: "That part name is already used.",
  last_admin: "The last admin cannot be demoted or disabled.",
  event_has_results: "This event already has synced results, so its season cannot change.",
  no_bracket: "This event has no Challonge bracket linked yet.",
  bracket_unfinished: "That bracket is not finished yet.",
  already_in_bracket: "That player is already in the bracket.",
  not_found: "We could not find that.",
  // Role guards (R1.6/D87) — the desk may verify and push to the bracket, only
  // an admin may manage seasons, events, accounts and the ratings sync.
  staff_only: "This needs a desk or admin account.",
  admin_only: "This needs an admin account.",
  note_required: "Add a note so the leader knows what to fix before resubmitting.",
  photo_upload_invalid: "That photo did not upload properly. Choose the file again.",
};

export function failureMessage(err: unknown, t: Translate, fallback?: string): string {
  if (err instanceof ApiAuthError) return t("Your session expired — sign in again.");

  if (err instanceof ApiError) {
    const phrase = err.code ? FAILURES[err.code] : undefined;
    if (phrase) {
      return err.code === "too_many_attempts"
        ? t(phrase, { seconds: err.retryAfter ?? 60 })
        : t(phrase);
    }
    // A code this build does not know yet, or none at all. A 5xx is the
    // server's problem and says so; anything else uncoded is prose the API
    // wrote for a person — the Challonge diagnostic is the one that must stay
    // verbatim (R1.11) — so keep it, through `t` so a translation can be added.
    if (err.status >= 500) return t("The server had a problem. Try again in a moment.");
    if (!err.code && err.message && !err.message.startsWith("HTTP")) return t(err.message);
  }

  // Anything left is a browser-level failure (a dropped connection, a thrown
  // TypeError). Its text is not written for a reader, so the screen's own
  // fallback says what happened instead.
  return fallback ?? t("Could not reach the server. Check your connection and try again.");
}
