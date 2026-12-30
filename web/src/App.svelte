<script lang="ts">
  import Shell from "./components/Shell.svelte";
  import Login from "./components/Login.svelte";
  import Dashboard from "./components/Dashboard.svelte";
  import CustomDashboard from "./components/CustomDashboard.svelte";
  import CustomPage from "./components/CustomPage.svelte";
  import List from "./components/List.svelte";
  import Board from "./components/Board.svelte";
  import Form from "./components/Form.svelte";
  import Detail from "./components/Detail.svelte";
  import Plugin from "./components/Plugin.svelte";
  import Roles from "./components/Roles.svelte";
  import Appearance from "./components/Appearance.svelte";
  import Media from "./components/Media.svelte";
  import Profile from "./components/Profile.svelte";
  import { app, loadMe, loadMeta, t } from "./lib/state.svelte";
  import { router, navigate } from "./lib/router.svelte";
  import { applyTheme, getTheme, watchSystemTheme } from "./lib/prefs";
  import { generatedScreensEnabled, matchSpecRoute } from "./lib/compose";
  import { moduleScreens } from "./lib/module-screens";
  import { coreScreens, LoginScreen, ProfileScreen } from "./generated/registry";

  $effect(() => {
    (async () => {
      if (await loadMe()) {
        try { await loadMeta(); } catch {}
        if (router.path === "/login") navigate("/", true);
      } else if (router.path !== "/login") {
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
  const useGen = $derived(generatedScreensEnabled(router.search));
  const specMatch = $derived(useGen ? matchSpecRoute(router.path, [...moduleScreens, ...coreScreens]) : null);
</script>

{#if !app.ready}
  <div class="login"><div class="skeleton" style="width: 240px"></div></div>
{:else if !app.me || router.path === "/login"}
  {#if useGen}<LoginScreen />{:else}<Login />{/if}
{:else}
  <Shell>
    {#key app.tenantSeq}
    {#if specMatch}
      {#if specMatch.route.route === "/settings"}
        <ProfileScreen mode="settings" />
      {:else}
        {@const SpecScreen = specMatch.route.component}
        <SpecScreen routeParams={specMatch.params} />
      {/if}
    {:else if parts.length === 0}
      <Dashboard />
    {:else if parts[0] === "r" && parts.length >= 3}
      {#if parts[3] === "new"}
        <Form dataset={parts[1]} collection={parts[2]} />
      {:else if parts[3] && parts[4] === "edit"}
        <Form dataset={parts[1]} collection={parts[2]} id={parts[3]} />
      {:else if parts[3]}
        <Detail dataset={parts[1]} collection={parts[2]} id={parts[3]} />
      {:else if parts.length === 3 && parts[2].endsWith("-board") && parts[2].length > 6}
        <Board dataset={parts[1]} collection={parts[2].slice(0, -6)} />
      {:else}
        <List dataset={parts[1]} collection={parts[2]} />
      {/if}
    {:else if parts[0] === "p" && parts[1]}
      <Plugin name={parts[1]} />
    {:else if parts[0] === "d" && parts[1]}
      <CustomDashboard id={parts[1]} />
    {:else if parts[0] === "page" && parts[1]}
      <CustomPage slug={parts[1]} />
    {:else if parts[0] === "roles"}
      <Roles />
    {:else if parts[0] === "appearance"}
      <Appearance />
    {:else if parts[0] === "media"}
      <Media />
    {:else if parts[0] === "profile"}
      <Profile />
    {:else if parts[0] === "settings"}
      <Profile mode="settings" />
    {:else}
      <div class="card empty">{t("empty")}</div>
    {/if}
    {/key}
  </Shell>
{/if}
