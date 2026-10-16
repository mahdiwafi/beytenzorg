// Avatar placeholders. A player with an uploaded avatar is drawn from it
// (/api/users/{id}/avatar); everyone else — and the instant before an image
// loads — is their initials on a colour pair derived from their username: the
// same player looks the same on the board, in the navbar and on their profile,
// with nothing stored server-side. The two-stop gradient matches the club kit's
// lime→green so the fallback still reads as the brand.

const PALETTE: [string, string][] = [
  ["#e8ffb0", "#8ac541"],
  ["#dcec74", "#5f9c1e"],
  ["#cfe3ff", "#7aa7e6"],
  ["#d7c7ff", "#8f74e0"],
  ["#ffc9de", "#e0709f"],
  ["#bfeee0", "#4fb79b"],
  ["#ffe6a8", "#d9a72e"],
  ["#ffd9b8", "#dd8f4e"],
  ["#ffb9b0", "#d9614f"],
  ["#b9e6d6", "#3f8f86"],
];

// "wafi" → "WA" · "Nova Strike" → "NS" · a name with symbols keeps its letters.
export function initials(name: string): string {
  const cleaned = (name || "").trim();
  if (!cleaned) return "?";
  const words = cleaned.split(/[\s_.\-]+/).filter(Boolean);
  if (words.length >= 2) {
    return (firstLetter(words[0]) + firstLetter(words[1])).toUpperCase();
  }
  return Array.from(cleaned).slice(0, 2).join("").toUpperCase() || "?";
}

function firstLetter(word: string): string {
  return Array.from(word)[0] ?? "";
}

export function avatarPalette(name: string): { a: string; b: string } {
  let hash = 0;
  for (const ch of name || "?") {
    hash = (hash * 31 + (ch.codePointAt(0) ?? 0)) % 9973;
  }
  const [a, b] = PALETTE[hash % PALETTE.length];
  return { a, b };
}
