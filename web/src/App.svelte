<script lang="ts">
  import Shell from "./components/Shell.svelte";
  import Dashboard from "./components/Dashboard.svelte";
  import List from "./components/List.svelte";
  import Detail from "./components/Detail.svelte";
  import Lazy from "./components/Lazy.svelte";
  const loadBoard = () => import("./components/Board.svelte");
  const loadPlugin = () => import("./components/Plugin.svelte");
  const loadCustomDashboard = () => import("./components/CustomDashboard.svelte");
  const loadCustomPage = () => import("./components/CustomPage.svelte");
  const loadAppearance = () => import("./components/Appearance.svelte");
  const loadAuthConstructor = () => import("./components/AuthConstructor.svelte");
  import { app, loadMe, loadMeta, t } from "./lib/state.svelte";
  import { staleNoticeKey } from "./lib/api";
  import { router, navigate } from "./lib/router.svelte";
  import { applyTheme, getTheme, watchSystemTheme } from "./lib/prefs";
  import { matchSpecRoute } from "./lib/compose";
  import { moduleScreens } from "./lib/module-screens";
  import { coreScreens, LoginScreen, ProfileScreen } from "./generated/registry";

  $effect(() => {
    (async () => {
      if (await loadMe()) {
        try { await loadMeta(); } catch {}
        try {
          const notice = sessionStorage.getItem(staleNoticeKey);
          if (notice) {
            sessionStorage.removeItem(staleNoticeKey);
            app.toasts.push({ id: Date.now(), text: t(notice), error: true });
          }
        } catch {}
        if (router.path === "/login") navigate("/", true);
      } else if (router.path !== "/login" && !router.path.startsWith("/reset-password/") && router.path !== "/two-factor-challenge") {
        navigate("/login", true);
      }
      app.ready = true;
    })();
    const onUnauth = () => { app.me = null; navigate("/login", true); };
    window.addEventListener("adminity:unauthenticated", onUnauth);
    const stop = watchSystemTheme(() => { if (getTheme() === "system") applyTheme("system"); });
    return () => { window.removeEventListener("adminity:unauthenticated", onUnauth); stop(); };
  });

  const parts = $derived(router.path.split("/").filter(Boolean).map(decodeURIComponent));
  const specMatch = $derived(matchSpecRoute(router.path, [...moduleScreens, ...coreScreens]));
  const SpecScreen = $derived(specMatch?.route.component);
</script>

{#if !app.ready}
  <div class="login"><div class="skeleton" style="width: 240px"></div></div>
{:else if !app.me || router.path === "/login"}
  <LoginScreen />
{:else}
  <Shell>
    {#key app.tenantSeq}
    {#if specMatch}
      {#if specMatch.route.route === "/settings"}
        <ProfileScreen mode="settings" />
      {:else if specMatch.route.load}
        {#key specMatch.route.load}
          <Lazy load={specMatch.route.load} props={{ routeParams: specMatch.params }} />
        {/key}
      {:else if SpecScreen}
        <SpecScreen routeParams={specMatch.params} />
      {/if}
    {:else if parts.length === 0}
      <Dashboard />
    {:else if parts[0] === "r" && parts.length >= 3}
      {#if parts[3]}
        <Detail dataset={parts[1]} collection={parts[2]} id={parts[3]} />
      {:else if parts.length === 3 && parts[2].endsWith("-board") && parts[2].length > 6}
        <Lazy load={loadBoard} props={{ dataset: parts[1], collection: parts[2].slice(0, -6) }} />
      {:else}
        <List dataset={parts[1]} collection={parts[2]} />
      {/if}
    {:else if parts[0] === "p" && parts[1]}
      <Lazy load={loadPlugin} props={{ name: parts[1] }} />
    {:else if parts[0] === "d" && parts[1]}
      <Lazy load={loadCustomDashboard} props={{ id: parts[1] }} />
    {:else if parts[0] === "page" && parts[1]}
      <Lazy load={loadCustomPage} props={{ slug: parts[1] }} />
    {:else if parts[0] === "appearance"}
      <Lazy load={loadAppearance} />
    {:else if parts[0] === "auth-constructor"}
      <Lazy load={loadAuthConstructor} />
    {:else}
      <div class="card empty">{t("empty")}</div>
    {/if}
    {/key}
  </Shell>
{/if}
