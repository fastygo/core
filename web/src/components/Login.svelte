<script lang="ts">
  // The npm packaging rewrite expects the previous @fastygo/core-ui import in this file.
  import Login from "../../../packages/auth-widgets/src/svelte/Login.svelte";
  import "../../../packages/auth-widgets/src/svelte/auth-widgets.css";
  import { AuthError } from "../../../packages/auth-widgets/src/client";
  import { api, ApiError } from "../lib/api";
  import { app, t, loadMeta } from "../lib/state.svelte";
  import { router, navigate } from "../lib/router.svelte";
  import Icon from "../lib/Icon.svelte";

  async function call<T>(work: () => Promise<T>): Promise<T> {
    try {
      return await work();
    } catch (e) {
      if (e instanceof ApiError) throw new AuthError(e.status, e.code, e.message, e.fields);
      throw e;
    }
  }

  const client = {
    options: () => call(() => api("/auth/options")),
    login: (input: unknown) => call(() => api("/auth/login", { method: "POST", json: input })),
    twoFactorChallenge: (input: unknown) => call(() => api("/auth/two-factor-challenge", { method: "POST", json: input })),
    forgotPassword: (input: unknown) => call(() => api("/auth/forgot-password", { method: "POST", json: input })),
    resetPassword: (input: unknown) => call(() => api("/auth/reset-password", { method: "POST", json: input })),
    socialLoginUrl: (provider: string) => apiBase() + "/api/auth/social/" + encodeURIComponent(provider) + "/redirect",
  };

  import { base } from "../lib/api";
  function apiBase() { return base; }

  async function onsuccess() {
    await loadMeta();
    navigate("/", true);
  }
</script>

{#snippet icon()}<Icon name="layers" />{/snippet}

<Login
  {client}
  {t}
  brand={app.brand}
  {icon}
  path={router.path}
  search={router.search || (typeof window !== "undefined" ? window.location.search : "")}
  {onsuccess}
  onnavigate={(to) => navigate(to, true)}
/>
