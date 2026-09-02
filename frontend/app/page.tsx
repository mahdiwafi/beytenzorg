"use client";

import { FormEvent, useEffect, useState } from "react";
import { login, me, register, User } from "@/lib/api";

type Mode = "register" | "login";

export default function Home() {
  const [mode, setMode] = useState<Mode>("register");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [username, setUsername] = useState("");
  const [token, setToken] = useState<string | null>(null);
  const [account, setAccount] = useState<User | null>(null);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  useEffect(() => {
    const t = localStorage.getItem("beytenzorg_token");
    if (t) {
      setToken(t);
      me(t)
        .then(setAccount)
        .catch(() => localStorage.removeItem("beytenzorg_token"));
    }
  }, []);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setError("");
    setNotice("");
    try {
      const res =
        mode === "register"
          ? await register(email, password, username)
          : await login(email, password);
      localStorage.setItem("beytenzorg_token", res.token);
      setToken(res.token);
      setAccount(res.user);
      setNotice(mode === "register" ? "Account created ✓" : "Signed in ✓");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Request failed");
    }
  }

  function logout() {
    localStorage.removeItem("beytenzorg_token");
    setToken(null);
    setAccount(null);
  }

  if (account) {
    return (
      <main style={styles.card}>
        <h1 style={styles.h1}>Beytenzorg</h1>
        <p style={styles.muted}>Signed in as</p>
        <p style={styles.big}>{account.username}</p>
        <p style={styles.muted}>
          {account.email} · role: <strong>{account.role}</strong>
          {account.role === "admin" && " (first account = admin)"}
        </p>
        <p style={styles.notice}>{notice}</p>
        <button style={styles.button} onClick={logout}>
          Log out
        </button>
      </main>
    );
  }

  return (
    <main style={styles.card}>
      <h1 style={styles.h1}>Beytenzorg</h1>
      <p style={styles.muted}>
        Registration &amp; check-in for the community. (Backend reachable via{" "}
        <code>/api</code> proxy.)
      </p>

      <div style={styles.tabs}>
        <button
          style={mode === "register" ? styles.tabActive : styles.tab}
          onClick={() => setMode("register")}
        >
          Register
        </button>
        <button
          style={mode === "login" ? styles.tabActive : styles.tab}
          onClick={() => setMode("login")}
        >
          Log in
        </button>
      </div>

      <form onSubmit={submit} style={styles.form}>
        {mode === "register" && (
          <input
            style={styles.input}
            placeholder="Username"
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            required
          />
        )}
        <input
          style={styles.input}
          type="email"
          placeholder="Email"
          value={email}
          onChange={(e) => setEmail(e.target.value)}
          required
        />
        <input
          style={styles.input}
          type="password"
          placeholder="Password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          required
        />
        {error && <p style={styles.error}>{error}</p>}
        <button style={styles.button} type="submit">
          {mode === "register" ? "Create account" : "Sign in"}
        </button>
      </form>

      <p style={styles.muted}>
        Tip: the very first account automatically becomes an admin.
      </p>
    </main>
  );
}

const styles: Record<string, React.CSSProperties> = {
  card: {
    maxWidth: 420,
    margin: "8vh auto",
    padding: 28,
    border: "1px solid #e5e7eb",
    borderRadius: 12,
    fontFamily: "system-ui, sans-serif",
  },
  h1: { margin: 0 },
  muted: { color: "#6b7280", fontSize: 14 },
  big: { fontSize: 22, fontWeight: 700, margin: "4px 0" },
  tabs: { display: "flex", gap: 8, margin: "16px 0" },
  tab: {
    flex: 1, padding: 8, border: "1px solid #d1d5db", borderRadius: 8,
    background: "#fff", cursor: "pointer",
  },
  tabActive: {
    flex: 1, padding: 8, border: "1px solid #111827", borderRadius: 8,
    background: "#111827", color: "#fff", cursor: "pointer",
  },
  form: { display: "flex", flexDirection: "column", gap: 10 },
  input: {
    padding: 10, border: "1px solid #d1d5db", borderRadius: 8, fontSize: 14,
  },
  button: {
    padding: 10, borderRadius: 8, border: 0, background: "#2563eb",
    color: "#fff", fontSize: 14, cursor: "pointer",
  },
  error: { color: "#dc2626", fontSize: 13, margin: 0 },
  notice: { color: "#16a34a", fontSize: 13 },
};
