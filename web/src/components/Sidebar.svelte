<script lang="ts">
  import Icon from "../lib/Icon.svelte";
  import TenantSwitcher from "./TenantSwitcher.svelte";
  import { api } from "../lib/api";
  import { app, t } from "../lib/state.svelte";
  import { router, href } from "../lib/router.svelte";

  let { onnavigate }: { onnavigate?: () => void } = $props();
  const datasets = $derived([...new Set(app.resources.map((r) => r.dataset))]);
  const active = (p: string) => router.path === p || router.path.startsWith(p + "/");
  let dashboards = $state<{ id: string; title: string; titles?: Record<string, string> }[]>([]);
  let hasCatalog = $state(false);
  let pages = $state<{ slug: string; title: string; icon: string }[]>([]);
  $effect(() => {
    app.tenantSeq;
    api("/dashboards").then((out) => { dashboards = out.dashboards ?? []; hasCatalog = (out.catalog ?? []).length > 0; }).catch(() => { dashboards = []; hasCatalog = false; });
    api("/pages").then((out) => (pages = out.pages ?? [])).catch(() => (pages = []));
  });
  const isOps = $derived(app.me?.can?.ops?.includes("platform") ?? false);
  const isAdmin = $derived(isOps || (app.me?.can?.admin?.includes("users") ?? false));
</script>

<div class="brand"><span class="logo"><Icon name="layers" /></span><span>{app.brand}</span></div>
{#if app.tenancy && app.tenancy.tenants.length > 0}
  <TenantSwitcher {onnavigate} />
{/if}
<nav class="nav" aria-label={t("menu")}>
  <a href={href("/")} class={{ active: router.path === "/" }} aria-current={router.path === "/" ? "page" : undefined} onclick={onnavigate}><Icon name="dashboard" />{t("dashboard")}</a>
    {#each dashboards as d}
      <a href={href("/d/" + d.id)} class={{ active: active("/d/" + d.id) }} aria-current={active("/d/" + d.id) ? "page" : undefined} onclick={onnavigate}><Icon name="chart" />{d.titles?.[app.locale] ?? d.title}</a>
    {/each}
    {#if hasCatalog}
      <a href={href("/d/new")} class={{ active: active("/d/new") }} aria-current={active("/d/new") ? "page" : undefined} onclick={onnavigate}><Icon name="plus" />{t("newDashboard")}</a>
    {/if}
    {#each pages as pg}
      <a href={href("/page/" + pg.slug)} class={{ active: active("/page/" + pg.slug) }} aria-current={active("/page/" + pg.slug) ? "page" : undefined} onclick={onnavigate}><Icon name={pg.icon || "file"} />{pg.title}</a>
    {/each}
  {#each datasets as ds}
    <div class="group">{datasets.length > 1 ? ds : t("resources")}</div>
    {#each app.resources.filter((r) => r.dataset === ds) as r}
      <a href={href("/r/" + r.dataset + "/" + r.collection)} class={{ active: active("/r/" + r.dataset + "/" + r.collection) }} aria-current={active("/r/" + r.dataset + "/" + r.collection) ? "page" : undefined} onclick={onnavigate}>
        <Icon name={r.icon || "database"} />{r.label}
      </a>
    {/each}
  {/each}
  {#if app.plugins.length}
    <div class="group">{t("plugins")}</div>
    {#each app.plugins as p}
      <a href={href("/p/" + p.name)} class={{ active: active("/p/" + p.name) }} onclick={onnavigate}><Icon name={p.icon} />{p.label}</a>
    {/each}
  {/if}
  <a href={href("/media")} class={{ active: active("/media") }} onclick={onnavigate}><Icon name="image" />{t("media")}</a>
  <div class="group">{t("appearance")}</div>
  <a href={href("/profile")} class={{ active: active("/profile") }} onclick={onnavigate}><Icon name="user" />{t("profile")}</a>
  {#if isAdmin}
    <a href={href("/roles")} class={{ active: active("/roles") }} onclick={onnavigate}><Icon name="shield" />{isOps ? t("roles") : t("members")}</a>
    <a href={href("/settings")} class={{ active: active("/settings") }} aria-current={active("/settings") ? "page" : undefined} onclick={onnavigate}><Icon name="settings" />{t("settings")}</a>
    <a href={href("/auth-constructor")} class={{ active: active("/auth-constructor") }} aria-current={active("/auth-constructor") ? "page" : undefined} onclick={onnavigate}><Icon name="key" />{t("authConstructor.title")}</a>
  {/if}
  <a href={href("/appearance")} class={{ active: active("/appearance") }} onclick={onnavigate}><Icon name="palette" />{t("appearance")}</a>
</nav>
