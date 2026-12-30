<script lang="ts">
  import Icon from "../lib/Icon.svelte";
  import { api, ApiError } from "../lib/api";
  import { t, toast, setLocale, loadMeta } from "../lib/state.svelte";

  let displayName = $state("");
  let email = $state("");
  let locale = $state<"en" | "ru">("en");
  let timezone = $state("UTC");
  let role = $state("");
  let provider = $state("");
  let loading = $state(true);
  let busy = $state(false);
  let tzError = $state("");

  $effect(() => {
    (async () => {
      loading = true;
      try {
        const out = await api("/profile");
        displayName = out.profile?.displayName ?? "";
        email = out.profile?.email ?? "";
        locale = out.profile?.locale === "ru" ? "ru" : "en";
        timezone = out.profile?.timezone ?? "UTC";
        role = out.role ?? "";
        provider = out.provider ?? "";
      } catch (e) {
        toast(e instanceof ApiError ? e.message : String(e), true);
      } finally {
        loading = false;
      }
    })();
  });

  async function save(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    tzError = "";
    try {
      await api("/profile", { method: "PATCH", json: { displayName, email, locale, timezone } });
      setLocale(locale);
      await loadMeta();
      toast(t("saved"));
    } catch (err) {
      if (err instanceof ApiError && err.fields?.timezone) {
        tzError = t("invalidTimezone");
      } else {
        toast(err instanceof ApiError ? err.message : String(err), true);
      }
    } finally {
      busy = false;
    }
  }
</script>

<div class="page-head"><h1>{t("profile")}</h1></div>
{#if loading}
  <div class="skeleton"></div>
{:else}
  <form class="card" onsubmit={save}>
    <div class="card-body form-grid">
      <div class="field">
        <label for="prof-name">{t("displayName")}</label>
        <input id="prof-name" bind:value={displayName} />
      </div>
      <div class="field">
        <label for="prof-email">{t("email")}</label>
        <input id="prof-email" type="email" bind:value={email} />
      </div>
      <div class="field">
        <label for="prof-locale">{t("language")}</label>
        <select id="prof-locale" bind:value={locale}>
          <option value="en">English</option>
          <option value="ru">Русский</option>
        </select>
      </div>
      <div class="field">
        <label for="prof-tz">{t("timezone")}</label>
        <input id="prof-tz" bind:value={timezone} placeholder="Europe/Moscow" aria-invalid={tzError ? "true" : undefined} aria-describedby={tzError ? "prof-tz-err" : undefined} />
        {#if tzError}<span class="error" id="prof-tz-err" role="alert">{tzError}</span>{/if}
      </div>
      <div class="field full">
        <span class="muted">{t("role")}: <strong>{role}</strong> · Provider: <strong>{provider}</strong></span>
        <span class="hint">{t("twoFactorStub")}</span>
      </div>
    </div>
    <div class="card-foot">
      <div class="spacer"></div>
      <button class="primary" type="submit" disabled={busy}><Icon name="check" />{t("save")}</button>
    </div>
  </form>
{/if}
