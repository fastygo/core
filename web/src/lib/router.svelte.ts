// Tiny history router rooted at the panel path.
import { base } from "./api";

export const router = $state({ path: strip(location.pathname), search: location.search });

function strip(p: string) {
  const rest = p.startsWith(base) ? p.slice(base.length) : p;
  return rest === "" ? "/" : rest;
}

export function navigate(to: string, replace = false) {
  const url = base + (to.startsWith("/") ? to : "/" + to);
  if (replace) history.replaceState({}, "", url);
  else history.pushState({}, "", url);
  router.path = strip(location.pathname);
  router.search = location.search;
  window.scrollTo(0, 0);
}

window.addEventListener("popstate", () => {
  router.path = strip(location.pathname);
  router.search = location.search;
});

export function href(to: string) {
  return base + to;
}

/** Intercepts clicks on internal links so navigation stays client-side. */
export function link(node: HTMLElement) {
  const onClick = (e: MouseEvent) => {
    const a = (e.target as HTMLElement).closest("a");
    if (!a || e.defaultPrevented || e.metaKey || e.ctrlKey || e.shiftKey || a.target === "_blank" || a.hasAttribute("download")) return;
    const url = new URL(a.href, location.href);
    if (url.origin !== location.origin || !url.pathname.startsWith(base)) return;
    e.preventDefault();
    navigate(strip(url.pathname) + url.search);
  };
  node.addEventListener("click", onClick);
  return { destroy: () => node.removeEventListener("click", onClick) };
}
