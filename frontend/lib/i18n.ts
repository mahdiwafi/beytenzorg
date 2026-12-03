"use client";

// D80 — the app speaks English and Indonesian. The locale lives in one small
// external store (the same pattern as lib/session.ts), so every client component
// re-renders the moment the navbar toggle flips it, with no provider to thread
// through the tree. The server snapshot is English: that keeps hydration
// deterministic before localStorage is read, and English is the default for a
// visitor who has never chosen.
//
// The dictionary is keyed by the English sentence itself. That keeps call sites
// readable (`t("My registrations")`) and makes a missing translation fall back
// to English instead of rendering a key. Dynamic sentences use `{name}`
// placeholders.

import { useCallback, useEffect, useSyncExternalStore } from "react";

export type Locale = "id" | "en";

const STORAGE_KEY = "beytenzorg_locale";

let current: Locale = "en";
let adopted = false;
const listeners = new Set<() => void>();

function emit(next: Locale) {
  current = next;
  if (typeof document !== "undefined") document.documentElement.lang = next;
  for (const l of listeners) l();
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

// Read the stored choice once per page load. Anything else (no value, an old
// malformed value) leaves the English default in place.
function adopt() {
  if (adopted || typeof window === "undefined") return;
  adopted = true;
  let stored: string | null = null;
  try {
    stored = localStorage.getItem(STORAGE_KEY);
  } catch {
    /* storage blocked — the default stands */
  }
  if (stored === "id" || stored === "en") emit(stored);
}

export function useLocale(): Locale {
  const locale = useSyncExternalStore(subscribe, () => current, () => "en" as Locale);
  useEffect(adopt, []);
  return locale;
}

export function setLocale(next: Locale) {
  adopted = true;
  try {
    localStorage.setItem(STORAGE_KEY, next);
  } catch {
    /* a blocked store only costs the preference, not the switch */
  }
  emit(next);
}

type Vars = Record<string, string | number>;
export type Translate = (phrase: string, vars?: Vars) => string;

function fill(text: string, vars?: Vars): string {
  if (!vars) return text;
  return text.replace(/\{(\w+)\}/g, (whole, key: string) =>
    key in vars ? String(vars[key]) : whole,
  );
}

// `t` is the only translation surface. A phrase not in the dictionary is shown
// as-is, which is how a half-finished translation degrades honestly.
export function translate(locale: Locale, phrase: string, vars?: Vars): string {
  return fill(locale === "id" ? (ID[phrase] ?? phrase) : phrase, vars);
}

export function useT() {
  const locale = useLocale();
  // Stable for the life of a locale: an effect may list `t` as a dependency
  // without re-running on every render (the scan lookup learned this the hard
  // way), and it re-runs exactly when the language changes.
  const t = useCallback(
    (phrase: string, vars?: Vars) => translate(locale, phrase, vars),
    [locale],
  );
  return { locale, setLocale, t };
}

// Date and number formatting follow the language, not the device: an English
// phone reading the Indonesian app should still print Indonesian months.
export function localeTag(locale: Locale): string {
  return locale === "id" ? "id-ID" : "en-GB";
}

const ID: Record<string, string> = {
  // ---- navbar and shared chrome ----
  "Sections": "Bagian",
  "Leaderboard": "Papan peringkat",
  "Events": "Event",
  "My registrations": "Pendaftaran saya",
  "My history": "Riwayat saya",
  "Admin": "Admin",
  "How to play": "Cara bermain",
  "Your profile": "Profil kamu",
  "your profile": "profil kamu",
  "Log out": "Keluar",
  "Log in": "Masuk",
  "Create account": "Buat akun",
  "Open menu": "Buka menu",
  "Close menu": "Tutup menu",
  "Account": "Akun",
  "View profile": "Lihat profil",
  "Account settings": "Pengaturan akun",
  "Switch to English": "Ganti ke bahasa Inggris",
  "Switch to Indonesian": "Ganti ke bahasa Indonesia",
  "Language": "Bahasa",

  // ---- board ----
  "Season": "Musim",
  "Rank Points": "Poin Peringkat",
  "resets each season": "direset setiap musim",
  "How are ratings counted?": "Bagaimana rating dihitung?",
  "Leaderboard view": "Tampilan papan peringkat",
  "Everyone": "Semua",
  "Ranked only": "Hanya berperingkat",
  "Default": "Bawaan",
  "Could not load that season.": "Gagal memuat musim itu.",
  "Placements include provisional players, marked as such.":
    "Posisi mencakup pemain sementara, yang ditandai.",
  "Official board — calibrated players only. {n} still calibrating.":
    "Papan resmi — hanya pemain terkalibrasi. {n} masih dalam kalibrasi.",
  "Official board — calibrated players only.":
    "Papan resmi — hanya pemain terkalibrasi.",
  "{n} provisional player marked. Placements are a preview; the official board is one tap away.":
    "{n} pemain sementara ditandai. Posisi ini pratinjau; papan resmi tinggal satu ketuk.",
  "{n} provisional players marked. Placements are a preview; the official board is one tap away.":
    "{n} pemain sementara ditandai. Posisi ini pratinjau; papan resmi tinggal satu ketuk.",
  "players shown": "pemain ditampilkan",
  "ranked players": "pemain berperingkat",
  "Nobody has played a rated match yet this season. Rank Points appear after 5 rated matches, and a player joins the ranks at 15.":
    "Belum ada yang memainkan pertandingan berperingkat musim ini. Poin Peringkat muncul setelah 5 pertandingan berperingkat, dan pemain masuk peringkat resmi di 15.",
  "No ranked players yet.": "Belum ada pemain berperingkat.",
  "{n} still calibrating — switch to Everyone to see where they place.":
    "{n} masih dalam kalibrasi — pilih Semua untuk melihat posisinya.",
  "Players appear here once they reach 15 rated matches.":
    "Pemain muncul di sini setelah mencapai 15 pertandingan berperingkat.",
  "Awarded": "Diraih",
  "Top 20%": "20% teratas",
  "Top 60%": "60% teratas",
  "Participant": "Peserta",
  "Draft": "Draf",
  "Open": "Dibuka",
  "Closed": "Ditutup",
  "Completed": "Selesai",
  "Registered": "Terdaftar",
  "Deck submitted": "Dek dikirim",
  "Confirmed": "Terkonfirmasi",
  "In bracket": "Di bracket",
  "Cancelled": "Dibatalkan",
  "Calibrating · {n} players": "Kalibrasi · {n} pemain",
  "Unranked": "Belum berperingkat",
  "You": "Kamu",
  "Not on the board in this season": "Tidak ada di papan pada musim ini",
  "Not on the board yet — RP appears after 5 rated matches":
    "Belum ada di papan — RP muncul setelah 5 pertandingan berperingkat",
  "My profile →": "Profil saya →",
  "Your name here?": "Namamu di sini?",
  "An account keeps your Rank Points, your deck and your match history":
    "Akun menyimpan Poin Peringkat, dek, dan riwayat pertandinganmu",
  "Join": "Gabung",
  "Top three players": "Tiga pemain teratas",
  "Champion": "Juara",
  "2nd place": "Peringkat 2",
  "3rd place": "Peringkat 3",
  "Provisional": "Sementara",
  "{n} to RP": "{n} lagi ke RP",
  "{n} to ranked": "{n} lagi untuk berperingkat",
  "{n} matches to RP": "{n} pertandingan lagi ke RP",
  "{n} players": "{n} pemain",
  "{shown} of {total} players": "{shown} dari {total} pemain",
  "The board opens with the first season — no season has been created yet, or the standings could not be loaded. Reload in a moment.":
    "Papan terbuka bersama musim pertama — belum ada musim yang dibuat, atau klasemen gagal dimuat. Muat ulang sebentar lagi.",

  // ---- auth: shared ----
  "Beyblade X · Rank Points reset each season":
    "Beyblade X · Poin Peringkat direset setiap musim",
  "This season": "Musim ini",
  "Top 3": "3 teratas",

  // ---- login ----
  "Welcome back": "Selamat datang kembali",
  "Sign in to manage your deck, your registrations and your matches.":
    "Masuk untuk mengelola dek, pendaftaran, dan pertandinganmu.",
  "Own the": "Kuasai",
  "season.": "musimnya.",
  "Register, check in at the desk, and climb the Rank Points table — every rated match counts.":
    "Daftar, check-in di meja, dan naiki tabel Poin Peringkat — setiap pertandingan berperingkat dihitung.",
  "New here?": "Baru di sini?",
  "Create an account": "Buat akun",
  "Email": "Email",
  "Password": "Kata sandi",
  "Hide": "Sembunyikan",
  "Show": "Tampilkan",
  "Forgot password?": "Lupa kata sandi?",
  "Signing in…": "Sedang masuk…",
  "Sign in": "Masuk",
  "or": "atau",
  "Your session expired — sign in again.": "Sesimu berakhir — masuk lagi.",
  "Could not reach the server. Check your connection and try again.":
    "Tidak bisa menghubungi server. Periksa koneksimu dan coba lagi.",
  // R1.10/D111 — one sentence per kind of sign-in refusal. The wrong-email and
  // wrong-password cases share the first one on purpose: the form must not tell
  // those apart.
  "Email or password is wrong. If you have forgotten it, ask the admin for a reset.":
    "Email atau kata sandi salah. Kalau kamu lupa, minta reset ke admin.",
  "This account is disabled. Ask an admin to switch it back on.":
    "Akun ini dinonaktifkan. Minta admin mengaktifkannya lagi.",
  "Too many tries. Wait {seconds} seconds, then try again.":
    "Terlalu banyak percobaan. Tunggu {seconds} detik, lalu coba lagi.",
  "Could not sign in. Try again in a moment.": "Tidak bisa masuk. Coba lagi sebentar lagi.",
  "The server had a problem. Try again in a moment.":
    "Server sedang bermasalah. Coba lagi sebentar lagi.",

  // ---- R1.11/D112 — every refusal a screen shows, one sentence per code ----
  "That email already has an account. Sign in instead, or ask the admin for a reset.":
    "Email itu sudah punya akun. Masuk saja, atau minta reset ke admin.",
  "Enter a valid email address.": "Masukkan alamat email yang valid.",
  "The username must be 3–20 characters: letters, numbers, spaces, dots, dashes, apostrophes or underscores, starting and ending with a letter, number or underscore.":
    "Nama pengguna harus 3–20 karakter: huruf, angka, spasi, titik, tanda hubung, apostrof, atau garis bawah; diawali dan diakhiri huruf, angka, atau garis bawah.",
  "The password must be at least 8 characters.": "Kata sandi minimal 8 karakter.",
  "Some of those details are not valid. Check them and try again.":
    "Ada data yang tidak valid. Periksa lagi lalu coba.",
  "That is not your current password.": "Itu bukan kata sandi kamu yang sekarang.",
  "This event is not open for registration.": "Event ini belum dibuka untuk pendaftaran.",
  "You are already registered for this event.": "Kamu sudah terdaftar di event ini.",
  "This registration can no longer be cancelled — the desk has already confirmed it.":
    "Pendaftaran ini tidak bisa dibatalkan lagi — meja sudah mengonfirmasinya.",
  "Arriving late can no longer be marked for this registration.":
    "Tanda datang terlambat sudah tidak bisa dipakai untuk pendaftaran ini.",
  "The at-desk mark is not open for this registration.":
    "Tanda sudah di meja belum dibuka untuk pendaftaran ini.",
  "That registration is not confirmed yet.": "Pendaftaran itu belum dikonfirmasi.",
  "Someone at the desk already handled this player. Refresh the queue.":
    "Pemain ini sudah ditangani di meja. Muat ulang antreannya.",
  "One of those parts is not in the catalog any more. Pick another.":
    "Salah satu part itu sudah tidak ada di katalog. Pilih yang lain.",
  "That photo must be a png, jpeg, gif or webp image up to 5 MB.":
    "Fotonya harus png, jpeg, gif, atau webp maksimal 5 MB.",
  "This registration can no longer change its beys.":
    "Pendaftaran ini sudah tidak bisa mengubah bey-nya.",
  "This event's format is already full — no more beys can be added.":
    "Format event ini sudah penuh — tidak bisa menambah bey lagi.",
  "Those parts do not make a legal bey.": "Part-part itu tidak membentuk bey yang sah.",
  "An Over Blade only fits a CX Expand (Metal) main blade.":
    "Over Blade hanya cocok untuk main blade CX Expand (Metal).",
  "That blade takes a different kind of ratchet.": "Blade itu memakai jenis ratchet yang berbeda.",
  "A part may only be used once per deck.": "Satu part hanya boleh dipakai sekali per dek.",
  "This account already belongs to a family.": "Akun ini sudah tergabung dalam keluarga.",
  "This account already manages a family.": "Akun ini sudah mengelola keluarga.",
  "The family can no longer be changed in its current state.":
    "Keluarga ini tidak bisa diubah lagi dalam statusnya sekarang.",
  "The family is not active yet.": "Keluarga ini belum aktif.",
  "The family is already waiting for admin review.": "Keluarga ini sedang menunggu review admin.",
  "The family leader cannot join as a member.":
    "Pemimpin keluarga tidak bisa ikut sebagai anggota.",
  "That family member is not active yet.": "Anggota keluarga itu belum aktif.",
  "The family is waiting for admin review — try again after it.":
    "Keluarga sedang menunggu review admin — coba lagi setelah selesai.",
  "The leader cannot be removed from their own family.":
    "Pemimpin tidak bisa dikeluarkan dari keluarganya sendiri.",
  "There are no pending family members to submit.":
    "Tidak ada anggota keluarga baru untuk diajukan.",
  "That season name is already used.": "Nama musim itu sudah dipakai.",
  "That part name is already used.": "Nama part itu sudah dipakai.",
  "The last admin cannot be demoted or disabled.":
    "Admin terakhir tidak bisa diturunkan atau dinonaktifkan.",
  "This event already has synced results, so its season cannot change.":
    "Event ini sudah punya hasil tersinkron, jadi musimnya tidak bisa diganti.",
  "This event has no Challonge bracket linked yet.":
    "Event ini belum punya bracket Challonge yang ditautkan.",
  "That bracket is not finished yet.": "Bracket itu belum selesai.",
  "That player is already in the bracket.": "Pemain itu sudah ada di bracket.",
  "We could not find that.": "Kami tidak menemukan itu.",
  "This needs a desk or admin account.": "Ini butuh akun meja atau admin.",
  "This needs an admin account.": "Ini butuh akun admin.",
  "Add a note so the leader knows what to fix before resubmitting.":
    "Tambahkan catatan supaya pemimpin tahu apa yang harus diperbaiki sebelum mengirim ulang.",
  "That photo did not upload properly. Choose the file again.":
    "Fotonya tidak terunggah dengan benar. Pilih lagi berkasnya.",

  // ---- register ----
  "Create your account": "Buat akunmu",
  "Your username is what the world sees — on the board, and in the bracket.":
    "Nama pengguna adalah yang dilihat orang lain — di papan peringkat dan di bracket.",
  "Three steps": "Tiga langkah",
  "to the stage.": "menuju panggung.",
  "Pick a unique username — it is how you appear on the board.":
    "Pilih nama pengguna yang unik — itulah namamu di papan peringkat.",
  "Optional: declare your beys and add one deck photo. Skipping it costs you nothing.":
    "Opsional: deklarasikan bey-mu dan tambahkan satu foto dek. Melewatinya tidak masalah.",
  "The bracket is synced when it finishes, and your Rank Points follow.":
    "Bracket disinkronkan setelah selesai, lalu Poin Peringkatmu mengikuti.",
  "Already registered?": "Sudah terdaftar?",
  "Sign in instead": "Masuk saja",
  "Username": "Nama pengguna",
  "3–20 · letters, numbers, spaces, . _ ' - · shows on the leaderboard":
    "3–20 · huruf, angka, spasi, . _ ' - · tampil di papan peringkat",
  "Start and end with a letter, number or underscore": "Awali dan akhiri dengan huruf, angka, atau garis bawah",
  "Username must be 3–20 characters.": "Nama pengguna harus 3–20 karakter.",
  "Use only letters, numbers, spaces, dots, dashes, apostrophes or underscores.":
    "Gunakan hanya huruf, angka, spasi, titik, tanda hubung, apostrof, atau garis bawah.",
  "Username must start and end with a letter, number or underscore.":
    "Nama pengguna harus diawali dan diakhiri dengan huruf, angka, atau garis bawah.",
  "Confirm password": "Konfirmasi kata sandi",
  "I agree to the club rules, and to my match results and username appearing on the public leaderboard.":
    "Saya setuju dengan aturan klub, dan hasil pertandingan serta nama pengguna saya tampil di papan peringkat publik.",
  "Creating…": "Membuat…",
  "The two passwords do not match.": "Kedua kata sandi tidak cocok.",
  "Could not create the account.": "Gagal membuat akun.",
  "Use 8+ characters with a number and a symbol.":
    "Gunakan 8+ karakter dengan angka dan simbol.",
  "Too short": "Terlalu pendek",
  "Weak": "Lemah",
  "Fair": "Cukup",
  "Good": "Bagus",
  "Strong": "Kuat",

  // ---- forgot ----
  "Forgot your password?": "Lupa kata sandi?",
  "Ask the admin for a reset — you only need the email on your account. The admin knows your username, can check the request, and will hand you a one-time temporary password. Sign in with it, then set your own under Account.":
    "Minta reset ke admin — kamu hanya perlu memberikan email yang terdaftar di akunmu. Admin tahu nama penggunamu, bisa mengecek permintaan itu, lalu memberimu kata sandi sementara sekali pakai. Masuk dengan kata sandi itu, lalu buat kata sandimu sendiri di Pengaturan akun.",
  "Request a password reset →": "Minta reset kata sandi →",
  "Enter the email on your account and an admin will check the request. There is no reset email — the admin knows your username and hands you a one-time temporary password. Sign in with it, then set your own under Account.":
    "Masukkan email yang terdaftar di akunmu dan admin akan mengecek permintaannya. Tidak ada email reset — admin tahu nama penggunamu dan akan memberimu kata sandi sementara sekali pakai. Masuk dengan kata sandi itu, lalu buat kata sandimu sendiri di Pengaturan akun.",
  "Request received. An admin will hand you a temporary password at the next event. Sign in with it, then set your own under Account.":
    "Permintaan diterima. Admin akan memberimu kata sandi sementara di event berikutnya. Masuk dengan kata sandi itu, lalu buat kata sandimu sendiri di Pengaturan akun.",
  "← Back to sign in": "← Kembali ke halaman masuk",
  "Sending…": "Mengirim…",
  "Send reset request": "Kirim permintaan reset",

  // ---- account ----
  "Signed in as": "Masuk sebagai",
  "Change password": "Ubah kata sandi",
  "This is how you replace a temporary password an admin handed you.":
    "Di sinilah kamu mengganti kata sandi sementara dari admin.",
  "Current password": "Kata sandi saat ini",
  "New password (8+ chars)": "Kata sandi baru (8+ karakter)",
  "Saving…": "Menyimpan…",
  "Update password": "Perbarui kata sandi",
  "Could not change the password": "Gagal mengubah kata sandi",
  "Signing you in…": "Sedang memproses masuk…",
  "Loading…": "Memuat…",

  // ---- events ----
  "Refresh": "Muat ulang",
  "No events open yet. Check back soon.":
    "Belum ada event yang terbuka. Cek lagi nanti.",
  "Could not load the events.": "Gagal memuat event.",
  "Registration failed": "Pendaftaran gagal",
  "rated": "berperingkat",
  "friendly": "persahabatan",
  "Free": "Gratis",
  "Paid at the desk — QR or cash.": "Dibayar di meja — QR atau tunai.",
  "Bracket ↗": "Bracket ↗",
  "{n} group matches": "{n} pertandingan grup",
  "{n} final matches": "{n} pertandingan final",
  "Hide matches": "Sembunyikan pertandingan",
  "View matches": "Lihat pertandingan",
  "You are registered": "Kamu terdaftar",
  "Register": "Daftar",
  "Registration closed": "Pendaftaran ditutup",
  "Failed to load matches": "Gagal memuat pertandingan",
  "Matches": "Pertandingan",
  "Full bracket ↗": "Bracket lengkap ↗",
  "Close": "Tutup",
  "Could not load matches: {error}": "Gagal memuat pertandingan: {error}",
  "No matches have been played on this bracket yet.":
    "Belum ada pertandingan yang dimainkan di bracket ini.",
  "winner": "pemenang",
  "name": "nama",
  "your match": "pertandinganmu",
  "Group stage": "Babak grup",
  "Final stage": "Babak final",
  "round robin · {n} matches": "round robin · {n} pertandingan",
  "double elimination · {n} matches": "eliminasi ganda · {n} pertandingan",
  "draw, not rated": "seri, tidak dinilai",
  "pending": "menunggu",

  // ---- registrations ----
  "You haven't registered for any event yet.":
    "Kamu belum mendaftar ke event mana pun.",
  "Could not load your registrations.": "Gagal memuat pendaftaranmu.",

  // ---- profile and history ----
  "Could not load this profile.": "Gagal memuat profil ini.",
  "Match history": "Riwayat pertandingan",
  "{n} rated match": "{n} pertandingan berperingkat",
  "{n} rated matches": "{n} pertandingan berperingkat",
  "All matches →": "Semua pertandingan →",
  "My registrations →": "Pendaftaran saya →",
  "Account settings →": "Pengaturan akun →",
  "Uploading…": "Mengunggah…",
  "Replace": "Ganti",
  "Add photo": "Tambah foto",
  "Could not upload that image.": "Gagal mengunggah gambar itu.",
  "Calibrating": "Kalibrasi",
  "Rank #{n}": "Peringkat #{n}",
  "{n} rated match this season": "{n} pertandingan berperingkat musim ini",
  "{n} rated matches this season": "{n} pertandingan berperingkat musim ini",
  "{n} match to be ranked": "{n} pertandingan lagi untuk berperingkat",
  "{n} matches to be ranked": "{n} pertandingan lagi untuk berperingkat",
  "{n} match to go": "{n} pertandingan lagi",
  "{n} matches to go": "{n} pertandingan lagi",
  "Last {n}": "{n} terakhir",
  "Win rate": "Persentase menang",
  "{n} of {m} this season": "{n} dari {m} musim ini",
  "played this season": "dimainkan musim ini",
  "Record": "Rekor",
  "W–L": "M–K",
  "this season": "musim ini",
  "Rank": "Peringkat",
  "{n} more to be ranked": "{n} lagi untuk berperingkat",
  "{n} more for Rank Points": "{n} lagi untuk Poin Peringkat",
  "Rank Points trend": "Tren Poin Peringkat",
  "{change} over {n} rated match": "{change} dalam {n} pertandingan berperingkat",
  "{change} over {n} rated matches": "{change} dalam {n} pertandingan berperingkat",
  "graded newest first": "dinilai dari yang terbaru",
  "Search opponent, event or date…": "Cari lawan, event, atau tanggal…",
  "All": "Semua",
  "Wins": "Menang",
  "Losses": "Kalah",
  "No rated matches yet. Rank Points appear once a tournament’s bracket is synced — 5 rated matches reveal your RP in Everyone; 15 put you on the official board.":
    "Belum ada pertandingan berperingkat. Poin Peringkat muncul setelah bracket turnamen disinkronkan — 5 pertandingan berperingkat menampilkan RP-mu di Everyone; 15 menempatkanmu di papan resmi.",
  "No rated matches yet this season.":
    "Belum ada pertandingan berperingkat musim ini.",
  "No matches fit that search. Try another opponent or event.":
    "Tidak ada pertandingan yang cocok. Coba lawan atau event lain.",
  "Win": "Menang",
  "Loss": "Kalah",
  "Draw": "Seri",
  "Top cut": "Top cut",
  "Unnamed event": "Event tanpa nama",
  "recorded {date}": "dicatat {date}",
  "When the bracket recorded this match": "Saat bracket mencatat pertandingan ini",
  "Points won – points lost": "Poin menang – poin kalah",
  "All {n} matches →": "Semua {n} pertandingan →",

  // ---- join ----
  "Could not join this event.": "Gagal bergabung ke event ini.",
  "That link doesn't open an event": "Tautan itu tidak membuka event",
  "We couldn't find an event with the code {code}. Ask for the link again, or check the code for a typo.":
    "Kami tidak menemukan event dengan kode {code}. Minta tautannya lagi, atau periksa salah ketik.",
  "Back to the leaderboard": "Kembali ke papan peringkat",
  "Opening the event…": "Membuka event…",
  "You're in ✓ — {status}.": "Kamu terdaftar ✓ — {status}.",
  "Show my desk QR": "Tampilkan QR meja saya",
  "Show desk QR": "Tampilkan QR meja",
  "Declaring a deck is optional — you can show this QR at the desk with nothing declared at all.":
    "Deklarasi dek bersifat opsional — kamu bisa menunjukkan QR ini di meja tanpa mendeklarasikan apa pun.",
  "Sign in or create an account, and you'll land right back here to join.":
    "Masuk atau buat akun, dan kamu akan kembali ke sini untuk bergabung.",
  "The code is kept, so you can still open this event afterwards.":
    "Kodenya tetap disimpan, jadi kamu masih bisa membuka event ini nanti.",
  "Sign in to join": "Masuk untuk bergabung",
  "Joining…": "Bergabung…",
  "Join this event": "Gabung event ini",
  "This event isn't open yet — the link works once the admin opens registration.":
    "Event ini belum dibuka — tautannya berfungsi setelah admin membuka pendaftaran.",
  "Registration for this event is closed.":
    "Pendaftaran untuk event ini sudah ditutup.",

  // ---- desk scan ----
  "Your session has expired — sign in again and rescan.":
    "Sesimu berakhir — masuk lagi lalu pindai ulang.",
  "No registration matches code {code}.":
    "Tidak ada pendaftaran yang cocok dengan kode {code}.",
  "Code {code} is a desk scan — it needs an admin account to open.":
    "Kode {code} adalah pindai meja — butuh akun admin untuk membukanya.",
  "The desk lookup timed out — check the connection and scan again.":
    "Pencarian meja habis waktu — periksa koneksi lalu pindai lagi.",
  "Could not open the scanned code.": "Gagal membuka kode yang dipindai.",
  "Opening the scanned registration…": "Membuka pendaftaran yang dipindai…",
  "Desk scan": "Pindai meja",
  "This page opens a participant's registration from the QR they show at the desk. Scan the QR with your camera — or open the /scan?code=… link it points to.":
    "Halaman ini membuka pendaftaran peserta dari QR yang mereka tunjukkan di meja. Pindai QR dengan kamera — atau buka tautan /scan?code=… yang ditunjuknya.",
  "Open Beytenzorg": "Buka Beytenzorg",
  "Scanned {code}": "Terpindai {code}",
  "Sign in with a desk or admin account and this registration opens straight away.":
    "Masuk dengan akun meja atau admin dan pendaftaran ini langsung terbuka.",
  "Sign in to open it": "Masuk untuk membukanya",
  "Opening scanned registration {code}…": "Membuka pendaftaran terpindai {code}…",
  "← Back to the app": "← Kembali ke aplikasi",

  // ---- deck and desk review ----
  "Join link:": "Tautan gabung:",
  "Copied ✓": "Tersalin ✓",
  "Copy link": "Salin tautan",
  "Hide join QR": "Sembunyikan QR gabung",
  "Show join QR": "Tampilkan QR gabung",
  "Open ↗": "Buka ↗",
  "Share this as an image — the name is printed with the code.":
    "Bagikan sebagai gambar — namanya tercetak bersama kodenya.",
  "Your desk QR": "QR meja-mu",
  "Show this at the desk — the desk scans it and your registration comes up for checking, with no queue searching.":
    "Tunjukkan ini di meja — meja memindainya dan pendaftaranmu langsung muncul untuk diperiksa, tanpa mencari di antrean.",
  "This registration was cancelled.": "Pendaftaran ini dibatalkan.",
  "🕒 I'm running late": "🕒 Aku terlambat",
  "Marking…": "Menandai…",
  "Only available on the event day. After you mark it, contact the admin/desk so a person can confirm it; checking in and paying still happen at the table.":
    "Hanya tersedia pada tanggal event. Setelah menandainya, hubungi admin/meja supaya ada orang yang mengonfirmasi; check-in dan pembayaran tetap dilakukan di meja.",
  "You're marked arriving late.": "Kamu ditandai datang terlambat.",
  "Contact the admin/desk now so a person can verify it — the mark is not automatic. The desk sees it in the check-in queue; when you arrive they mark you Verified and collect the entry fee.":
    "Hubungi admin/meja sekarang supaya ada orang yang memverifikasinya — tanda ini tidak otomatis. Meja melihatnya di antrean check-in; saat kamu tiba, kamu ditandai Terverifikasi dan biaya masuknya dibayar di meja.",
  "Could not mark you late": "Gagal menandaimu terlambat",
  "📍 I'm at the desk": "📍 Aku sudah di meja",
  "Only available from 2 hours before the event starts until 3 hours after. The desk sees your arrival without scanning your QR, but a person still verifies you and collects the entry fee at the table.":
    "Hanya tersedia mulai 2 jam sebelum event dimulai sampai 3 jam sesudahnya. Meja melihat kedatanganmu tanpa memindai QR, tetapi tetap ada orang yang memverifikasimu dan menerima biaya masuk di meja.",
  "Could not mark you at the desk": "Gagal menandaimu sudah di meja",
  "You're marked at the desk.": "Kamu ditandai sudah di meja.",
  "The desk has verified you.": "Meja sudah memverifikasimu.",
  "The desk sees you in the At desk filter. A person still verifies you at the table — this is not automatic, and the entry fee is collected there.":
    "Meja melihatmu di filter Di meja. Tetap ada orang yang memverifikasimu di meja — ini tidak otomatis, dan biaya masuknya dibayar di sana.",
  "Hide deck details": "Sembunyikan detail dek",
  "Optional — the desk can verify the player without a deck photo or bey parts.":
    "Opsional — meja tetap bisa memverifikasi pemain tanpa foto dek atau bagian bey.",
  "Deck details (optional)": "Detail dek (opsional)",
  "Optional — you do not need to fill this in. Your registration and desk QR work without it.":
    "Opsional — kamu tidak perlu mengisinya. Pendaftaran dan QR meja-mu tetap berfungsi tanpanya.",
  "Format:": "Format:",
  "{count}/{deck} beys declared": "{count}/{deck} bey dideklarasikan",
  "deck photo ✓": "foto dek ✓",
  "deck photo missing": "foto dek belum ada",
  "Declaring your deck is": "Mendeklarasikan dekmu",
  "optional": "opsional",
  "— if you want it on record, add your bey parts below and":
    "— jika ingin dicatat, tambahkan bagian bey-mu di bawah dan",
  "one photo of your whole deck": "satu foto seluruh dekmu",
  "(your single bey)": "(bey tunggalmu)",
  "(all {deck} beys laid out together)": "(semua {deck} bey ditata bersama)",
  "recorded by admin": "dicatat oleh admin",
  "Remove bey {n}": "Hapus bey {n}",
  "Your deck ({format})": "Dekmu ({format})",
  "📷 Replace deck photo": "📷 Ganti foto dek",
  "📷 Upload photo of your whole deck (all beys together)":
    "📷 Unggah foto seluruh dekmu (semua bey bersama)",
  "Bey {n}": "Bey {n}",
  " · CX Expand (takes an Over Blade)": " · CX Expand (memakai Over Blade)",
  " · CX": " · CX",
  " · no ratchet needed": " · tanpa ratchet",
  "Add {n} bey": "Tambah {n} bey",
  "Add {n} beys": "Tambah {n} bey",
  " & submit deck": " & kirim dek",
  "Declare your bey": "Deklarasikan bey-mu",
  "Declare all {deck} beys": "Deklarasikan semua {deck} bey",
  "Add the next bey": "Tambah bey berikutnya",
  "Deck parts full — add ONE photo of your whole deck if you want it on record.":
    "Bagian dek penuh — tambahkan SATU foto seluruh dekmu jika ingin dicatat.",
  "{count}/{deck} beys declared — fill the rest below, or leave them out: your deck is optional.":
    "{count}/{deck} bey dideklarasikan — lengkapi sisanya di bawah, atau lewati: dekmu opsional.",
  "{count}/{deck} beys declared — declare your last bey below, or leave them out.":
    "{count}/{deck} bey dideklarasikan — deklarasikan bey terakhirmu di bawah, atau lewati.",
  "{count}/{deck} beys declared — declare the other {n} beys below, or leave them out.":
    "{count}/{deck} bey dideklarasikan — deklarasikan {n} bey lainnya di bawah, atau lewati.",
  "Bey {n} is not ready to submit.": "Bey {n} belum siap dikirim.",
  "Bey {n} repeats {part} — a part may only be used once in a deck.":
    "Bey {n} mengulang {part} — satu bagian hanya boleh dipakai sekali dalam satu dek.",
  "Fill in at least one bey before submitting.": "Isi setidaknya satu bey sebelum mengirim.",
  "Submit failed": "Pengiriman gagal",
  "Deck photo failed": "Foto dek gagal",
  "Remove failed": "Penghapusan gagal",
  "Bey {n} is half filled in — pick every part for it, or clear the row.":
    "Bey {n} terisi sebagian — pilih semua bagiannya, atau kosongkan barisnya.",
  "Bey {n}: \"{part}\" is not in the blade list — pick one from the suggestions.":
    "Bey {n}: \"{part}\" tidak ada di daftar blade — pilih dari saran.",
  "Bey {n}: \"{part}\" is not in the bit list — pick one from the suggestions.":
    "Bey {n}: \"{part}\" tidak ada di daftar bit — pilih dari saran.",
  "Bey {n}: \"{part}\" is not in the chip list — pick one from the suggestions.":
    "Bey {n}: \"{part}\" tidak ada di daftar chip — pilih dari saran.",
  "Bey {n}: \"{part}\" is not in the assist blade list — pick one from the suggestions.":
    "Bey {n}: \"{part}\" tidak ada di daftar assist blade — pilih dari saran.",
  "Bey {n}: \"{part}\" is not in the over blade list — pick one from the suggestions.":
    "Bey {n}: \"{part}\" tidak ada di daftar over blade — pilih dari saran.",
  "Bey {n}: \"{part}\" is not in the ratchet list — pick one from the suggestions.":
    "Bey {n}: \"{part}\" tidak ada di daftar ratchet — pilih dari saran.",
  "Bey {n}: ClockMirage only takes a Simple Type Ratchet (3-85, 4-55, 7-55, 9-65, M-85), not {ratchet}.":
    "Bey {n}: ClockMirage hanya memakai Ratchet Simple Type (3-85, 4-55, 7-55, 9-65, M-85), bukan {ratchet}.",
  "Search…": "Cari…",
  "Blade / main blade": "Blade / main blade",
  "Search, e.g. DranSword or Blitz": "Cari, mis. DranSword atau Blitz",
  "Chip": "Chip",
  "Over blade": "Over blade",
  "Search (optional)": "Cari (opsional)",
  "Expand blades only": "Hanya blade Expand",
  "Assist blade": "Assist blade",
  "Ratchet (Simple Type only)": "Ratchet (hanya Simple Type)",
  "Ratchet": "Ratchet",
  "Bit": "Bit",
  "Close review": "Tutup tinjauan",
  "Failed to load queue": "Gagal memuat antrean",
  "Failed to load registration": "Gagal memuat pendaftaran",
  "Confirm failed": "Konfirmasi gagal",
  "Retake requested — participant was asked to re-upload the deck photo.":
    "Foto ulang diminta — peserta diminta mengunggah ulang foto dek.",
  "Retake failed": "Permintaan foto ulang gagal",
  "Add to bracket failed": "Gagal menambahkan ke bagan",
  "Refresh queue": "Muat ulang antrean",
  "Search username or registration code": "Cari nama pengguna atau kode bukti",
  "Search": "Cari",
  "Clear search": "Hapus pencarian",
  'No registration matches "{query}".':
    'Tidak ada pendaftaran yang cocok dengan "{query}".',
  "Showing Late": "Menampilkan yang terlambat",
  "Showing Late Self-Mark": "Menampilkan yang menandai diri terlambat",
  "Showing At desk": "Menampilkan yang di meja",
  "At desk": "Di meja",
  "Showing confirmed / in bracket": "Menampilkan yang terkonfirmasi / masuk bagan",
  "Showing unconfirmed / registered": "Menampilkan yang belum terkonfirmasi / terdaftar",
  "Arriving late": "Datang terlambat",
  "Late Self-Mark": "Terlambat (tandai sendiri)",
  "Confirmed / in bracket": "Terkonfirmasi / masuk bagan",
  "Unconfirmed / registered": "Belum terkonfirmasi / terdaftar",
  "Both buttons verify the player and add them to the linked bracket automatically — Sync players to bracket is only the catch-up. Verified means they are at the table and the fee is paid. Arriving late adds (OTW) and leaves the fee due: press Verified when they arrive and pay, which marks it paid and takes (OTW) off.":
    "Kedua tombol memverifikasi pemain dan menambahkannya ke bagan tertaut secara otomatis — Sinkronkan pemain ke bagan hanya untuk menyusul. Terverifikasi berarti pemain ada di meja dan biayanya lunas. Datang terlambat menambahkan (OTW) dan membiarkan biaya belum dibayar: tekan Terverifikasi saat mereka tiba dan membayar, yang menandai lunas dan menghapus (OTW).",
  "The player marked themselves late. They are not verified yet, so they are not paid and not in the Challonge bracket. Press Verified or Arriving late when they reach the desk — that press verifies them and adds them to the linked bracket automatically. Arriving late still leaves the fee due on arrival.":
    "Pemain menandai diri terlambat. Mereka belum terverifikasi, jadi belum lunas dan belum masuk bagan Challonge. Tekan Terverifikasi atau Datang terlambat saat mereka tiba di meja — tekanan itu memverifikasi mereka dan menambahkan mereka ke bagan tertaut secara otomatis. Datang terlambat tetap membuat biaya dibayar saat tiba.",
  "Verified as arriving late: in the Challonge bracket as (OTW), entry fee still due at the desk. Press Verified when they arrive and pay — that marks the fee paid and removes (OTW).":
    "Terverifikasi datang terlambat: sudah di bagan Challonge sebagai (OTW), biaya masuk masih harus dibayar di meja. Tekan Terverifikasi saat mereka tiba dan membayar — itu menandai biaya lunas dan menghapus (OTW).",
  "No late players marked by the desk.":
    "Tidak ada pemain yang ditandai terlambat oleh meja.",
  "No self-marked late players are waiting for verification.":
    "Tidak ada pemain yang menandai diri terlambat dan menunggu verifikasi.",
  "No players are waiting at the desk.":
    "Tidak ada pemain yang menunggu di meja.",
  "The player pressed I'm at the desk. That is an arrival signal, not a check-in: press Verified or Arriving late and collect the entry fee when they reach the table.":
    "Pemain menekan Aku sudah di meja. Itu tanda kedatangan, bukan check-in: tekan Terverifikasi atau Datang terlambat dan terima biaya masuk saat mereka sampai di meja.",
  "No one has been confirmed yet.": "Belum ada yang dikonfirmasi.",
  "No unconfirmed registrations.": "Tidak ada pendaftaran yang belum terkonfirmasi.",
  "No registrations yet.": "Belum ada pendaftaran.",
  "Participants": "Peserta",
  "Late": "Terlambat",
  "no photo · {count}/{deck}": "tanpa foto · {count}/{deck}",
  "Proof code:": "Kode bukti:",
  "Verified at desk": "Terverifikasi di meja",
  "Admin note: {note}": "Catatan admin: {note}",
  "Deck of {name}": "Dek milik {name}",
  "No bey parts declared yet.": "Belum ada bagian bey yang dideklarasikan.",
  "· by admin": "· oleh admin",
  "· by player": "· oleh pemain",
  "Retake note (optional)": "Catatan foto ulang (opsional)",
  "Request retake": "Minta foto ulang",
  "✓ Verified — at the table": "✓ Terverifikasi — di meja",
  "✓ They arrived — mark Verified": "✓ Mereka sudah tiba — tandai Terverifikasi",
  "Arriving late ✓": "Datang terlambat ✓",
  "Verified ✓": "Terverifikasi ✓",
  "— payment marked paid.": "— pembayaran ditandai lunas.",
  "— the fee is still due at the desk.": "— biaya masuk masih harus dibayar di meja.",
  " Not in the bracket yet.": " Belum masuk bagan.",
  " No bracket is linked to this event yet.": " Belum ada bagan yang tertaut ke event ini.",
  "＋ Add to Challonge bracket": "＋ Tambahkan ke bagan Challonge",
  "Only needed when the automatic add failed or the player was confirmed before a bracket was linked. Sync players to bracket catches up the whole event.":
    "Hanya perlu jika penambahan otomatis gagal atau pemain dikonfirmasi sebelum bagan tertaut. Sinkronkan pemain ke bagan menyusul seluruh event.",
  "Open the event's bracket ↗": "Buka bagan event ↗",
  "Build it in the club's Challonge community and set its URL on this event — the event-card sync then adds everyone verified.":
    "Bangun bagannya di komunitas Challonge klub dan pasang URL-nya di event ini — sinkronisasi kartu event lalu menambahkan semua yang terverifikasi.",
  "✓ In the Challonge bracket.": "✓ Sudah di bagan Challonge.",
  "Open the bracket ↗": "Buka bagan ↗",
  "Pick the bey's parts from the suggestions.": "Pilih bagian bey dari saran.",
  "Record failed": "Pencatatan gagal",
  "Record a bey's parts myself": "Catat bagian bey sendiri",
  "Record bey parts (this device)": "Catat bagian bey (perangkat ini)",
  "Capture failed": "Pengambilan foto gagal",
  "No deck photo yet": "Belum ada foto dek",
  "Capture the whole deck on this device, or ask the participant to upload one.":
    "Ambil foto seluruh dek di perangkat ini, atau minta peserta mengunggahnya.",
  "📷 Take / choose deck photo (this device)": "📷 Ambil / pilih foto dek (perangkat ini)",

  // ---- admin ----
  "Manage accounts": "Kelola akun",
  "All events": "Semua event",
  "Load all events": "Muat semua event",
  "Show completed ({n})": "Tampilkan event selesai ({n})",
  "Hide completed ({n})": "Sembunyikan event selesai ({n})",
  "{n} registered": "{n} terdaftar",
  "{n} accepted": "{n} diterima",
  "{n} in Challonge": "{n} di Challonge",
  "{n} late": "{n} terlambat",
  "Rating sync failed": "Sinkronisasi rating gagal",
  "Challonge sync failed": "Sinkronisasi Challonge gagal",
  "Syncing…": "Menyinkronkan…",
  "Sync players to bracket": "Sinkron pemain ke bagan",
  "Sync results → RP": "Sinkron hasil → RP",
  "Season: {name}": "Musim: {name}",
  "Challonge bracket ↗": "Bagan Challonge ↗",
  "Review registrations": "Tinjau pendaftaran",
  "Adds every verified player to the event's linked Challonge bracket. The bracket itself is built in the club's community on Challonge — an event with no link is refused until one is set.":
    "Menambahkan setiap pemain terverifikasi ke bagan Challonge event. Bagannya sendiri dibangun di komunitas klub di Challonge — event tanpa tautan akan ditolak sampai tautannya diisi.",
  "Reads the bracket's finished matches and applies any new ones to the season's Rank Points. Safe to press again.":
    "Membaca pertandingan selesai di bagan dan menerapkan yang baru ke Poin Peringkat musim. Aman untuk ditekan lagi.",
  "Accounts": "Akun",
  "Promote a participant here. They sign in again and see the admin tab. Disabling an account keeps its registrations and matches — it only stops the sign-in. If someone is locked out, issue them a temporary password.":
    "Promosikan peserta di sini. Mereka masuk lagi dan melihat tab admin. Menonaktifkan akun tetap menyimpan pendaftaran dan pertandingannya — hanya menghentikan proses masuk. Jika seseorang terkunci, terbitkan kata sandi sementara.",
  "Admins run the league; desk staff only handle registrations, check-in and bracket entry. A changed role takes effect the next time that person signs in. Disabling an account keeps its registrations and matches — it only stops the sign-in. If someone is locked out, issue them a temporary password.":
    "Admin menjalankan liga; staf meja hanya menangani pendaftaran, check-in, dan pemasukan ke bracket. Peran yang diubah berlaku saat orang itu masuk lagi. Menonaktifkan akun tetap menyimpan pendaftaran dan pertandingannya — hanya menghentikan proses masuk. Jika seseorang terkunci, terbitkan kata sandi sementara.",
  "Never played — no rated games and no registrations":
    "Belum pernah bermain — tidak ada game berperingkat dan tidak ada pendaftaran",
  "Filter accounts": "Filter akun",
  "Player": "Pemain",
  "Disabled": "Nonaktif",
  "Wants reset": "Minta reset",
  "Never played": "Belum pernah bermain",
  "No accounts match this filter.": "Tidak ada akun yang cocok dengan filter ini.",
  "admin": "admin",
  "participant": "peserta",
  "desk": "meja",
  "Desk": "Meja",
  "Role": "Peran",
  "disabled": "nonaktif",
  "wants reset": "minta reset",
  "{n} game": "{n} game",
  "{n} games": "{n} game",
  "{n} registration": "{n} pendaftaran",
  "{n} registrations": "{n} pendaftaran",
  "Working…": "Memproses…",
  "Rename": "Ubah nama",
  "Save name": "Simpan nama",
  "Cancel": "Batal",
  "3–20 · letters, numbers, spaces, . _ ' -": "3–20 · huruf, angka, spasi, . _ ' -",
  "Reset password": "Reset kata sandi",
  "Make participant": "Jadikan peserta",
  "Make admin": "Jadikan admin",
  "Enable": "Aktifkan",
  "Disable": "Nonaktifkan",
  "Temporary password for": "Kata sandi sementara untuk",
  "Shown once — pass it on; they change it after signing in.":
    "Hanya ditampilkan sekali — sampaikan; mereka menggantinya setelah masuk.",
  "Could not load users": "Gagal memuat pengguna",
  "Could not change the role": "Gagal mengubah peran",
  "Could not change the username": "Gagal mengubah nama pengguna",
  "Could not change the account": "Gagal mengubah akun",
  "Could not reset the password": "Gagal mereset kata sandi",
  "New season": "Musim baru",
  "Existing: {names}": "Ada: {names}",
  "none": "tidak ada",
  "Name e.g. 2026-1": "Nama, mis. 2026-1",
  "Start": "Mulai",
  "End": "Selesai",
  "End date must be after start date": "Tanggal selesai harus setelah tanggal mulai",
  "Failed to create season": "Gagal membuat musim",
  "Create season": "Buat musim",
  "Public board": "Papan publik",
  "Which season the leaderboard shows to everyone. Automatic follows the season whose dates cover today.":
    "Musim mana yang ditampilkan papan peringkat untuk semua orang. Otomatis mengikuti musim yang tanggalnya mencakup hari ini.",
  "Default season": "Musim bawaan",
  "Automatic — {name}": "Otomatis — {name}",
  "latest": "terbaru",
  "Save default": "Simpan bawaan",
  "Could not load the default season": "Gagal memuat musim bawaan",
  "Saved — the public board now shows {name}.": "Tersimpan — papan publik kini menampilkan {name}.",
  "Saved — create a season to give the public board something to show.":
    "Tersimpan — buat musim agar papan publik punya sesuatu untuk ditampilkan.",
  "Could not save the default season": "Gagal menyimpan musim bawaan",
  "New event": "Event baru",
  "Season…": "Musim…",
  "Event name": "Nama event",
  "Date & time": "Tanggal & waktu",
  "Location (optional)": "Lokasi (opsional)",
  "Price (IDR)": "Harga (IDR)",
  "Format": "Format",
  "1G — 1 bey (3 parts)": "1G — 1 bey (3 bagian)",
  "3G — 3 beys (9 parts)": "3G — 3 bey (9 bagian)",
  "4G — 4 beys (12 parts)": "4G — 4 bey (12 bagian)",
  "5G — 5 beys (15 parts)": "5G — 5 bey (15 bagian)",
  "Status": "Status",
  "draft": "draf",
  "open": "dibuka",
  "closed": "ditutup",
  "Format = how many beys each player must register (each bey = Blade + Ratchet + Bit). Events made here are always rated.":
    "Format = berapa bey yang harus didaftarkan tiap pemain (setiap bey = Blade + Ratchet + Bit). Event yang dibuat di sini selalu berperingkat.",
  "Challonge link (optional)": "Tautan Challonge (opsional)",
  "Create event": "Buat event",
  "Season, name and date are required": "Musim, nama, dan tanggal wajib diisi",
  "Format must be 1G or more (1G = 1 bey, 3G = 3 beys…)":
    "Format harus 1G atau lebih (1G = 1 bey, 3G = 3 bey…)",
  "Failed to create event": "Gagal membuat event",
  "No link yet? Leave it empty — create the event now, then add the URL after you build the bracket in the club's community.":
    "Belum ada tautan? Biarkan kosong — buat event sekarang, lalu tambahkan URL setelah kamu membuat bagan di komunitas klub.",
  "Edit event": "Edit event",
  "Close edit": "Tutup edit",
  "No Challonge bracket linked yet — edit this event to add the URL. Registration and desk verification work now; players enter the bracket once the link exists.":
    "Belum ada bagan Challonge yang tertaut — edit event ini untuk menambahkan URL. Pendaftaran dan verifikasi meja tetap berjalan; pemain masuk bagan setelah tautannya ada.",
  "Add a Challonge link to this event first — the app never creates a tournament.":
    "Tambahkan tautan Challonge ke event ini dulu — aplikasi tidak pernah membuat turnamen.",
  "Adds every verified player to the event's linked Challonge bracket. The bracket itself is built in the club's community on Challonge.":
    "Menambahkan setiap pemain terverifikasi ke bagan Challonge event. Bagannya sendiri dibuat di komunitas klub di Challonge.",
  "Name and date are required": "Nama dan tanggal wajib diisi",
  "Price must be 0 or more": "Harga harus 0 atau lebih",
  "Failed to save event": "Gagal menyimpan event",
  "Leaderboard (season)": "Papan peringkat (musim)",
  "The season is locked once this event's results have been synced to a leaderboard.":
    "Musim terkunci setelah hasil event ini disinkronkan ke papan peringkat.",
  "Leave the link empty until the bracket exists in the club's community. Players can register and be verified now; Sync players to bracket stays disabled until a link is set.":
    "Biarkan tautan kosong sampai bagan ada di komunitas klub. Pemain tetap bisa mendaftar dan diverifikasi; Sinkronkan pemain ke bagan nonaktif sampai tautan diisi.",
  "Save event": "Simpan event",
  "Build it in the club's Challonge community, then add its URL with Edit event on /admin — the event-card sync then adds everyone verified.":
    "Buat bagannya di komunitas Challonge klub, lalu tambahkan URL-nya lewat Edit event di /admin — sinkronisasi kartu event kemudian menambahkan semua orang yang sudah diverifikasi.",
  "Could not load the admin data.": "Gagal memuat data admin.",
  "Could not load the seasons.": "Gagal memuat musim.",
  "Update failed": "Pembaruan gagal",
  "← Admin tools": "← Alat admin",

  // ---- how to play ----
  "New player guide": "Panduan pemain baru",
  "Everything from your first account to your first Rank Points, in the order it happens on a tournament day.":
    "Semuanya, dari akun pertamamu sampai Poin Peringkat pertamamu, sesuai urutan hari turnamen.",
  "Sign up with an email and password. Pick a username — it is the name the bracket and the leaderboard will show for you.":
    "Daftar dengan email dan kata sandi. Pilih nama pengguna — itulah nama yang tampil untukmu di bagan dan papan peringkat.",
  "Join an event": "Ikuti event",
  "Open Events, or tap the join link or QR the organizer shares. The event's entry fee, if any, is paid at the desk — by QR or cash — when you check in. Your deck details are optional and can be filled in later.":
    "Buka Event, atau ketuk tautan gabung atau QR yang dibagikan penyelenggara. Biaya masuk event, jika ada, dibayar di meja — lewat QR atau tunai — saat check-in. Detail dek opsional dan bisa diisi nanti.",
  "Browse events": "Jelajahi event",
  "Check in at the desk": "Check-in di meja",
  "At the venue, open Registrations and show your desk QR. The desk scans it to verify you — or to mark you arriving late — and adds you to the event's Challonge bracket when it is linked. Your QR works without a deck.":
    "Di lokasi, buka Pendaftaran dan tunjukkan QR meja-mu. Meja memindainya untuk memverifikasimu — atau menandaimu datang terlambat — lalu memasukkanmu ke bagan Challonge event saat bagan sudah tertaut. QR-mu tetap berfungsi tanpa dek.",
  "Open my registrations": "Buka pendaftaranku",
  "Play your matches": "Mainkan pertandinganmu",
  "The event starts with a round-robin group stage, then a top cut for the qualifiers. Each game is first to 4 points. Results are recorded in the event's Challonge bracket as you play — the app syncs the finished bracket, so there is nothing to submit here.":
    "Event dimulai dengan babak grup round-robin, lalu top cut untuk yang lolos. Setiap game dimenangkan oleh yang pertama meraih 4 poin. Hasil dicatat di bagan Challonge event saat kalian bermain — aplikasi menyinkronkan bagan yang sudah selesai, jadi tidak ada yang perlu dikirim di sini.",
  "Get your Rank Points": "Dapatkan Poin Peringkatmu",
  "When the bracket is finished and an admin syncs it, every played match becomes Rank Points, except a scoreless no-show. Your RP appears after 5 rated matches, tagged Provisional. The board's Everyone view places you alongside the whole field, clearly marked; Ranked only is the official board, and you join it at 15.":
    "Saat bagan selesai dan admin menyinkronkannya, setiap pertandingan yang dimainkan menjadi Poin Peringkat, kecuali hasil tanpa skor karena tidak hadir. RP-mu muncul setelah 5 pertandingan berperingkat, bertanda Sementara. Tampilan Semua di papan menempatkanmu bersama seluruh peserta, dengan tanda jelas; Hanya berperingkat adalah papan resmi, dan kamu masuk di 15.",
  "Follow your season": "Ikuti musimmu",
  "Me shows your RP, win %, band and trend. Match history lists every game with its score and ±RP, newest first. Open any player on the board to see their card and history.":
    "Saya menampilkan RP, % menang, band, dan trenmu. Riwayat pertandingan mendaftar setiap game dengan skor dan ±RP, terbaru dulu. Buka pemain mana pun di papan untuk melihat kartu dan riwayatnya.",
  "Open my profile": "Buka profilku",
  "How Rank Points are scored": "Cara Poin Peringkat dihitung",
  "Everyone begins a season at {rp} RP. Every rated match compares you with your opponent and moves both ratings by the same amount, in opposite directions — one player’s gain is the other’s loss.":
    "Semua orang memulai musim di {rp} RP. Setiap pertandingan berperingkat membandingkanmu dengan lawan dan menggeser kedua rating dengan jumlah yang sama, ke arah berlawanan — keuntungan satu pemain adalah kerugian pemain lain.",
  "Who you beat": "Siapa yang kamu kalahkan",
  "A player 200 points above you is roughly a 76% favourite. Beating them earns more than beating someone below you; losing to them costs less.":
    "Pemain 200 poin di atasmu kira-kira difavoritkan 76%. Mengalahkan mereka memberi lebih banyak daripada mengalahkan orang di bawahmu; kalah dari mereka lebih murah.",
  "By the score difference": "Berdasarkan selisih skor",
  "It is the difference between the two scores that matters, not the score itself. Matches are first to 4, so the loser never scores more than 3; a multi-point finish can take the winner to 5 or 6 — so 6–3, 5–2 and 4–1 are all a three-point win.":
    "Yang penting adalah selisih kedua skor, bukan skornya sendiri. Pertandingan dimenangkan oleh yang pertama meraih 4, jadi yang kalah tidak pernah mencetak lebih dari 3; finis dengan tambahan beberapa poin bisa membawa pemenang ke 5 atau 6 — jadi 6–3, 5–2, dan 4–1 semuanya kemenangan tiga poin.",
  "1 point": "1 poin",
  "2 points": "2 poin",
  "3 points": "3 poin",
  "4+ points": "4+ poin",
  "What counts": "Apa yang dihitung",
  "Both players move together, so a match is zero-sum. A scoreless 0–0 is a no-show and is not rated. A match against someone without an account still counts, with them treated as a 1200-rated guest. RP can never fall below 1000 — a bad run is capped at the floor — and there is no ceiling.":
    "Kedua pemain bergerak bersama, jadi pertandingan bersifat zero-sum. Skor 0–0 tanpa poin berarti tidak hadir dan tidak diberi peringkat. Pertandingan melawan orang tanpa akun tetap dihitung, dengan mereka dianggap tamu berating 1200. RP tidak pernah turun di bawah 1000 — rentetan buruk dibatasi di lantai — dan tidak ada batas atas.",
  "Graded in reverse": "Dinilai terbalik",
  "When an event is synced, its matches are scored backwards: the last game played is graded first, then the one before it, all the way back to the first game of the event — by the time the bracket recorded each result. (The top cut is graded before the group stage for the same reason.) An early opponent is therefore measured against the rating they had after all their later games — the rating they finished the event with. Beat someone in the group stage who then went on a deep run, and that win is scored against the stronger player they became.":
    "Saat event disinkronkan, pertandingannya dinilai mundur: game terakhir yang dimainkan dinilai lebih dulu, lalu sebelumnya, sampai ke game pertama event — menurut waktu bagan mencatat tiap hasil. (Top cut dinilai sebelum babak grup dengan alasan yang sama.) Jadi lawan di awal diukur dengan rating mereka setelah semua game berikutnya — rating saat mereka menyelesaikan event. Kalahkan seseorang di babak grup yang kemudian melaju jauh, dan kemenangan itu dinilai terhadap pemain yang lebih kuat seperti mereka nanti.",
  "A worked example": "Contoh perhitungan",
  "Two players at 1200. A 4–0 win moves the winner to 1212 and the loser to 1188. A 4–3 win moves them to 1207.5 and 1192.5, shown as 1208 / 1193 — the history’s ±RP reads +8 / −7 because each displayed rating is rounded on its own. The same rule reads a 6–3 as three points — the same margin as 4–1, and the same RP swing.":
    "Dua pemain di 1200. Kemenangan 4–0 membawa pemenang ke 1212 dan yang kalah ke 1188. Kemenangan 4–3 membawa mereka ke 1207,5 dan 1192,5, ditampilkan sebagai 1208 / 1193 — ±RP di riwayat terbaca +8 / −7 karena setiap rating yang ditampilkan dibulatkan sendiri. Aturan yang sama membaca 6–3 sebagai tiga poin — selisih yang sama dengan 4–1, dan ayunan RP yang sama.",
  "The engine uses a constant K of 24, so a first game is scored exactly like a fiftieth. Your first 5 rated matches reveal your RP and place you in the board’s Everyone view, marked Provisional; your first 15 put you on the official Ranked only board.":
    "Mesin memakai konstanta K sebesar 24, jadi game pertama dinilai persis seperti game kelima puluh. 5 pertandingan berperingkat pertamamu menampilkan RP dan menempatkanmu di tampilan Semua papan, bertanda Sementara; 15 pertamamu menempatkanmu di papan resmi Hanya berperingkat.",
  "Quick answers": "Jawaban singkat",
  "Why is my RP still hidden?": "Mengapa RP-ku masih tersembunyi?",
  "Rank Points appear after 5 rated matches. Until then your profile shows how many games are left. RP also only moves once a finished bracket has been synced by an admin.":
    "Poin Peringkat muncul setelah 5 pertandingan berperingkat. Sampai saat itu, profilmu menunjukkan berapa game lagi. RP juga hanya bergerak setelah bagan yang selesai disinkronkan admin.",
  "Why does my card say Provisional?": "Mengapa kartuku bertanda Sementara?",
  "After 5 rated matches your RP is shown, but you are not officially ranked yet. A short run is still too noisy to compare with a full season, so the board marks you Provisional in its Everyone view — you can still see where you place against the field. Ranked only is the official board: at 15 rated matches the tag clears and you appear there too.":
    "Setelah 5 pertandingan berperingkat, RP-mu ditampilkan tetapi kamu belum resmi berperingkat. Rentetan pendek masih terlalu berisik untuk dibandingkan dengan musim penuh, jadi papan menandaimu Sementara di tampilan Semua — kamu tetap bisa melihat posisimu melawan seluruh peserta. Hanya berperingkat adalah papan resmi: di 15 pertandingan berperingkat tanda itu hilang dan kamu muncul di sana juga.",
  "Why is a 0–0 match missing?": "Mengapa pertandingan 0–0 tidak ada?",
  "A scoreless result is treated as a no-show — someone left early or never came — so it is left out of Rank Points. A played match against someone who later left still counts.":
    "Hasil tanpa skor dianggap tidak hadir — seseorang pulang lebih awal atau tidak pernah datang — jadi tidak dimasukkan ke Poin Peringkat. Pertandingan yang dimainkan melawan orang yang kemudian pergi tetap dihitung.",
  "Do I have to fill in my deck?": "Apakah aku harus mengisi dek?",
  "No. The deck list and photo are optional. Your registration and desk QR work without them, and you can add or change a deck until the desk verifies you at the event.":
    "Tidak. Daftar dek dan foto bersifat opsional. Pendaftaran dan QR meja-mu tetap berfungsi tanpanya, dan kamu bisa menambah atau mengubah dek sampai meja memverifikasimu di event.",
  "How does the score affect my RP?": "Bagaimana skor memengaruhi RP-ku?",
  "A win is worth more when your opponent is rated above you, and a decisive 4–0 moves a little more than a close 4–3. Both players’ ratings move by the same amount in opposite directions.":
    "Kemenangan bernilai lebih saat rating lawan di atasmu, dan 4–0 yang meyakinkan bergerak sedikit lebih banyak daripada 4–3 yang ketat. Rating kedua pemain bergerak dengan jumlah sama ke arah berlawanan.",
  "In what order are matches scored?": "Dalam urutan apa pertandingan dinilai?",
  "Backwards. A sync grades the last game played first and works back to the first, by the time the bracket recorded each result — so an early game is measured against the rating your opponent finished the event with.":
    "Mundur. Sinkronisasi menilai game terakhir lebih dulu lalu mundur ke yang pertama, menurut waktu bagan mencatat tiap hasil — jadi game awal diukur dengan rating lawan saat menyelesaikan event.",
  "How do I get into the bracket?": "Bagaimana aku masuk ke bagan?",
  "Register on the Events page, then check in at the desk on tournament day. Verifying you at the desk adds you to the event's Challonge bracket — or, if no bracket is linked yet, the event's sync adds you once one is.":
    "Daftar di halaman Event, lalu check-in di meja pada hari turnamen. Verifikasi di meja memasukkanmu ke bagan Challonge event — atau, jika bagan belum tertaut, sinkronisasi event memasukkanmu setelah bagan ditautkan.",
  "I forgot my password.": "Aku lupa kata sandiku.",
  "Use Forgot password on the sign-in page. An admin will issue you a one-time temporary password, which you can replace from Account after signing in.":
    "Gunakan Lupa kata sandi di halaman masuk. Admin akan memberimu kata sandi sementara sekali pakai, yang bisa kamu ganti dari Akun setelah masuk.",
  "Can my RP drop to zero?": "Apakah RP-ku bisa turun ke nol?",
  "No. RP has a floor of 1000, so no losing run can take you below it. There is no ceiling — the season reset is what keeps the numbers in check, not a cap.":
    "Tidak. RP punya lantai 1000, jadi rentetan kalah tidak bisa membawamu di bawahnya. Tidak ada batas atas — reset musim yang menjaga angkanya, bukan batas.",
  "What are the bands?": "Apa itu band?",
  "Ranked players are grouped into Top 20%, Top 60% and Participant by Rank Points. The board always shows where you stand this season.":
    "Pemain berperingkat dikelompokkan ke 20% Teratas, 60% Teratas, dan Peserta berdasarkan Poin Peringkat. Papan selalu menunjukkan posisimu musim ini.",
  "Ready for your first match?": "Siap untuk pertandingan pertamamu?",
  "Make an account, join an event, and bring your QR to the desk.":
    "Buat akun, ikuti event, dan bawa QR-mu ke meja.",
  "See the leaderboard": "Lihat papan peringkat",
  // ---- R15/D108 family ----
  "Family": "Keluarga",
  "Waiting for review": "Menunggu peninjauan",
  "Active": "Aktif",
  "Update waiting for review": "Pembaruan menunggu peninjauan",
  "Needs changes": "Perlu perubahan",
  "Leader": "Pemimpin",
  "Pending": "Menunggu",
  "Could not load your family.": "Gagal memuat keluargamu.",
  "That family action failed.": "Tindakan keluarga itu gagal.",
  "Family created. Invite the accounts you want in it.": "Keluarga dibuat. Undang akun yang kamu inginkan.",
  "Family submitted for admin review.": "Keluarga dikirim untuk peninjauan admin.",
  "Family update submitted for admin review.": "Pembaruan keluarga dikirim untuk peninjauan admin.",
  "Cancel this family? Every member will be free to join another family.": "Batalkan keluarga ini? Setiap anggota bebas bergabung dengan keluarga lain.",
  "A family lets one manager register and manage existing accounts — children, a spouse, or anyone in the household — without signing in and out of each account. Every member keeps their own username, Rank Points, match history and leaderboard row.": "Keluarga memungkinkan satu manajer mendaftarkan dan mengelola akun yang sudah ada — anak, pasangan, atau siapa pun di rumah — tanpa masuk dan keluar dari tiap akun. Setiap anggota tetap memiliki nama pengguna, Poin Peringkat, riwayat pertandingan, dan baris papan peringkatnya sendiri.",
  "The family manager can only register members for events, cancel a registration the desk has not verified, and mark members arriving late or at the desk. They cannot sign in as a member, change a password or profile, or alter match results. Rank Points and rank are calculated from matches; no family setting edits them.": "Manajer keluarga hanya dapat mendaftarkan anggota ke event, membatalkan pendaftaran yang belum diverifikasi meja, dan menandai anggota datang terlambat atau di meja. Mereka tidak dapat masuk sebagai anggota, mengubah kata sandi atau profil, atau mengubah hasil pertandingan. Poin Peringkat dan peringkat dihitung dari pertandingan; tidak ada pengaturan keluarga yang mengubahnya.",
  "Create family": "Buat keluarga",
  "Leader: @{leader}": "Pemimpin: @{leader}",
  "{n} active": "{n} aktif",
  "{n} pending": "{n} menunggu",
  "Admin note:": "Catatan admin:",
  "Waiting for an admin to review the family. Inviting and submitting are closed until they decide.": "Menunggu admin meninjau keluarga. Undangan dan pengiriman ditutup sampai admin memutuskan.",
  "The admin sent this family back. Invite or remove members as needed, then submit it again.": "Admin mengembalikan keluarga ini. Undang atau hapus anggota sesuai kebutuhan, lalu kirim lagi.",
  "Generate invite link": "Buat tautan undangan",
  "Add member": "Tambah anggota",
  "A link is live until {time}. Generating another replaces it.": "Tautan berlaku sampai {time}. Membuat tautan baru akan menggantikannya.",
  "Share this link with the account you want to add. It works once and expires {time}.": "Bagikan tautan ini ke akun yang ingin ditambahkan. Tautan hanya berfungsi sekali dan kedaluwarsa {time}.",
  "The raw link is shown only now.": "Tautan mentah hanya ditampilkan sekarang.",
  "Submit family for review": "Kirim keluarga untuk ditinjau",
  "Cancel family": "Batalkan keluarga",
  "Submit family update": "Kirim pembaruan keluarga",
  "Accepted additions appear here as pending until you submit the family update.": "Anggota yang baru menerima undangan tampil di sini sebagai menunggu sampai kamu mengirim pembaruan keluarga.",
  "Could not load the family.": "Gagal memuat keluarga.",
  "Register family…": "Daftarkan keluarga…",
  "Register family": "Daftarkan keluarga",
  "Choose who to register for this event. Already-registered accounts are disabled.": "Pilih siapa yang didaftarkan untuk event ini. Akun yang sudah terdaftar dinonaktifkan.",
  "No active family members yet.": "Belum ada anggota keluarga yang aktif.",
  "Already registered": "Sudah terdaftar",
  "Select all unregistered": "Pilih semua yang belum terdaftar",
  "Registering…": "Mendaftarkan…",
  "Register selected": "Daftarkan yang dipilih",
  "Done": "Selesai",
  "registration failed": "pendaftaran gagal",
  "Could not load the family registrations.": "Gagal memuat pendaftaran keluarga.",
  "Your active family members and their registrations.": "Anggota keluargamu yang aktif dan pendaftaran mereka.",
  "Close actions": "Tutup tindakan",
  "Family actions": "Tindakan keluarga",
  "No live registrations.": "Tidak ada pendaftaran aktif.",
  "Show QR for": "Tampilkan QR untuk",
  "Member": "Anggota",
  "Show this at the desk.": "Tunjukkan ini di meja.",
  "Choose one or more members, then pick an action. Each result is reported separately.": "Pilih satu atau beberapa anggota, lalu pilih tindakan. Setiap hasil dilaporkan terpisah.",
  "late": "terlambat",
  "at desk": "di meja",
  "cancel": "batalkan",
  "I'm running late": "Aku datang terlambat",
  "I'm at the desk": "Aku di meja",
  "Cancel registration": "Batalkan pendaftaran",
  "The late window is not open for this registration.": "Jendela penanda terlambat tidak terbuka untuk pendaftaran ini.",
  "The at-desk window is not open for this registration.": "Jendela penanda di meja tidak terbuka untuk pendaftaran ini.",
  "Only an unconfirmed registration can be cancelled.": "Hanya pendaftaran yang belum dikonfirmasi yang dapat dibatalkan.",
  "marked arriving late": "ditandai datang terlambat",
  "marked at the desk": "ditandai di meja",
  "registration cancelled": "pendaftaran dibatalkan",
  "action failed": "tindakan gagal",
  "Could not load family requests.": "Gagal memuat permintaan keluarga.",
  "The family review action failed.": "Tindakan peninjauan keluarga gagal.",
  "Family requests ({n})": "Permintaan keluarga ({n})",
  "Update": "Pembaruan",
  "New family": "Keluarga baru",
  "Submitted {time}": "Dikirim {time}",
  "Adds after approval": "Tambahan setelah persetujuan",
  "Members": "Anggota",
  "Note for the leader": "Catatan untuk pemimpin",
  "Required when rejecting": "Wajib saat menolak",
  "Approve family": "Setujui keluarga",
  "Reject family": "Tolak keluarga",
  "This family invite doesn't work": "Undangan keluarga ini tidak berfungsi",
  "Could not join this family.": "Gagal bergabung dengan keluarga ini.",
  "That username is already taken. Try another.":
    "Nama pengguna itu sudah dipakai. Coba yang lain.",
  "Only the family manager can change this family.":
    "Hanya manajer keluarga yang dapat mengubah keluarga ini.",
  "Confirm at least one other member before submitting the family.":
    "Konfirmasi setidaknya satu anggota lain sebelum mengirim keluarga.",
  "This invite has expired. Ask the family manager for a new link.":
    "Undangan ini sudah kedaluwarsa. Minta tautan baru kepada manajer keluarga.",
  "This invite has already been used. Ask the family manager for a new link.":
    "Undangan ini sudah pernah digunakan. Minta tautan baru kepada manajer keluarga.",
  "An invite link works once and expires after 24 hours. Ask the family manager for a new link.": "Tautan undangan hanya berfungsi sekali dan kedaluwarsa setelah 24 jam. Minta tautan baru kepada manajer keluarga.",
  "Go to account settings": "Buka pengaturan akun",
  "Opening the family invite…": "Membuka undangan keluarga…",
  "You're in {family}.": "Kamu sudah masuk ke {family}.",
  "{leader} still needs to submit the family update for admin review. You can be added to events after that review is approved.": "{leader} masih perlu mengirim pembaruan keluarga untuk ditinjau admin. Kamu bisa didaftarkan ke event setelah peninjauan itu disetujui.",
  "{leader} still needs to submit the family for admin review. You can be added to events after that review is approved.": "{leader} masih perlu mengirim keluarga untuk ditinjau admin. Kamu bisa didaftarkan ke event setelah peninjauan itu disetujui.",
  "Family invitation": "Undangan keluarga",
  "Led by @{leader}. This link works once and expires {time}.": "Dipimpin oleh @{leader}. Tautan ini hanya berfungsi sekali dan kedaluwarsa {time}.",
  "Sign in, or create an account, and you'll come right back to this invitation.": "Masuk, atau buat akun, dan kamu akan kembali ke undangan ini.",
  "Sign in to accept": "Masuk untuk menerima",
  "Checking your account…": "Memeriksa akunmu…",
  "You are signed in as @{account}. Accepting will add @{account} to {family}.": "Kamu masuk sebagai @{account}. Menerima akan menambahkan @{account} ke {family}.",
  "The family manager can only register you for events, cancel a registration the desk has not verified, and mark you arriving late or at the desk. They cannot sign in as you, change your password or profile, or alter your match results. Rank Points and rank are calculated from your matches; no family setting edits them.": "Manajer keluarga hanya dapat mendaftarkanmu ke event, membatalkan pendaftaran yang belum diverifikasi meja, dan menandaimu datang terlambat atau di meja. Mereka tidak dapat masuk sebagai kamu, mengubah kata sandi atau profilmu, atau mengubah hasil pertandinganmu. Poin Peringkat dan peringkat dihitung dari pertandinganmu; tidak ada pengaturan keluarga yang mengubahnya.",
  "Accepting…": "Menerima…",
  "Accept invitation": "Terima undangan",
  "Sign out and use another account": "Keluar dan gunakan akun lain",
  "We couldn't find this family invite. Check that the whole link was copied.": "Kami tidak menemukan undangan keluarga ini. Periksa apakah seluruh tautan sudah disalin.",
  "This invite was replaced by a newer link. Use the newest one from the family manager.": "Undangan ini diganti dengan tautan yang lebih baru. Gunakan tautan terbaru dari manajer keluarga.",
  "This invite is no longer usable. Ask the family manager for a new link.": "Undangan ini tidak dapat digunakan lagi. Minta tautan baru kepada manajer keluarga.",
  "This family is not accepting members right now — it may already be waiting for admin review.": "Keluarga ini sedang tidak menerima anggota — mungkin sudah menunggu peninjauan admin.",
  "This invite is not available.": "Undangan ini tidak tersedia.",
  // R15.8 — leaving and removing
  "Leave family": "Keluar dari keluarga",
  "Remove": "Hapus",
  "Leave and disband {family}? Every member will be freed and any pending review withdrawn.": "Keluar dan bubarkan {family}? Setiap anggota akan dibebaskan dan peninjauan yang sedang berjalan dibatalkan.",
  "Leave {family}? The manager will no longer be able to register for you or mark you late or at the desk. Your registrations, Rank Points and history stay yours.": "Keluar dari {family}? Manajer tidak lagi dapat mendaftarkanmu atau menandaimu terlambat atau di meja. Pendaftaran, Poin Peringkat, dan riwayatmu tetap milikmu.",
  "Remove @{member} from {family}? They will lose family manager coverage. Their registrations, Rank Points and history stay theirs.": "Hapus @{member} dari {family}? Mereka akan kehilangan cakupan manajer keluarga. Pendaftaran, Poin Peringkat, dan riwayat mereka tetap milik mereka.",
  "You left the family.": "Kamu sudah keluar dari keluarga.",
  "You left the family. It was disbanded and every member is free to join another family.": "Kamu keluar dari keluarga. Keluarga dibubarkan dan setiap anggota bebas bergabung dengan keluarga lain.",
  "Member removed. Their manager coverage ended immediately.": "Anggota dihapus. Cakupan manajer atas mereka langsung berakhir.",
};
