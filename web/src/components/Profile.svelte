<script lang="ts">
  import Icon from "../lib/Icon.svelte";
  import SocialAccounts from "./SocialAccounts.svelte";
  import { api, ApiError, setCsrf } from "../lib/api";
  import { app, t, toast, setLocale, loadMeta } from "../lib/state.svelte";

  let { mode = "profile" }: { mode?: "profile" | "settings" } = $props();

  let displayName = $state("");
  let email = $state("");
  let locale = $state<"en" | "ru">("en");
  let timezone = $state("UTC");
  let role = $state("");
  let provider = $state("");
  let loading = $state(true);
  let busy = $state(false);
  let tzError = $state("");
  let canChangePassword = $state(false);
  let canChangeEmail = $state(false);
  let twoFactorEnabled = $state(false);

  let currentPassword = $state("");
  let newPassword = $state("");
  let confirmPassword = $state("");
  let pwBusy = $state(false);

  let emailPassword = $state("");
  let newEmail = $state("");
  let emailBusy = $state(false);

  let tfBusy = $state(false);
  let tfSetup = $state<{ secret: string; qrSvg: string } | null>(null);
  let tfCode = $state("");
  let recoveryCodes = $state<string[]>([]);
  let copiedCodes = $state(false);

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
          if (app.me?.user.role === "admin" && !app.me.impersonator) {
            const pii = await api("/pii/unflag");
            pendingPII = pii.pending ?? [];
          }
        } else {
          const out = await api("/profile");
          displayName = out.profile?.displayName ?? "";
          email = out.profile?.email ?? "";
          locale = out.profile?.locale === "ru" ? "ru" : "en";
          timezone = out.profile?.timezone ?? "UTC";
          role = out.role ?? "";
          provider = out.provider ?? "";
          canChangePassword = Boolean(out.canChangePassword);
          canChangeEmail = Boolean(out.canChangeEmail);
          twoFactorEnabled = Boolean(out.twoFactorEnabled);
          newEmail = out.profile?.email ?? "";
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

  async function updatePassword(e: SubmitEvent) {
    e.preventDefault();
    if (newPassword !== confirmPassword) {
      toast(t("passwordsMismatch"), true);
      return;
    }
    pwBusy = true;
    try {
      const out = await api<{ csrf?: string }>("/profile/password", {
        method: "POST",
        json: { currentPassword, newPassword },
      });
      if (out?.csrf) setCsrf(out.csrf);
      currentPassword = "";
      newPassword = "";
      confirmPassword = "";
      toast(t("passwordUpdated"));
    } catch (err) {
      toast(err instanceof ApiError ? err.message : String(err), true);
    } finally {
      pwBusy = false;
    }
  }

  async function updateEmail(e: SubmitEvent) {
    e.preventDefault();
    emailBusy = true;
    try {
      await api("/profile/email", {
        method: "POST",
        json: { currentPassword: emailPassword, email: newEmail.trim() },
      });
      email = newEmail.trim();
      emailPassword = "";
      await loadMeta();
      toast(t("emailUpdated"));
    } catch (err) {
      toast(err instanceof ApiError ? err.message : String(err), true);
    } finally {
      emailBusy = false;
    }
  }

  async function startTwoFactor() {
    tfBusy = true;
    recoveryCodes = [];
    try {
      const out = await api<{ secret: string; qrSvg: string }>("/profile/two-factor/enable", { method: "POST" });
      tfSetup = { secret: out.secret, qrSvg: out.qrSvg };
      tfCode = "";
    } catch (err) {
      toast(err instanceof ApiError ? err.message : String(err), true);
    } finally {
      tfBusy = false;
    }
  }

  async function confirmTwoFactor(e: SubmitEvent) {
    e.preventDefault();
    tfBusy = true;
    try {
      const out = await api<{ recoveryCodes?: string[] }>("/profile/two-factor/confirm", {
        method: "POST",
        json: { code: tfCode.trim() },
      });
      twoFactorEnabled = true;
      tfSetup = null;
      tfCode = "";
      recoveryCodes = out.recoveryCodes ?? [];
      toast(t("saved"));
    } catch (err) {
      toast(err instanceof ApiError ? err.message : String(err), true);
    } finally {
      tfBusy = false;
    }
  }

  async function regenerateCodes() {
    tfBusy = true;
    try {
      const out = await api<{ recoveryCodes?: string[] }>("/profile/two-factor/recovery-codes", { method: "POST" });
      recoveryCodes = out.recoveryCodes ?? [];
      toast(t("saved"));
    } catch (err) {
      toast(err instanceof ApiError ? err.message : String(err), true);
    } finally {
      tfBusy = false;
    }
  }

  async function disableTwoFactor() {
    tfBusy = true;
    try {
      await api("/profile/two-factor/disable", { method: "POST" });
      twoFactorEnabled = false;
      tfSetup = null;
      recoveryCodes = [];
      toast(t("saved"));
    } catch (err) {
      toast(err instanceof ApiError ? err.message : String(err), true);
    } finally {
      tfBusy = false;
    }
  }

  async function copyRecoveryCodes() {
    try {
      await navigator.clipboard.writeText(recoveryCodes.join("\n"));
      copiedCodes = true;
      setTimeout(() => { copiedCodes = false; }, 2000);
    } catch {}
  }
</script>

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
            <option value="en">English</option>
            <option value="ru">Русский</option>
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
  
    {#if canChangePassword}
      <form class="card" style="margin-top: 16px" onsubmit={updatePassword} data-profile-password>
        <div class="card-body form-grid">
          <div class="field full"><h2 style="margin: 0; font-size: 16px">{t("changePassword")}</h2></div>
          <div class="field full">
            <label for="prof-cur-pw">{t("currentPassword")}</label>
            <input id="prof-cur-pw" type="password" autocomplete="current-password" bind:value={currentPassword} required />
          </div>
          <div class="field">
            <label for="prof-new-pw">{t("newPassword")}</label>
            <input id="prof-new-pw" type="password" autocomplete="new-password" bind:value={newPassword} required />
          </div>
          <div class="field">
            <label for="prof-conf-pw">{t("confirmPassword")}</label>
            <input id="prof-conf-pw" type="password" autocomplete="new-password" bind:value={confirmPassword} required />
          </div>
        </div>
        <div class="card-foot">
          <div class="spacer"></div>
          <button class="primary" type="submit" disabled={pwBusy}><Icon name="check" />{t("updatePassword")}</button>
        </div>
      </form>
    {/if}

    {#if canChangeEmail}
      <form class="card" style="margin-top: 16px" onsubmit={updateEmail} data-profile-email>
        <div class="card-body form-grid">
          <div class="field full"><h2 style="margin: 0; font-size: 16px">{t("changeEmail")}</h2></div>
          <div class="field">
            <label for="prof-new-email">{t("newEmail")}</label>
            <input id="prof-new-email" type="email" dir="ltr" class="ltr" bind:value={newEmail} required />
          </div>
          <div class="field">
            <label for="prof-email-pw">{t("currentPassword")}</label>
            <input id="prof-email-pw" type="password" autocomplete="current-password" bind:value={emailPassword} required />
          </div>
        </div>
        <div class="card-foot">
          <div class="spacer"></div>
          <button class="primary" type="submit" disabled={emailBusy}><Icon name="check" />{t("updateEmail")}</button>
        </div>
      </form>
    {/if}

    {#if canChangePassword}
      <section class="card" style="margin-top: 16px" data-profile-2fa>
        <div class="card-body stack">
          <h2 style="margin: 0; font-size: 16px">{t("twoFactorTitle")}</h2>
          {#if twoFactorEnabled}
            <p class="muted" style="margin: 0">{t("twoFactorEnabled")}</p>
            <div class="row" style="gap: 8px; flex-wrap: wrap">
              <button type="button" disabled={tfBusy} onclick={regenerateCodes}>{t("regenerateRecoveryCodes")}</button>
              <button type="button" class="danger" disabled={tfBusy} onclick={disableTwoFactor}>{t("disableTwoFactor")}</button>
            </div>
          {:else if tfSetup}
            <p class="muted" style="margin: 0">{t("twoFactorScanHint")}</p>
            <div class="row" style="gap: 16px; align-items: center; flex-wrap: wrap">
              <div style="background: #fff; padding: 8px; border-radius: 6px; width: 176px; height: 176px">{@html tfSetup.qrSvg}</div>
              <div class="stack" style="gap: 8px">
                <span class="muted">{t("twoFactorManualSecret")}</span>
                <code data-two-factor-secret>{tfSetup.secret}</code>
              </div>
            </div>
            <form class="row" style="gap: 8px; align-items: flex-end" onsubmit={confirmTwoFactor}>
              <div class="field">
                <label for="prof-tf-code">{t("twoFactorCode")}</label>
                <input id="prof-tf-code" autocomplete="one-time-code" bind:value={tfCode} required />
              </div>
              <button class="primary" type="submit" disabled={tfBusy}>{t("confirmTwoFactor")}</button>
            </form>
          {:else}
            <p class="muted" style="margin: 0">{t("twoFactorDisabled")}</p>
            <div>
              <button class="primary" type="button" disabled={tfBusy} onclick={startTwoFactor}>{t("enableTwoFactor")}</button>
            </div>
          {/if}

          {#if recoveryCodes.length}
            <div class="stack" style="margin-top: 8px; gap: 8px" data-recovery-codes>
              <strong>{t("recoveryCodesTitle")}</strong>
              <p class="muted" style="margin: 0">{t("recoveryCodesHint")}</p>
              <pre style="margin: 0; padding: 12px; border-radius: 6px; background: var(--surface-2, #f4f4f5)">{recoveryCodes.join("\n")}</pre>
              <div>
                <button type="button" onclick={copyRecoveryCodes}>{copiedCodes ? t("copied") : t("copyCodes")}</button>
              </div>
            </div>
          {/if}
        </div>
      </section>
      <SocialAccounts onchange={(value) => (provider = value)} />
    {/if}
{/if}
{/if}
