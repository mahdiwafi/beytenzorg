// API client. All calls go to the same origin; Next proxies /api/* to the Go
// backend at request time (app/api/[...path]/route.ts).
export type User = {
  id: string;
  email: string;
  username: string;
  // D87 — "staff" is the desk: registration, check-in and bracket entry.
  role: "participant" | "staff" | "admin";
};

export type Season = {
  id: string;
  name: string;
  starts_at: string;
  ends_at: string;
};

export type EventStatus = "draft" | "open" | "closed" | "completed";

export type EventView = {
  id: string;
  season_id: string;
  season_name: string;
  name: string;
  date: string;
  location: string;
  notes: string;
  price_idr: number;
  deck_size: number; // event format: how many beys (G) each player must submit
  status: EventStatus;
  is_rated: boolean;
  // R2.4 — the short code the event's join link and QR are built from
  // (`/join/<code>`). It is the only public handle an event has, so it travels
  // with the event wherever the event is returned.
  join_code: string;
  challonge_url: string | null;
  // D94 — admin/desk event rows carry live sign-up counts. Cancelled rows are
  // excluded; `late` is a subset of `accepted`, not an extra bucket.
  registration_counts?: {
    registered: number;
    accepted: number;
    in_bracket: number;
    late: number;
  };
};

// "1G", "3G", … label for a deck size.
export function gFormat(deckSize: number | undefined): string {
  const d = deckSize ?? 1;
  return d > 0 ? `${d}G` : "1G";
}

export type RegistrationView = {
  id: string;
  event: EventView;
  status: "registered" | "submitted" | "confirmed" | "added_to_bracket" | "cancelled";
  created_at: string;
  confirmed_at?: string;
  proof_code?: string;
  // The name the desk QR stands for (D62): the code alone cannot tell the
  // admin whose registration they are about to verify.
  username?: string;
  // D99 — the player's own late mark and whether the server would accept the
  // press right now (event day, pre-desk). The UI never computes the window.
  checkin_mark?: CheckinMark;
  can_mark_late?: boolean;
  // D107 — the player's own arrival signal, the timestamp it was pressed, and
  // whether the server would accept the press right now (event window). It is
  // never a verification or a payment.
  at_desk?: boolean;
  at_desk_at?: string;
  can_mark_at_desk?: boolean;
  // D102 — a late mark never settles the fee; the desk collects it on arrival.
  paid?: boolean;
  // R15/D108 — the owner of this registration and, when it is the caller's own,
  // the fields a family manager needs to act on it. `owner_id` is always
  // present; the server still authorizes every manager action.
  owner_id: string;
  owner_username?: string;
  can_cancel?: boolean;
};

// --- family (R15/D108) ---
// A family is one manager plus accepted accounts. Members keep their own
// identity, RP and history; the family is only who may act for whom.
export type FamilyStatus = "draft" | "pending_review" | "active" | "update_pending" | "rejected";

export type FamilyMember = {
  user_id: string;
  username: string;
  is_leader: boolean;
  // `active` means an admin has approved this membership. In a draft every
  // accepted member is confirmed but not active yet; in an active family an
  // accepted addition stays inactive until its update review is approved.
  active: boolean;
  joined_at: string;
  active_at?: string;
};

export type FamilyView = {
  id: string;
  status: FamilyStatus;
  // The stored name is always the English form; the page renders the Indonesian
  // form from `leader_username` (R15.1).
  name: string;
  leader_username: string;
  is_manager: boolean;
  members: FamilyMember[];
  pending_count: number;
  active_count: number;
  can_invite: boolean;
  can_submit: boolean;
  can_submit_update: boolean;
  can_cancel: boolean;
  admin_note: string;
  created_at: string;
  submitted_at?: string;
  reviewed_at?: string;
  invite_expires_at?: string;
};

export type FamilyInvite = { token: string; path: string; expires_at: string };
export type FamilyInvitePreview = { family_name: string; leader_username: string; expires_at: string };

// The desk's verify mark (D55). Both mean verified; only Verified settles the
// entry fee (D102). The mark records whether the player was at the table, and
// upgrades in one direction (R5.3) — an Arriving Late player can be marked
// Verified when they turn up.
export type CheckinMark = "" | "verified" | "arriving_late";

// --- bey check-in (R4/R5) ---
// A bey slot (D49). "blade" is the Basic/Unique Blade; "main_blade" and
// "metal_blade" are the CX blades (metal = Expand, the only kind that takes an
// Over Blade). "ratchet_blade" and "ratchet_bit" are the two-slot parts: a
// ratchet-integrated blade needs no ratchet, and a ratchet-integrated bit needs
// no ratchet either — it fills both.
export type PartType =
  | "blade"
  | "ratchet"
  | "bit"
  | "chip"
  | "main_blade"
  | "metal_blade"
  | "over_blade"
  | "assist_blade"
  | "ratchet_blade"
  | "ratchet_bit";
export type CatalogPart = { id: string; type: PartType; name: string };

// A bey is a parts-only combination. Basic/Unique beys use blade+ratchet+bit;
// CX beys add chip/main blade/assist and optionally an over blade; a
// ratchet-integrated blade leaves ratchet_id empty (D49). Photos live at the
// registration level: ONE deck photo per registration (D18).
export type BeyView = {
  id: string;
  blade_id: string;
  chip_id: string;
  over_blade_id: string;
  assist_blade_id: string;
  ratchet_id: string;
  bit_id: string;
  source: "participant" | "admin";
  created_at: string;
};

export type AdminBey = BeyView & {
  blade_name: string;
  chip_name: string;
  over_blade_name: string;
  assist_blade_name: string;
  ratchet_name: string;
  bit_name: string;
};

// Only the parts a bey actually has are sent; the backend rejects a shape that
// cannot be built (D49).
export type BeyParts = {
  blade_id: string;
  chip_id?: string;
  over_blade_id?: string;
  assist_blade_id?: string;
  ratchet_id?: string;
  bit_id: string;
};

// myBeys() payload: the declared beys + the single deck-photo state.
export type MyBeys = { beys: BeyView[]; has_deck_photo: boolean; deck_photo_url: string };

export type AdminRegRow = {
  id: string;
  user_id: string;
  username: string;
  // D91 — omitted for desk staff; only an admin session receives it.
  email?: string;
  status: RegistrationView["status"];
  admin_note: string;
  created_at: string;
  confirmed_at?: string;
  bey_count: number;
  has_photo: boolean;
  mark: CheckinMark;
  arriving_late: boolean;
  // D100 — the late mark came from the player and the desk has not verified
  // them yet: this row still needs a verification press.
  self_late: boolean;
  // D107 — the player pressed "I'm at the desk" and, separately, whether they
  // are still in the at-desk working set (not yet Verified).
  at_desk: boolean;
  awaiting_desk: boolean;
  at_desk_at?: string;
  // D102 — false for a late player: verified + in the bracket, fee due on
  // arrival.
  paid: boolean;
};

export type AdminQueue = { event: EventView; registrations: AdminRegRow[] };

// D100/D103 — the desk queue's `?filter=` working sets: the desk's late mark,
// self-marks still awaiting verification, accepted players, and unconfirmed ones.
export type AdminQueueFilter = "late" | "self_late" | "at_desk" | "accepted" | "pending";

export type AdminRegDetail = {
  id: string;
  event_id: string;
  user_id: string;
  username: string;
  // D91 — omitted for desk staff; only an admin session receives it.
  email?: string;
  status: RegistrationView["status"];
  admin_note: string;
  created_at: string;
  confirmed_at?: string;
  proof_code: string;
  mark: CheckinMark;
  arriving_late: boolean;
  // D100 — a self-marked-late player the desk still has to verify.
  self_late: boolean;
  // D107 — the player pressed "I'm at the desk", and whether they are still
  // waiting for a verification press.
  at_desk: boolean;
  awaiting_desk: boolean;
  at_desk_at?: string;
  // D102 — false for a late player: the fee is collected when they arrive.
  paid: boolean;
  event: EventView;
  beys: AdminBey[];
  has_deck_photo: boolean;
  deck_photo_url: string;
};

async function request<T>(path: string, token: string | null, init?: RequestInit): Promise<T> {
  const isForm = init?.body instanceof FormData;
  const headers = new Headers(init?.headers as HeadersInit | undefined);
  if (token) headers.set("Authorization", `Bearer ${token}`);
  if (!isForm) headers.set("Content-Type", "application/json");
  const res = await fetch(path, { ...init, headers });
  const body = await res.json().catch(() => ({}));
  if (!res.ok) {
    const { error: msg, code } = body as { error?: string; code?: string };
    // R1.10 — the retry wait rides on the response, not in the prose, so the
    // form can quote it back as a number in the reader's language.
    const retryAfter = Number(res.headers.get("Retry-After")) || undefined;
    // R1.11 — the code decides; the message check stays so an older API (which
    // sends no code) still produces a sign-out instead of a stale session.
    const sessionRefused =
      code === "token_invalid" ||
      code === "token_missing" ||
      msg === "invalid or expired token" ||
      msg === "missing bearer token";
    if (res.status === 401 && sessionRefused) {
      throw new ApiAuthError(res.status, msg ?? "", code, retryAfter);
    }
    throw new ApiError(res.status, msg || `HTTP ${res.status}`, code, retryAfter);
  }
  return body as T;
}

// The status is kept on the error so a form can react to the kind of refusal
// (422 field rules, 409 taken name) without parsing prose. The message stays
// the server's, which is already written for a person. `code` is the stable
// machine-readable kind the auth forms branch on (R1.10/D111); it is absent on
// errors that have nothing finer to say than their status.
export class ApiError extends Error {
  status: number;
  code?: string;
  retryAfter?: number;

  constructor(status: number, message: string, code?: string, retryAfter?: number) {
    super(message);
    this.status = status;
    this.code = code;
    this.retryAfter = retryAfter;
  }
}

export class ApiAuthError extends ApiError {}

// --- auth ---
export function register(email: string, password: string, username: string) {
  return request<{ user: User; token: string }>("/api/auth/register", null, {
    method: "POST",
    body: JSON.stringify({ email, password, username }),
  });
}

export function login(email: string, password: string) {
  return request<{ user: User; token: string }>("/api/auth/login", null, {
    method: "POST",
    body: JSON.stringify({ email, password }),
  });
}

export function me(token: string) {
  return request<User>("/api/auth/me", token);
}

// --- seasons & events (R2) ---
export function listSeasons(token: string) {
  return request<{ seasons: Season[] }>("/api/seasons", token);
}

export function createSeason(token: string, s: { name: string; starts_at: string; ends_at: string }) {
  return request<Season>("/api/seasons", token, {
    method: "POST",
    body: JSON.stringify(s),
  });
}

// R9.7/D77 — the season the public board shows by default. `default_season_id`
// is "" when the admin has not pinned one; `effective_season` says which season
// that currently resolves to (the date-based current one in that case).
export type BoardSettings = {
  default_season_id: string;
  effective_season: Season | null; // null only before any season exists
};

export function adminSettings(token: string) {
  return request<BoardSettings>("/api/admin/settings", token);
}

export function setDefaultSeason(token: string, seasonId: string) {
  return request<BoardSettings>("/api/admin/settings", token, {
    method: "PUT",
    body: JSON.stringify({ default_season_id: seasonId }),
  });
}

// D81 — every open/closed event across all seasons; completed events are
// history and are not listed. Season is on each row (`season_name`).
export function listEvents() {
  return request<{ events: EventView[] }>("/api/events", null);
}

// R2.4 — the join link's code resolves with no token: the QR carries the code
// and nothing else, so whoever taps it has no account yet. Case and surrounding
// spaces are forgiven server-side, exactly as the proof code forgives them.
export function resolveJoinCode(code: string) {
  return request<{ event: EventView }>(`/api/join/${encodeURIComponent(code)}`, null);
}

// --- leaderboard (R9) ---

// One leaderboard line. `rating` is the player-facing integer; the engine keeps
// floats so rounding never compounds over a season.
export type LeaderboardPlayer = {
  rank: number;
  user_id: string;
  username: string;
  // R11.3 — where this player's avatar is served, empty when they have none.
  // The image is the one public per-player one, so the board can draw it.
  avatar_url: string;
  rating: number;
  wins: number;
  losses: number;
  draws: number;
  games: number;
  top10: boolean; // ranks 1–10, highlighted regardless of band
  // D74 — true in the `everyone` view for a player who has not reached 15
  // rated games. The official bands never carry a provisional row.
  provisional: boolean;
  games_needed: number; // 0 once calibrated
  games_to_rating: number; // 0 once the RP is visible
};

export type LeaderboardBand = {
  label: string; // "Top 20%" | "Top 60%" | "Participant"
  awarded: boolean;
  players: LeaderboardPlayer[];
};

// A player with a season row who is not ranked yet (D72). They are shown on the
// board, unranked, so the whole field is visible. `rating` is null until five
// rated games (`games_to_rating` counts down to that); `provisional` is true
// from five until fifteen (`games_needed` counts down to being ranked).
export type CalibratingPlayer = {
  user_id: string;
  username: string;
  avatar_url: string;
  rating: number | null;
  rating_visible: boolean;
  provisional: boolean;
  wins: number;
  losses: number;
  draws: number;
  games: number;
  games_needed: number;
  games_to_rating: number;
};

// D74 — the inclusive placement view. `bands` ranks calibrated and provisional
// players together, with provisional rows marked; `calibrating` holds the
// players under five games, whose RP is still hidden.
export type EveryoneBoard = {
  players: number;
  bands: LeaderboardBand[];
  calibrating: CalibratingPlayer[];
};

export type Leaderboard = {
  season: Season;
  players: number; // the official percentile pool: RP-calibrated players only
  bands: LeaderboardBand[]; // the official board — no provisional rows
  everyone: EveryoneBoard; // placements with provisional players included
};

// The homepage. The default board is public — no token, and no season means the
// admin's pinned season, or the date-based current one when none is pinned
// (D77). Naming a season is account-only (D76): it backs the signed-in
// dropdown, so the token is required when `seasonId` is set.
export function leaderboard(seasonId?: string, token?: string | null) {
  const query = seasonId ? `?season_id=${encodeURIComponent(seasonId)}` : "";
  return request<Leaderboard>(`/api/leaderboard${query}`, token ?? null);
}

// --- player profile & match history (R11) ---

// One player's identity card. Rank, band and RP are the board's own numbers —
// the profile reads the standings rather than computing its own. RP appears
// after five rated games; from then until fifteen the card carries
// `provisional: true` and no rank or band. Until five games `rating` is null and
// `games_to_rating` says how many are still needed; `games_needed` counts the
// games left until the player is ranked (D72).
export type PlayerProfile = {
  user_id: string;
  username: string;
  avatar_url: string; // "" when they have none — the client draws its placeholder
  season: Season;
  rating_visible: boolean;
  calibrated: boolean;
  provisional: boolean;
  rating: number | null;
  rank: number | null;
  band: string;
  games_needed: number;
  games_to_rating: number;
  games: number;
  wins: number;
  losses: number;
  draws: number;
  win_percent: number;
};

// One line of a match history (R11.2). `rp_delta` is null for a side that was a
// guest (D34) and for a match recorded before the ±RP was stored — the row then
// shows a dash rather than a zero.
export type HistoryMatch = {
  id: string;
  opponent: string;
  opponent_user_id: string;
  result: "win" | "loss" | "draw";
  rp_delta: number | null;
  event_id: string;
  event_name: string;
  // Which half of the event the match belongs to (R10.2): "group" or
  // "bracket" (the top cut). Empty on a match recorded before stages were
  // stored, in which case the row simply shows no category.
  stage: string;
  // The event's day, in ISO form.
  date: string;
  // When the bracket recorded the result (Challonge's timestamps.updated_at),
  // or null on a row that has none. This is the timestamp the history prints
  // and the key the replay orders a stage by (R11.2).
  played_at: string | null;
  // The round totals from this player's side (R11.2): a 4–3 win is 4 and 3,
  // the same match on the opponent's page is 3 and 4. Both 0 when the match
  // carries no stored score, and the row then shows no score.
  points_for: number;
  points_against: number;
};

// Any player's card and history — your own and everyone else's are the same
// call (R11.1). Both are login-only (R11.4).
export function playerProfile(token: string, userId: string, seasonId?: string) {
  const query = seasonId ? `?season_id=${encodeURIComponent(seasonId)}` : "";
  return request<{ profile: PlayerProfile }>(
    `/api/users/${encodeURIComponent(userId)}/profile${query}`,
    token,
  );
}

export function playerMatches(token: string, userId: string, seasonId?: string) {
  const query = seasonId ? `?season_id=${encodeURIComponent(seasonId)}` : "";
  return request<{ matches: HistoryMatch[] }>(
    `/api/users/${encodeURIComponent(userId)}/matches${query}`,
    token,
  );
}

// R11.3 — set (or replace) your own avatar. Same image rules as a deck photo.
export function uploadAvatar(token: string, file: File) {
  const fd = new FormData();
  fd.append("photo", file);
  return request<{ message: string; avatar_url: string }>("/api/me/avatar", token, {
    method: "PUT",
    body: fd,
  });
}

export function createEvent(
  token: string,
  e: {
    season_id: string;
    name: string;
    date: string;
    location?: string;
    notes?: string;
    price_idr: number;
    deck_size?: number; // G format; omitted → 1G
    status: EventStatus;
    is_rated?: boolean; // omitted → rated (D36)
    challonge_url?: string | null;
  },
) {
  return request<EventView>("/api/events", token, {
    method: "POST",
    body: JSON.stringify({ ...e, challonge_url: e.challonge_url || null }),
  });
}

// --- user administration (R1.6) ---

// Every account, for the admin's user list.
export type AdminUser = {
  id: string;
  email: string;
  username: string;
  // D87 — "staff" is the desk: registration, check-in and bracket entry.
  role: "participant" | "staff" | "admin";
  created_at: string;
  // R1.7 — the account asked for a password reset.
  password_reset_requested: boolean;
  // R1.8 — what the account has actually done, and whether an admin switched
  // it off. A row with zeros in both counts is what the never-played filter
  // hunts for.
  games: number;
  registrations: number;
  disabled: boolean;
};

// The switchboard's server-side filters (R1.8/D96): one narrow slice at a time
// — a role, the disabled accounts, the ones waiting on a reset, or the spam
// shortlist with no activity at all.
export type AdminUserFilter =
  | "never_played"
  | "disabled"
  | "reset_requested"
  | "participant"
  | "staff"
  | "admin";

export function listUsers(token: string, filter?: AdminUserFilter) {
  const q = filter ? `?filter=${filter}` : "";
  return request<{ users: AdminUser[] }>(`/api/admin/users${q}`, token);
}

// D99 — the participant flags themselves as arriving late. The server refuses
// it outside the event day, after the desk has verified them, or for someone
// else's registration.
export function markArrivingLate(token: string, registrationId: string) {
  return request<{ registration: RegistrationView; message: string }>(
    `/api/registrations/${registrationId}/arriving-late`,
    token,
    { method: "POST" },
  );
}

// D107 — the player's arrival signal. The server owns the event window; the
// card only renders the `can_mark_at_desk` answer.
export function markAtDesk(token: string, registrationId: string) {
  return request<{ registration: RegistrationView; message: string }>(
    `/api/registrations/${registrationId}/at-desk`,
    token,
    { method: "POST" },
  );
}

// R1.7 — password recovery. No email service, so: the account asks, an admin
// issues a one-time temporary password, the player signs in and changes it.

// Public, and deliberately the same answer whether or not the email exists.
export function requestPasswordReset(email: string) {
  return request<{ message: string }>("/api/auth/password-reset/request", null, {
    method: "POST",
    body: JSON.stringify({ email }),
  });
}

// Admin: issue a temp password for an account and get it back once.
export function adminResetPassword(token: string, userId: string) {
  return request<{ user: AdminUser; password: string; message: string }>(
    `/api/admin/users/${userId}/reset-password`,
    token,
    { method: "POST" },
  );
}

export function changePassword(token: string, currentPassword: string, newPassword: string) {
  return request<{ message: string }>("/api/me/password", token, {
    method: "POST",
    body: JSON.stringify({ current_password: currentPassword, new_password: newPassword }),
  });
}

// Grant or revoke the admin role. The role rides in the token, so a promoted
// user only becomes an admin after signing in again.
export function setUserRole(token: string, userId: string, role: AdminUser["role"]) {
  return request<{ user: AdminUser; message: string }>(`/api/admin/users/${userId}`, token, {
    method: "PATCH",
    body: JSON.stringify({ role }),
  });
}

// D86 — rename an account. The name is normalized and must be free under the
// same case-insensitive rule as registration; the renamed player keeps the old
// name in their current session until they sign in again.
export function setUsername(token: string, userId: string, username: string) {
  return request<{ user: AdminUser; message: string }>(`/api/admin/users/${userId}`, token, {
    method: "PATCH",
    body: JSON.stringify({ username }),
  });
}

// R1.8 — switch an account off (or back on). A disabled account cannot sign in
// or register for an event; its registrations and matches are left alone, so
// the switch is reversible. The last enabled admin cannot be disabled (409).
export function setUserDisabled(token: string, userId: string, disabled: boolean) {
  return request<{ user: AdminUser; message: string }>(`/api/admin/users/${userId}`, token, {
    method: "PATCH",
    body: JSON.stringify({ disabled }),
  });
}

export function listAllEvents(token: string) {
  return request<{ events: EventView[] }>("/api/admin/events", token);
}

// R2.8 — the admin's edit. `challonge_url: ""` clears the link (the app never
// creates a tournament, so an event may sit without one until the admin builds
// it in the club's community and pastes the URL). `season_id` moves the event
// to another leaderboard until its results have been synced.
export function updateEvent(
  token: string,
  id: string,
  patch: {
    status?: EventStatus;
    name?: string;
    price_idr?: number;
    date?: string;
    deck_size?: number;
    season_id?: string;
    challonge_url?: string;
  },
) {
  return request<EventView>(`/api/events/${id}`, token, {
    method: "PATCH",
    body: JSON.stringify(patch),
  });
}

// --- registrations (R3) ---
// `userID` is the family-manager form (R15.6): the server creates the row for
// that active member and records the manager in created_by_user_id. Without it
// the caller registers themselves.
export function registerForEvent(token: string, eventId: string, userID?: string) {
  return request<{ registration: RegistrationView; message: string }>(
    `/api/events/${eventId}/register`,
    token,
    { method: "POST", body: JSON.stringify(userID ? { user_id: userID } : {}) },
  );
}

export function cancelRegistration(token: string, registrationId: string) {
  return request<{ registration: RegistrationView; message: string }>(
    `/api/registrations/${registrationId}/cancel`,
    token,
    { method: "POST" },
  );
}

// --- family (R15/D108) ---
export function family(token: string) {
  return request<{ family: FamilyView | null }>("/api/family", token);
}

export function createFamily(token: string) {
  return request<{ family: FamilyView }>("/api/family", token, { method: "POST" });
}

export function disbandFamily(token: string) {
  return request<{ message: string }>("/api/family", token, { method: "DELETE" });
}

// R15.8 — any member may leave. A leader's leave disbands the family for
// everyone; a member's leave removes only their own membership.
export function leaveFamily(token: string) {
  return request<{ family: null; disbanded: boolean; message: string }>(
    "/api/family/membership",
    token,
    { method: "DELETE" },
  );
}

// R15.8 — the manager removes one non-leader member. The server refuses this
// while a review is in flight and refuses any attempt to remove the leader.
export function removeFamilyMember(token: string, userId: string) {
  return request<{ family: FamilyView; message: string }>(
    `/api/family/members/${userId}`,
    token,
    { method: "DELETE" },
  );
}

export function generateFamilyInvite(token: string) {
  return request<{ invite: FamilyInvite }>("/api/family/invites", token, { method: "POST" });
}

// Public: the invite page reads this before anyone is signed in.
export function previewFamilyInvite(inviteToken: string) {
  return request<FamilyInvitePreview>(`/api/family/invites/${inviteToken}`, null);
}

export function acceptFamilyInvite(token: string, inviteToken: string) {
  return request<{ family: FamilyView; message: string }>(
    `/api/family/invites/${inviteToken}/accept`,
    token,
    { method: "POST" },
  );
}

export function submitFamily(token: string) {
  return request<{ family: FamilyView; message: string }>("/api/family/submit", token, { method: "POST" });
}

export function submitFamilyUpdate(token: string) {
  return request<{ family: FamilyView; message: string }>("/api/family/submit-update", token, { method: "POST" });
}

// The manager's read side: active family members and their live registrations.
export function familyRegistrations(token: string) {
  return request<{ family: FamilyView; registrations: RegistrationView[] }>("/api/family/registrations", token);
}

export function adminFamilies(token: string) {
  return request<{ families: FamilyView[] }>("/api/admin/families", token);
}

export function approveFamily(token: string, familyId: string, note = "") {
  return request<{ family: FamilyView; message: string }>(
    `/api/admin/families/${familyId}/approve`,
    token,
    { method: "POST", body: JSON.stringify({ note }) },
  );
}

export function rejectFamily(token: string, familyId: string, note: string) {
  return request<{ family: FamilyView; message: string }>(
    `/api/admin/families/${familyId}/reject`,
    token,
    { method: "POST", body: JSON.stringify({ note }) },
  );
}

export function myRegistrations(token: string) {
  return request<{ registrations: RegistrationView[] }>("/api/me/registrations", token);
}

// --- bey check-in API (R4/R5) ---

export function listCatalog() {
  return request<{ parts: CatalogPart[] }>("/api/catalog", null);
}

export function createPart(token: string, type: PartType, name: string) {
  return request<{ id: string; type: PartType; name: string; enabled: boolean }>("/api/admin/parts", token, {
    method: "POST",
    body: JSON.stringify({ type, name }),
  });
}

// Declare one bey's parts (JSON — D18: beys have no photo).
export function submitBey(token: string, registrationId: string, parts: BeyParts) {
  return request<{ bey: BeyView; message: string }>(`/api/registrations/${registrationId}/beys`, token, {
    method: "POST",
    body: JSON.stringify(parts),
  });
}

// myBeys lists the declared beys plus the registration's deck-photo state.
export function myBeys(token: string, registrationId: string) {
  return request<MyBeys>(`/api/registrations/${registrationId}/beys`, token);
}

// Upload (or replace, while editable) the ONE photo of the whole deck.
export function uploadDeckPhoto(token: string, registrationId: string, file: File) {
  const fd = new FormData();
  fd.append("photo", file);
  return request<{ message: string; has_deck_photo: boolean; deck_photo_url: string }>(
    `/api/registrations/${registrationId}/deck-photo`,
    token,
    { method: "POST", body: fd },
  );
}

export function deleteBey(token: string, registrationId: string, beyId: string) {
  return request<{ message: string }>(`/api/registrations/${registrationId}/beys/${beyId}`, token, {
    method: "DELETE",
  });
}

// R5.6/D100/D103/D105 — the per-event queue. The filter narrows to one desk
// working set (desk late, self-late awaiting verification, accepted, or pending)
// and the query searches usernames and proof codes; the unfiltered queue lists
// late players first.
export function adminQueue(
  token: string,
  eventId: string,
  filter?: AdminQueueFilter,
  query?: string,
) {
  const params = new URLSearchParams();
  if (filter) params.set("filter", filter);
  if (query) params.set("q", query);
  const qs = params.toString();
  return request<AdminQueue>(
    `/api/admin/events/${eventId}/registrations${qs ? `?${qs}` : ""}`,
    token,
  );
}

// R5.5 — resolve the proof code a participant shows at the desk (the QR encodes
// a link carrying it) into the same detail view the review queue serves.
export function adminRegistrationByProof(token: string, code: string) {
  return request<{ registration: AdminRegDetail }>(
    `/api/admin/proofs/${encodeURIComponent(code)}`,
    token,
  );
}

export function adminRegistration(token: string, registrationId: string) {
  return request<{ registration: AdminRegDetail }>(`/api/admin/registrations/${registrationId}`, token);
}

// R5.2/D55 — the desk press. The mark is which button the admin pressed
// ("verified" = at the table, "arriving_late" = verified without being there);
// both verify and add the player to the bracket (R6.1); Verified also settles
// the fee (D102). The mark only ever upgrades, so pressing the same one again
// changes nothing.
export function adminConfirm(token: string, registrationId: string, mark: CheckinMark) {
  return request<{ registration: AdminRegDetail; mark: CheckinMark; message: string }>(
    `/api/admin/registrations/${registrationId}/confirm`,
    token,
    { method: "POST", body: JSON.stringify({ mark }) },
  );
}

export function adminRetake(token: string, registrationId: string, note: string) {
  return request<{ registration: AdminRegDetail; message: string }>(
    `/api/admin/registrations/${registrationId}/retake`,
    token,
    { method: "POST", body: JSON.stringify({ note }) },
  );
}

// Admin records/corrects one bey's parts on their own device (JSON, D18).
export function adminRecordBey(token: string, registrationId: string, parts: BeyParts) {
  return request<{ bey: AdminBey; message: string }>(
    `/api/admin/registrations/${registrationId}/beys`,
    token,
    { method: "POST", body: JSON.stringify(parts) },
  );
}

// Admin captures the whole deck photo on their own device (R5.2, D18).
export function adminDeckPhoto(token: string, registrationId: string, file: File) {
  const fd = new FormData();
  fd.append("photo", file);
  return request<{ message: string }>(`/api/admin/registrations/${registrationId}/deck-photo`, token, {
    method: "POST",
    body: fd,
  });
}

// fetch an authenticated photo and expose it as an object URL for <img>.
export async function authedImage(url: string, token: string): Promise<string> {
  const res = await fetch(url, { headers: { Authorization: `Bearer ${token}` } });
  if (!res.ok) throw new Error(`Photo HTTP ${res.status}`);
  const blob = await res.blob();
  return URL.createObjectURL(blob);
}

// R6 — add a confirmed registration to the event's Challonge bracket. The
// bracket is the one the admin linked to the event (D56); an event with no link
// is a 409 (the app never creates tournaments). Errors otherwise keep the
// registration `confirmed` so the admin can retry.
export function adminAddToBracket(token: string, registrationId: string) {
  return request<{ message: string }>(
    `/api/admin/registrations/${registrationId}/add-to-bracket`,
    token,
    { method: "POST" },
  );
}

// R6 event-card action — add every CONFIRMED participant to the event's linked
// Challonge bracket. The admin builds the bracket in the club's community and
// links it (D56); an event with no link is a 409. Idempotent: re-running only
// adds the ones not yet in the bracket.
export type BracketSyncResult = {
  bracket_url: string;
  added: number;
  already_added: number;
  not_confirmed: number;
  failures: { registration_id: string; username: string; error: string }[];
  message: string;
};

export function adminSyncToBracket(token: string, eventId: string) {
  return request<BracketSyncResult>(`/api/admin/events/${eventId}/sync-to-bracket`, token, {
    method: "POST",
  });
}

// R10 — fold the bracket's FINISHED matches into the season's Rank Points.
// Admin-triggered and idempotent: pressing it again after the bracket changes
// only applies what is new (a match already recorded is never counted twice).
export type RatingSyncResult = {
  bracket_url: string;
  matches: number; // every match on the bracket
  completed: number; // of those, finished
  applied: number; // newly folded into RP
  already_rated: number; // finished but recorded by an earlier sync
  draws: number; // scoreless/tied matches left unrated (a 0–0 is a no-show)
  removed: number; // previously rated scoreless matches deleted by this run
  skipped: number; // finished but unratable: bye, no winner, or guest v guest
  players: number; // distinct accounts whose RP moved
  guests: string[]; // participants with no account — rated at the anchor (D34)
  message: string;
};

export function adminSyncRatings(token: string, eventId: string) {
  return request<RatingSyncResult>(`/api/admin/events/${eventId}/sync-ratings`, token, {
    method: "POST",
  });
}

// R6.6 — "view all matches" for an event's bracket. The backend pulls EVERY
// match (both the group stage and the double-elimination top cut) from
// Challonge, paging until the list is exhausted, and resolves each side to a
// player name. Any signed-in user may read these — results are public.
export type MatchPlayer = { id: string; name: string };
export type MatchRow = {
  id: string;
  stage: "group" | "bracket"; // group stage vs double-elimination top cut
  round: number;
  identifier: string;
  state: string; // pending | open | complete
  scores: string; // raw Challonge score string, e.g. "3 - 0"
  player1?: MatchPlayer;
  player2?: MatchPlayer;
  winner: "" | "player1" | "player2"; // which side won ("" when not decided)
  draw: boolean; // a completed draw (Challonge tie, or a scoreless 0–0) — left unrated
  played_at?: string; // when the bracket recorded it, absent when unknown
};

export type EventMatchesResult = {
  event: EventView;
  bracket_url: string | null;
  group_total: number; // matches in the round-robin group stage
  bracket_total: number; // matches in the double-elimination top cut
  matches: MatchRow[];
};

export function eventMatches(token: string, eventId: string) {
  return request<EventMatchesResult>(`/api/events/${eventId}/matches`, token);
}
