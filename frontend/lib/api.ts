// API client. All calls go to the same origin; Next proxies /api/* to the Go
// backend at request time (app/api/[...path]/route.ts).
export type User = {
  id: string;
  email: string;
  username: string;
  role: "participant" | "admin";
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
  status: EventStatus;
  is_rated: boolean;
  challonge_url: string | null;
};

export type RegistrationView = {
  id: string;
  event: EventView;
  status: "registered" | "submitted" | "confirmed" | "added_to_bracket" | "cancelled";
  created_at: string;
  confirmed_at?: string;
  proof_code?: string;
};

async function request<T>(path: string, token: string | null, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    ...init,
    headers: {
      "Content-Type": "application/json",
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
      ...(init?.headers ?? {}),
    },
  });
  const body = await res.json().catch(() => ({}));
  if (!res.ok) {
    const msg = (body as { error?: string }).error;
    if (res.status === 401 && (msg === "invalid or expired token" || msg === "missing bearer token")) {
      throw new ApiAuthError(msg);
    }
    throw new Error(msg || `HTTP ${res.status}`);
  }
  return body as T;
}

export class ApiAuthError extends Error {}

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

export function listEvents() {
  return request<{ season: Season; events: EventView[] }>("/api/events", null);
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
    status: EventStatus;
    is_rated: boolean;
    challonge_url?: string | null;
  },
) {
  return request<EventView>("/api/events", token, {
    method: "POST",
    body: JSON.stringify({ ...e, challonge_url: e.challonge_url || null }),
  });
}

export function listAllEvents(token: string) {
  return request<{ events: EventView[] }>("/api/admin/events", token);
}

export function updateEvent(
  token: string,
  id: string,
  patch: { status?: EventStatus; name?: string; price_idr?: number; date?: string },
) {
  return request<EventView>(`/api/events/${id}`, token, {
    method: "PATCH",
    body: JSON.stringify(patch),
  });
}

// --- registrations (R3) ---
export function registerForEvent(token: string, eventId: string) {
  return request<{ registration: RegistrationView; message: string }>(
    `/api/events/${eventId}/register`,
    token,
    { method: "POST" },
  );
}

export function myRegistrations(token: string) {
  return request<{ registrations: RegistrationView[] }>("/api/me/registrations", token);
}
