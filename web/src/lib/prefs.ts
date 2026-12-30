// Theme (system / light / dark), skin (sky / minimal / grafite), density (comfortable / compact) and locale preferences.
export type Theme = "system" | "light" | "dark";
export type Skin = "sky" | "minimal" | "grafite";
export type Density = "comfortable" | "compact";
export const skins: Skin[] = ["sky", "minimal", "grafite"];
export const densities: Density[] = ["comfortable", "compact"];

const read = (k: string) => { try { return localStorage.getItem(k); } catch { return null; } };
const write = (k: string, v: string) => {
  try { localStorage.setItem(k, v); } catch {}
  // Mirror into a cookie so the server can render the saved preference on the first paint (no flash, no JavaScript needed).
  try { document.cookie = k + "=" + encodeURIComponent(v) + "; Path=/; SameSite=Lax; Max-Age=31536000"; } catch {}
};

export function getTheme(): Theme {
  const t = read("adminity.theme");
  return t === "light" || t === "dark" ? t : "system";
}
export function applyTheme(t: Theme) {
  write("adminity.theme", t);
  const dark = t === "dark" || (t === "system" && typeof matchMedia === "function" && matchMedia("(prefers-color-scheme: dark)").matches);
  document.documentElement.classList.toggle("dark", dark);
  document.documentElement.dataset.theme = t;
}
export function getSkin(): Skin {
  const s = read("adminity.skin");
  return s === "minimal" || s === "grafite" ? s : "sky";
}
export function applySkin(s: Skin) {
  write("adminity.skin", s);
  document.documentElement.dataset.skin = s;
}
export function getDensity(): Density {
  const d = read("adminity.density");
  return d === "compact" ? "compact" : "comfortable";
}
export function applyDensity(d: Density) {
  write("adminity.density", d);
  document.documentElement.dataset.density = d;
}
export function watchSystemTheme(cb: () => void) {
  if (typeof matchMedia !== "function") return () => {};
  const mq = matchMedia("(prefers-color-scheme: dark)");
  mq.addEventListener("change", cb);
  return () => mq.removeEventListener("change", cb);
}
