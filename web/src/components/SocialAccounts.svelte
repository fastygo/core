<script lang="ts">
  import SocialAccounts from "../../../packages/auth-widgets/src/svelte/SocialAccounts.svelte";
  import { AuthError } from "../../../packages/auth-widgets/src/client";
  import { api, ApiError } from "../lib/api";
  import { loadMeta } from "../lib/state.svelte";
  import { t } from "../lib/state.svelte";
  import type { SocialStatus } from "../lib/social";

  let { onchange }: { onchange?: (provider: string) => void } = $props();

  // Keep the panel API client so CSRF, tenant reads and password confirmation stay unchanged.
  async function call<T>(work: () => Promise<T>): Promise<T> {
    try {
      return await work();
    } catch (e) {
      if (e instanceof ApiError) throw new AuthError(e.status, e.code, e.message, e.fields);
      throw new AuthError(0, "social_failed", "");
    }
  }

  const client = {
    socialStatus: () => call(() => api<SocialStatus>("/profile/social")),
    connectSocial: (provider: string) =>
      call(() => api<{ url: string }>("/profile/social/" + encodeURIComponent(provider) + "/connect", { method: "POST" })),
    disconnectSocial: () => call(() => api<{ ok: true; linked: "" }>("/profile/social/disconnect", { method: "POST" })),
  };
</script>

<SocialAccounts {client} {t} {onchange} ondisconnected={loadMeta} />
