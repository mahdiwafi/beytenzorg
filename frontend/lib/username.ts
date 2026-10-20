// The username rule, mirrored from the backend (D85). Keep this in sync with
// auth.validUsername: the API stays the source of truth, and this copy exists
// only so the register form can say what is wrong while the person types.
//
// The backend collapses whitespace before validating, so validation here does
// too: a trailing space mid-name must not read as an error when "Wafi Bey" is
// still being typed.

const ALLOWED = /^[A-Za-z0-9 ._'-]*$/;
const STARTS_AND_ENDS = /^[A-Za-z0-9_][A-Za-z0-9 ._'-]{1,18}[A-Za-z0-9_]$/;

export type UsernameProblem = "length" | "characters" | "edges" | null;

export function normalizeUsername(value: string): string {
  return value.trim().replace(/\s+/g, " ");
}

export function usernameProblem(raw: string): UsernameProblem {
  const name = normalizeUsername(raw);
  if (!name) return null; // the field is required; do not nag before a keypress
  if (name.length < 3 || name.length > 20) return "length";
  if (!ALLOWED.test(name)) return "characters";
  if (!STARTS_AND_ENDS.test(name)) return "edges";
  return null;
}
