<script lang="ts">
  import { untrack, type Snippet } from "svelte";
  import ChangePassword from "./ChangePassword.svelte";
  import ChangeEmail from "./ChangeEmail.svelte";
  import TwoFactorSettings from "./TwoFactorSettings.svelte";
  import SocialAccounts from "./SocialAccounts.svelte";
  import { createSecuritySettingsController, type SecurityAction } from "../security-settings";
  import type { AuthClient } from "../client";

  type SecurityClient = Pick<
    AuthClient,
    "changePassword" | "changeEmail" | "enableTwoFactor" | "confirmTwoFactor" | "disableTwoFactor" | "regenerateRecoveryCodes"
  >;
  type SocialClient = Pick<AuthClient, "socialStatus" | "connectSocial" | "disconnectSocial">;
  type Controller = ReturnType<typeof createSecuritySettingsController>;
  type SecurityError = { code: string; message: string };

  let {
    client,
    controller,
    t,
    icon,
    email = "",
    twoFactorEnabled = false,
    canChangePassword = true,
    canChangeEmail = true,
    showSocial = true,
    search,
    onsuccess,
    onerror,
    onemailchanged,
    onproviderchange,
    ondisconnected,
  }: {
    /** Client for the security and social endpoints. Required unless controllers are provided. */
    client?: SecurityClient & Partial<SocialClient>;
    controller?: Controller;
    t: (key: string) => string;
    icon?: Snippet;
    /** Current email, used to prefill the new email field. */
    email?: string;
    twoFactorEnabled?: boolean;
    canChangePassword?: boolean;
    canChangeEmail?: boolean;
    /** Show the SocialAccounts widget below two-factor settings. */
    showSocial?: boolean;
    search?: string;
    onsuccess?: (action: SecurityAction) => void;
    onerror?: (error: SecurityError, action: SecurityAction) => void;
    onemailchanged?: (email: string) => void | Promise<void>;
    onproviderchange?: (provider: string) => void;
    ondisconnected?: () => void | Promise<void>;
  } = $props();

  const ctrl = untrack(() =>
    controller ??
    createSecuritySettingsController(client as AuthClient, {
      email,
      twoFactorEnabled,
      onEmailChanged: (next) => onemailchanged?.(next),
    }));


</script>

{#if canChangePassword}
  <ChangePassword controller={ctrl} {t} {icon} {onsuccess} {onerror} />
{/if}
{#if canChangeEmail}
  <ChangeEmail controller={ctrl} {t} {icon} {email} onsuccess={() => onsuccess?.("changeEmail")} {onerror} />
{/if}
{#if canChangePassword}
  <TwoFactorSettings controller={ctrl} {t} {onsuccess} {onerror} />
  {#if showSocial}
    <SocialAccounts client={client as SocialClient} {t} {search} onchange={onproviderchange} {ondisconnected} />
  {/if}
{/if}
