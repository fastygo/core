<script lang="ts">
  import { api, ApiError } from "../lib/api";
  import { t, loadMeta } from "../lib/state.svelte";
  import { navigate } from "../lib/router.svelte";
  import Icon from "../lib/Icon.svelte";
  import { Button, Input, Label, Form } from "../../../packages/ui/ui/index.svelte";

  let username = $state("");
  let password = $state("");
  let error = $state("");
  let busy = $state(false);
  let dev = $state(false);
  let enabled = $state(true);

  $effect(() => {
    api<{ dev: boolean; password: string[] }>("/auth/options").then((o) => { dev = o.dev; enabled = (o.password ?? []).length > 0; }).catch(() => {});
  });

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    error = "";
    try {
      await api("/auth/login", { method: "POST", json: { username, password } });
      await loadMeta();
      navigate("/", true);
    } catch (err) {
      error = err instanceof ApiError ? err.message : String(err);
    } finally {
      busy = false;
    }
  }
</script>

<div class="login">
  <Form class="card" onsubmit={submit}>
    <div class="card-body stack">
      <div class="brand" style="padding: 0"><span class="logo"><Icon name="layers" /></span><span>Adminity</span></div>
      <h1 style="margin: 0; font-size: 20px">{t("signIn")}</h1>
      <p class="muted" style="margin: 0">{dev ? t("devHint") : enabled ? "" : t("prodHint")}</p>
      <div class="field">
        <Label for="username">{t("username")}</Label>
        <Input id="username" name="username" autocomplete="username" value={username} oninput={(e: Event & { currentTarget: HTMLInputElement }) => (username = e.currentTarget.value)} required />
      </div>
      <div class="field">
        <Label for="password">{t("password")}</Label>
        <Input id="password" name="password" type="password" autocomplete="current-password" value={password} oninput={(e: Event & { currentTarget: HTMLInputElement }) => (password = e.currentTarget.value)} required />
      </div>
      {#if error}<p class="error" role="alert" style="color: var(--destructive); margin: 0">{error}</p>{/if}
      <Button class="primary" type="submit" disabled={busy || !enabled}>{t("signIn")}</Button>
    </div>
  </Form>
</div>
