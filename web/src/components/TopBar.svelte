<script lang="ts">
  import Icon from "../lib/Icon.svelte";
  import { app, t, loadMe } from "../lib/state.svelte";
  import { api } from "../lib/api";
  import { navigate } from "../lib/router.svelte";
  import { applyTheme, getTheme, type Theme } from "../lib/prefs";

  type Notif = { id: number; title: string; body?: string; url?: string; read: boolean; createdAt: string };
  let { onmenu, onsearch, menuOpen = false }: { onmenu: () => void; onsearch: () => void; menuOpen?: boolean } = $props();
  let open = $state(false);
  let notifOpen = $state(false);
  let notifs = $state<Notif[]>([]);
  let unread = $state<number | string>(0);
  const hasUnread = $derived(unread === "99+" || Number(unread) > 0);
  const notifLabel = $derived.by(() => {
    if (!hasUnread) return t("notifications");
    if (typeof unread !== "number" || !Number.isFinite(unread)) return t("notifications") + ", " + t("moreThan99Unread");
    return t("notifications") + ", " + unread + " " + t("unread");
  });
  let theme = $state<Theme>(getTheme());

  async function loadNotifs() {
    try {
      const out = await api("/notifications");
      notifs = out.notifications ?? [];
      unread = out.unread ?? 0;
    } catch {}
  }
  $effect(() => { void app.tenantSeq; if (app.me) loadNotifs(); });

  async function markAllRead() {
    await api("/notifications/read-all", { method: "POST" }).catch(() => {});
    await loadNotifs();
  }
  async function openNotif(n: Notif) {
    if (!n.read) await api("/notifications/" + n.id + "/read", { method: "POST" }).catch(() => {});
    notifOpen = false;
    await loadNotifs();
    if (n.url) navigate(n.url);
  }

  function cycle() {
    theme = theme === "system" ? "light" : theme === "light" ? "dark" : "system";
    applyTheme(theme);
  }
  async function logout() {
    await api("/auth/logout", { method: "POST" }).catch(() => {});
    await loadMe();
    app.me = null;
    navigate("/login");
  }
  const themeIcon = $derived(theme === "dark" ? "moon" : theme === "light" ? "sun" : "monitor");
</script>

<svelte:window onclick={(e) => {
  const el = e.target as HTMLElement;
  if (open && !el.closest(".account-menu")) open = false;
  if (notifOpen && !el.closest(".notif-menu")) notifOpen = false;
}} />

<header class="topbar">
  <button class="icon ghost only-mobile" aria-label={t("menu")} aria-expanded={menuOpen} aria-controls="nav-sheet" onclick={onmenu}><Icon name="list" /></button>
  <button class="ghost" onclick={onsearch} aria-label={t("search")}>
    <Icon name="search" /><span class="only-desktop muted">{t("searchAll")}</span>
  </button>
  <div class="spacer"></div>
  <div class="menu notif-menu">
    <button class="icon ghost notif-button" aria-label={notifLabel} aria-haspopup="menu" aria-expanded={notifOpen} onclick={() => { notifOpen = !notifOpen; if (notifOpen) loadNotifs(); }}>
      <Icon name="bell" />{#if hasUnread}<span class="badge notif-badge" aria-hidden="true">{unread === "99+" || Number(unread) > 99 ? "99+" : unread}</span>{/if}
    </button>
    {#if notifOpen}
      <div class="menu-list" role="menu" style="min-width: 280px; max-height: 360px; overflow: auto">
        <div class="row" style="padding: 4px 8px">
          <strong>{t("notifications")}</strong>
          <div class="spacer"></div>
          {#if hasUnread}<button class="ghost sm" onclick={markAllRead}><Icon name="mark-all-read" small />{t("markAllRead")}</button>{/if}
        </div>
        <div class="sep"></div>
        {#if notifs.length === 0}
          <div class="muted" style="padding: 12px 8px">{t("noNotifications")}</div>
        {:else}
          {#each notifs as n (n.id)}
            <button role="menuitem" onclick={() => openNotif(n)} style={n.read ? "opacity: 0.7" : "font-weight: 600"}>
              <span class="stack" style="gap: 2px; text-align: left">
                <span>{n.title}</span>
                {#if n.body}<span class="muted" style="font-size: 12px; font-weight: 400">{n.body}</span>{/if}
              </span>
            </button>
          {/each}
        {/if}
      </div>
    {/if}
  </div>
  <button class="icon ghost" aria-label={t("theme") + ": " + t(theme)} title={t("theme") + ": " + t(theme)} onclick={cycle}><Icon name={themeIcon} /></button>
  <div class="menu account-menu">
    <button class="ghost" aria-haspopup="menu" aria-expanded={open} onclick={() => (open = !open)}>
      <Icon name="account" /><span class="only-desktop">{app.me?.user.name}</span><Icon name="chevron-down" small />
    </button>
    {#if open}
      <div class="menu-list" role="menu">
        <div class="label">{app.me?.user.username} · {app.me?.user.role}</div>
        <button role="menuitem" onclick={() => { open = false; navigate("/profile"); }}><Icon name="user" />{t("profile")}</button>
        <button role="menuitem" onclick={() => { open = false; navigate("/appearance"); }}><Icon name="palette" />{t("appearance")}</button>
        <div class="sep"></div>
        <button role="menuitem" onclick={logout}><Icon name="logout" />{t("signOut")}</button>
      </div>
    {/if}
  </div>
</header>
