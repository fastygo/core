<script lang="ts">
  import PasswordConfirmation from "../../../packages/auth-widgets/src/svelte/PasswordConfirmation.svelte";
  import { AuthError } from "../../../packages/auth-widgets/src/client";
  import Dialog from "./Dialog.svelte";
  import { api, ApiError, setConfirmationPrompt } from "../lib/api";
  import { t } from "../lib/state.svelte";

  async function confirmPassword(input: { password: string }) {
    try {
      return await api<{ confirmed: true; expiresAt: string }>("/auth/confirm", { method: "POST", json: input });
    } catch (e) {
      if (e instanceof ApiError) throw new AuthError(e.status, e.code, e.message, e.fields);
      throw e;
    }
  }

  const client = { confirmPassword };

  function registerPrompt(prompt: () => Promise<boolean>) {
    setConfirmationPrompt(prompt);
    return () => setConfirmationPrompt(null);
  }
</script>

<PasswordConfirmation {client} {t} dialog={Dialog} {registerPrompt} />
