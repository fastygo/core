<script lang="ts">
  import Icon from "../lib/Icon.svelte";
  import SocialAccounts from "./SocialAccounts.svelte";
  import AccountSecurity from "../../../packages/auth-widgets/src/svelte/AccountSecurity.svelte";
  import { AuthError } from "../../../packages/auth-widgets/src/client";
  import {
    createSecuritySettingsController,
    type SecurityAction,
  } from "../../../packages/auth-widgets/src/security-settings";
  import { api, ApiError, setCsrf } from "../lib/api";
  import { app, t, toast, setLocale, loadMeta } from "../lib/state.svelte";

  let { mode = "profile" }: { mode?: "profile" | "settings" } = $props();

  let displayName = $state("");
  let email = $state("");
  let locale = $state<string>(app.locale);
  let timezone = $state("UTC");
  let role = $state("");
  let provider = $state("");
  let loading = $state(true);
  let busy = $state(false);
  let tzError = $state("");
  let securityReady = $state(false);
  let canChangePassword = $state(false);
  let canChangeEmail = $state(false);
  let twoFactorEnabled = $state(false);

  type SettingDef = { key: string; label: string; type: string; description?: string; default?: string; options?: string[] };
  let settingDefs = $state<SettingDef[]>([]);
  let settingValues = $state<Record<string, string>>({});
  let settingErrors = $state<Record<string, string>>({});
  let pendingPII = $state<string[]>([]);

  $effect(() => {
    const m = mode;
    (async () => {
      loading = true;
      try {
        if (m === "settings") {
          const out = await api("/settings");
          settingDefs = out.definitions ?? [];
          settingValues = out.values ?? {};
          if (app.me?.can?.ops?.includes("platform") && !app.me.impersonator) {
            const pii = await api("/pii/unflag");
            pendingPII = pii.pending ?? [];
          } else {
            pendingPII = [];
          }
        } else {
          const out = await api("/profile");
          displayName = out.profile?.displayName ?? "";
          email = out.profile?.email ?? "";
          locale = out.profile?.locale || app.locale;
          timezone = out.profile?.timezone ?? "UTC";
          role = out.role ?? "";
          provider = out.provider ?? "";
          canChangePassword = Boolean(out.canChangePassword);
          canChangeEmail = Boolean(out.canChangeEmail);
          twoFactorEnabled = Boolean(out.twoFactorEnabled);
          security.initialize({ email, twoFactorEnabled });
          securityReady = true;
        }
      } catch (e) {
        toast(e instanceof ApiError ? e.message : String(e), true);
      } finally {
        loading = false;
      }
    })();
  });

  async function saveProfile(e: SubmitEvent) {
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

  async function saveSettings(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    settingErrors = {};
    try {
      const out = await api("/settings", { method: "PATCH", json: { values: settingValues } });
      settingValues = out.values ?? settingValues;
      toast(t("saved"));
    } catch (err) {
      if (err instanceof ApiError && err.fields) settingErrors = err.fields;
      toast(err instanceof ApiError ? err.message : String(err), true);
    } finally {
      busy = false;
    }
  }
  async function applyPIIUnflag() {
    busy = true;
    try {
      await api("/pii/unflag", { method: "POST" });
      pendingPII = (await api("/pii/unflag")).pending ?? [];
      await loadMeta();
      toast(t("saved"));
    } catch (err) {
      toast(err instanceof ApiError ? err.message : String(err), true);
    } finally {
      busy = false;
    }
  }


  // Keep the panel API client so CSRF, tenant reads and password confirmation stay unchanged.
  async function call<T>(work: () => Promise<T>): Promise<T> {
    try {
      return await work();
    } catch (e) {
      if (e instanceof ApiError) throw new AuthError(e.status, e.code, e.message, e.fields);
      throw e;
    }
  }

  const securityClient = {
    changePassword: async (input: { currentPassword: string; newPassword: string }) => {
      const out = await call(() => api<{ ok: true; csrf?: string }>("/profile/password", { method: "POST", json: input }));
      if (out?.csrf) setCsrf(out.csrf);
      return { ok: true as const, csrf: out?.csrf ?? "" };
    },
    changeEmail: (input: { currentPassword: string; email: string }) =>
      call(() => api<{ ok: true; email: string }>("/profile/email", { method: "POST", json: input })),
    enableTwoFactor: () => call(() => api("/profile/two-factor/enable", { method: "POST" })),
    confirmTwoFactor: (input: { code: string }) =>
      call(() => api<{ ok: true; recoveryCodes: string[] }>("/profile/two-factor/confirm", { method: "POST", json: input })),
    disableTwoFactor: () => call(() => api<{ ok: true }>("/profile/two-factor/disable", { method: "POST" })),
    regenerateRecoveryCodes: () =>
      call(() => api<{ recoveryCodes: string[] }>("/profile/two-factor/recovery-codes", { method: "POST" })),
  };

  const security = createSecuritySettingsController(securityClient, {
    onEmailChanged: async (next) => {
      email = next;
      await loadMeta();
    },
  });

  function securitySucceeded(action: SecurityAction) {
    if (action === "changePassword") toast(t("passwordUpdated"));
    else if (action === "changeEmail") toast(t("emailUpdated"));
    else toast(t("saved"));
  }

  function securityFailed(error: { code: string; message: string }) {
    toast(error.code === "passwords_mismatch" ? t("passwordsMismatch") : error.message, true);
  }
</script>

{#snippet icon()}<Icon name="check" />{/snippet}

{#if mode === "settings"}
  <div class="page-head"><h1>{t("settings")}</h1></div>
  {#if loading}
    <div class="skeleton"></div>
  {:else}
    <form class="card" onsubmit={saveSettings}>
      <div class="card-body form-grid">
        {#each settingDefs as def (def.key)}
          <div class="field">
            {#if def.type !== "boolean"}<label for={"set-" + def.key}>{def.label}</label>{/if}
            {#if def.type === "boolean"}
              <label class="row" for={"set-" + def.key}>
                <input id={"set-" + def.key} type="checkbox" role="switch" checked={settingValues[def.key] === "true"} onchange={(e) => (settingValues[def.key] = e.currentTarget.checked ? "true" : "false")} />
                {def.label}
              </label>
            {:else if def.type === "select" && def.options?.length}
              <select id={"set-" + def.key} bind:value={settingValues[def.key]}>
                {#each def.options as o}<option value={o}>{o}</option>{/each}
              </select>
            {:else}
              <input id={"set-" + def.key} type={def.type === "number" ? "number" : "text"} bind:value={settingValues[def.key]} aria-invalid={settingErrors[def.key] ? "true" : undefined} />
            {/if}
            {#if def.description}<span class="hint">{def.description}</span>{/if}
            {#if settingErrors[def.key]}<span class="error">{settingErrors[def.key]}</span>{/if}
          </div>
        {/each}
      </div>
      <div class="card-foot">
        <div class="spacer"></div>
        <button class="primary" type="submit" disabled={busy}><Icon name="check" />{t("save")}</button>
      </div>
    </form>
    {#if pendingPII.length}
      <section class="card" data-pii-unflag>
        <div class="card-body">
          <h2>{t("piiUnflagTitle")}</h2>
          <p class="muted">{t("piiUnflagHint")}</p>
          <ul>{#each pendingPII as field (field)}<li><code>{field}</code></li>{/each}</ul>
        </div>
        <div class="card-foot">
          <div class="spacer"></div>
          <button class="danger" type="button" disabled={busy} onclick={applyPIIUnflag}>{t("piiUnflagApply")}</button>
        </div>
      </section>
    {/if}
  {/if}
{:else}
  <div class="page-head"><h1>{t("profile")}</h1></div>
  {#if loading}
    <div class="skeleton"></div>
  {:else}
    <form class="card" onsubmit={saveProfile}>
      <div class="card-body form-grid">
        <div class="field">
          <label for="prof-name">{t("displayName")}</label>
          <input id="prof-name" bind:value={displayName} />
        </div>
        <div class="field">
          <label for="prof-email">{t("email")}</label>
          <input id="prof-email" type="email" dir="ltr" class="ltr" bind:value={email} />
        </div>
        <div class="field">
          <label for="prof-locale">{t("language")}</label>
          <select id="prof-locale" bind:value={locale}>
            {#each app.locales as l}<option value={l.code}>{l.label}</option>{/each}
          </select>
        </div>
        <div class="field">
          <label for="prof-tz">{t("timezone")}</label>
          <input id="prof-tz" dir="ltr" class="ltr" bind:value={timezone} placeholder="Europe/Moscow" aria-invalid={tzError ? "true" : undefined} aria-describedby={tzError ? "prof-tz-err" : undefined} />
          {#if tzError}<span class="error" id="prof-tz-err" role="alert">{tzError}</span>{/if}
        </div>
        <div class="field full">
          <span class="muted">{t("role")}: <strong>{role}</strong> · {t("socialProviderLabel")}: <strong>{!provider || provider === "local" ? t("socialLocal") : provider}</strong></span>
          
        </div>
      </div>
      <div class="card-foot">
        <div class="spacer"></div>
        <button class="primary" type="submit" disabled={busy}><Icon name="check" />{t("save")}</button>
      </div>
    </form>
  
    {#if securityReady}
      <AccountSecurity
        controller={security}
        {t}
        {icon}
        {email}
        {twoFactorEnabled}
        {canChangePassword}
        {canChangeEmail}
        showSocial={false}
        onsuccess={securitySucceeded}
        onerror={securityFailed}
      />
    {/if}
    {#if canChangePassword}
      <SocialAccounts onchange={(value) => (provider = value)} />
    {/if}
    {/if}
{/if}
