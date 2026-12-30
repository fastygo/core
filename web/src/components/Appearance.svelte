<script lang="ts">
  import { getTheme, applyTheme, getSkin, applySkin, getDensity, applyDensity, skins, densities, type Theme, type Skin, type Density } from "../lib/prefs";
  import { app, t, setLocale } from "../lib/state.svelte";

  let theme = $state<Theme>(getTheme());
  let skin = $state<Skin>(getSkin());
  let density = $state<Density>(getDensity());

  function setTheme(v: Theme) { theme = v; applyTheme(v); }
  function setSkin(s: Skin) { skin = s; applySkin(s); }
  function setDensity(d: Density) { density = d; applyDensity(d); }
</script>

<div class="page-head"><h1>{t("appearance")}</h1></div>
<div class="card">
  <div class="card-body stack">
    <div class="field">
      <span id="theme-label">{t("theme")}</span>
      <div class="row" role="radiogroup" aria-labelledby="theme-label">
        {#each ["system", "light", "dark"] as v}
          <button role="radio" aria-checked={theme === v} class={{ primary: theme === v }} onclick={() => setTheme(v as Theme)}>{t(v)}</button>
        {/each}
      </div>
    </div>
    <div class="field">
      <span id="skin-label">{t("skin")}</span>
      <div class="row" role="radiogroup" aria-labelledby="skin-label">
        {#each skins as s}
          <button role="radio" aria-checked={skin === s} class={{ primary: skin === s }} onclick={() => setSkin(s)}>{s[0].toUpperCase() + s.slice(1)}</button>
        {/each}
      </div>
    </div>
    <div class="field">
      <span id="density-label">{t("density")}</span>
      <div class="row" role="radiogroup" aria-labelledby="density-label">
        {#each densities as d}
          <button role="radio" aria-checked={density === d} class={{ primary: density === d }} onclick={() => setDensity(d)}>{t(d)}</button>
        {/each}
      </div>
    </div>
    <div class="field">
      <span id="lang-label">{t("language")}</span>
      <div class="row" role="radiogroup" aria-labelledby="lang-label">
        <button role="radio" aria-checked={app.locale === "en"} class={{ primary: app.locale === "en" }} onclick={() => setLocale("en")}>English</button>
        <button role="radio" aria-checked={app.locale === "ru"} class={{ primary: app.locale === "ru" }} onclick={() => setLocale("ru")}>Русский</button>
      </div>
    </div>
  </div>
</div>
