<script lang="ts">
  // Temporary auth constructor: schema-driven editor of the per-tenant
  // auth.config.json of github.com/fastygo/auth, with an export preview.
  import { api, ApiError, download } from "../lib/api";
  import { app, t, toast } from "../lib/state.svelte";

  type Schema = {
    type?: string;
    properties?: Record<string, Schema>;
    items?: Schema;
    enum?: string[];
    const?: unknown;
    minimum?: number;
    maximum?: number;
    description?: string;
  };
  type Obj = Record<string, any>;
  type Manifest = { configSha256: string; screens: string[]; files: { path: string; sha256: string; bytes: number }[] };

  const isAdmin = $derived((app.me?.can?.ops?.includes("platform") || app.me?.can?.admin?.includes("settings") || app.me?.can?.admin?.includes("roles")) ?? false);

  let schema = $state.raw<Schema | null>(null);
  let config = $state<Obj | null>(null);
  let stored = $state(false);
  let restartRequired = $state<string[]>([]);
  let loadError = $state("");
  let validationError = $state("");
  let policyErrors = $state<Record<string, string>>({});

  function setPolicyErrors(e: unknown) {
    if (e instanceof ApiError && (e.code === "social_env_not_allowed" || e.code === "social_url_insecure")) {
      const out: Record<string, string> = {};
      for (const field of Object.keys(e.fields)) {
        out[field] = t(field.endsWith("Env") ? "authConstructor.socialEnvNotAllowed" : "authConstructor.socialUrlInsecure");
      }
      policyErrors = out;
      return true;
    }
    if (e !== undefined) return false;
    policyErrors = {};
    return false;
  }
  let tree = $state.raw<Record<string, string>>({});
  let paths = $state.raw<string[]>([]);
  let manifest = $state.raw<Manifest | null>(null);
  let selected = $state("");
  let previewSeq = 0;

  const label = (path: string) => {
    const key = "authConstructor.field." + path.replace(/\.\d+(?=\.|$)/g, "");
    const text = t(key);
    return text === key ? path : text;
  };
  const sectionLabel = (name: string) => {
    const key = "authConstructor.section." + name;
    const text = t(key);
    return text === key ? name : text;
  };

  async function load() {
    try {
      const out = await api<{ schema: Schema; config: Obj; stored: boolean; restartRequired?: string[] }>("/auth-constructor");
      schema = out.schema;
      config = out.config;
      stored = out.stored;
      restartRequired = out.restartRequired ?? [];
    } catch (e) {
      loadError = e instanceof Error ? e.message : String(e);
    }
  }
  $effect(() => {
    app.tenantSeq;
    if (isAdmin) load();
  });

  async function preview() {
    if (!config) return;
    const seq = ++previewSeq;
    void api<{ restartRequired?: string[] }>("/auth-constructor/validate", { method: "POST", json: $state.snapshot(config) })
      .then((out) => {
        if (seq === previewSeq) {
          restartRequired = out.restartRequired ?? [];
          setPolicyErrors(undefined);
        }
      })
      .catch((e) => {
        if (seq === previewSeq) setPolicyErrors(e);
        // The export preview reports other validation errors.
      });
    try {
      const out = await api<{ tree: Record<string, string>; paths: string[]; manifest: Manifest }>("/auth-constructor/export", {
        method: "POST",
        json: $state.snapshot(config),
      });
      if (seq !== previewSeq) return;
      tree = out.tree;
      paths = out.paths;
      manifest = out.manifest;
      validationError = "";
      if (!selected || !(selected in out.tree)) selected = out.paths[0] ?? "";
    } catch (e) {
      if (seq !== previewSeq) return;
      validationError = e instanceof ApiError ? e.message : String(e);
    }
  }

  let timer: ReturnType<typeof setTimeout> | undefined;
  function changed() {
    clearTimeout(timer);
    timer = setTimeout(preview, 250);
  }
  $effect(() => {
    if (config && paths.length === 0 && !validationError) preview();
  });

  async function save() {
    if (!config) return;
    try {
      const out = await api<{ config: Obj; restartRequired?: string[] }>("/auth-constructor", { method: "PUT", json: $state.snapshot(config) });
      config = out.config;
      stored = true;
      restartRequired = out.restartRequired ?? [];
      validationError = "";
      toast(t("authConstructor.saved"));
      await preview();
    } catch (e) {
      if (setPolicyErrors(e)) validationError = "";
      else if (e instanceof ApiError && e.code === "validation") validationError = e.message;
      else toast(e instanceof Error ? e.message : String(e), true);
    }
  }

  async function downloadZip() {
    try {
      await download("/auth-constructor/export.zip", "auth-export.zip");
    } catch (e) {
      toast(e instanceof Error ? e.message : String(e), true);
    }
  }

  function sectionDef(name: string): Schema {
    return schema?.properties?.[name] ?? {};
  }

  function sections(): string[] {
    return Object.keys(schema?.properties ?? {}).filter((k) => k !== "version");
  }

  function setNumber(target: Obj, key: string, raw: string) {
    const n = Number(raw);
    target[key] = raw === "" || Number.isNaN(n) ? 0 : Math.trunc(n);
    changed();
  }

  function listText(v: unknown): string {
    return Array.isArray(v) ? v.join("\n") : "";
  }
  function parseList(raw: string): string[] {
    return raw.split(/[\n,]/).map((s) => s.trim()).filter(Boolean);
  }

  function addProvider() {
    if (!config) return;
    const list: Obj[] = config.social.providers ?? [];
    const used = new Set(list.map((p) => p.name));
    const builtin = ["google", "github", "microsoft"].find((n) => !used.has(n));
    const upper = "FASTYGO_AUTH_SOCIAL_" + (builtin ?? "PROVIDER").toUpperCase();
    list.push(
      builtin
        ? { name: builtin, kind: "builtin", clientIdEnv: upper + "_CLIENT_ID", clientSecretEnv: upper + "_CLIENT_SECRET", redirectUrl: "", scopes: [] }
        : { name: "provider", kind: "oidc", clientIdEnv: upper + "_CLIENT_ID", clientSecretEnv: upper + "_CLIENT_SECRET", redirectUrl: "", scopes: ["openid", "email", "profile"], issuer: "", authorizeUrl: "", tokenUrl: "", userinfoUrl: "" },
    );
    config.social.providers = list;
    changed();
  }
  function removeProvider(i: number) {
    if (!config) return;
    config.social.providers = config.social.providers.filter((_: Obj, j: number) => j !== i);
    changed();
  }
  const providerFields = ["name", "kind", "clientIdEnv", "clientSecretEnv", "redirectUrl", "scopes", "issuer", "authorizeUrl", "tokenUrl", "userinfoUrl"];
</script>

{#snippet field(target: Obj, key: string, def: Schema, path: string)}
  <div class="field">
    {#if def.type === "boolean"}
      <label class="row" style="gap: 8px; align-items: center" for={"auth-field-" + path}>
        <input id={"auth-field-" + path} type="checkbox" data-auth-field={path} checked={Boolean(target[key])} onchange={(e) => { target[key] = e.currentTarget.checked; changed(); }} />
        <span>{label(path)}</span>
      </label>
    {:else}
      <label for={"auth-field-" + path}>{label(path)}</label>
      {#if def.enum}
        <select id={"auth-field-" + path} data-auth-field={path} value={String(target[key] ?? "")} onchange={(e) => { target[key] = e.currentTarget.value; changed(); }}>
          {#each def.enum as opt}<option value={opt}>{opt}</option>{/each}
        </select>
      {:else if def.type === "integer"}
        <input id={"auth-field-" + path} type="number" data-auth-field={path} min={def.minimum} max={def.maximum} step="1" readonly={def.const !== undefined} value={Number(target[key] ?? 0)} oninput={(e) => setNumber(target, key, e.currentTarget.value)} />
      {:else if def.type === "array"}
        <textarea id={"auth-field-" + path} data-auth-field={path} rows="2" value={listText(target[key])} oninput={(e) => { target[key] = parseList(e.currentTarget.value); changed(); }}></textarea>
      {:else}
        <input id={"auth-field-" + path} type="text" data-auth-field={path} value={String(target[key] ?? "")} oninput={(e) => { target[key] = e.currentTarget.value; changed(); }} />
      {/if}
    {/if}
  </div>
{/snippet}

<div data-auth-constructor>
  <div class="page-head"><h1>{t("authConstructor.title")}</h1></div>
  {#if !isAdmin}
    <div class="card empty" role="alert">{t("authConstructor.adminOnly")}</div>
  {:else if loadError}
    <div class="card empty" role="alert">{loadError}</div>
  {:else if !config || !schema}
    <div class="skeleton" style="width: 240px"></div>
  {:else}
    <p class="muted" data-auth-temporary>{t("authConstructor.temporary")}</p>
    <p class="muted">{t("authConstructor.secretsNote")}</p>
    <p class="muted">{t("authConstructor.socialCallbackNote")}</p>
    {#if validationError}<div class="card empty" role="alert" data-auth-error>{validationError}</div>{/if}
    {#if Object.keys(policyErrors).length > 0}
      <div class="card empty" role="alert" data-auth-social-policy>
        <ul>
          {#each Object.entries(policyErrors) as [path, message] (path)}
            <li data-auth-policy-field={path}>{t("authConstructor.provider")} {Number(path.split(".")[2]) + 1}, {label(path)}: {message}</li>
          {/each}
        </ul>
      </div>
    {/if}
    <div class="auth-constructor-grid">
      <form class="stack" onsubmit={(e) => { e.preventDefault(); save(); }}>
        {#each sections() as name (name)}
          <section class="card" data-auth-section={name}>
            <div class="card-head"><h2>{sectionLabel(name)}</h2></div>
            <div class="card-body stack">
              {#if name === "social"}
                <label class="row" style="gap: 8px; align-items: center" for="auth-field-social.linkByVerifiedEmail">
                  <input id="auth-field-social.linkByVerifiedEmail" type="checkbox" data-auth-field="social.linkByVerifiedEmail" checked={Boolean(config.social.linkByVerifiedEmail)} onchange={(e) => { config!.social.linkByVerifiedEmail = e.currentTarget.checked; changed(); }} />
                  <span>{label("social.linkByVerifiedEmail")}</span>
                </label>
                {#each config.social.providers ?? [] as provider, i (i)}
                  <fieldset class="stack" data-auth-provider={i} style="border: 1px solid var(--border); border-radius: var(--radius); padding: 16px">
                    <legend>{t("authConstructor.provider")} {i + 1}</legend>
                    {#each providerFields as f}
                      {#if (sectionDef(name).properties?.providers?.items?.properties?.[f] ?? {}).enum || f === "kind"}
                        <div class="field">
                          <label for={"auth-field-social.providers." + i + "." + f}>{label("social.providers." + f)}</label>
                          <select id={"auth-field-social.providers." + i + "." + f} data-auth-field={"social.providers." + i + "." + f} value={String(provider[f] ?? "")} onchange={(e) => { provider[f] = e.currentTarget.value; changed(); }}>
                            <option value="">-</option>
                            <option value="builtin">builtin</option>
                            <option value="oidc">oidc</option>
                          </select>
                        </div>
                      {:else}
                        {@render field(provider, f, (sectionDef(name).properties?.providers?.items?.properties?.[f] ?? {}), "social.providers." + i + "." + f)}
                      {/if}
                      {#if policyErrors["social.providers." + i + "." + f]}
                        <p class="error" data-auth-provider-error={f}>{policyErrors["social.providers." + i + "." + f]}</p>
                      {/if}
                    {/each}
                    <div><button type="button" data-auth-remove-provider={i} onclick={() => removeProvider(i)}>{t("authConstructor.removeProvider")}</button></div>
                  </fieldset>
                {/each}
                <div><button type="button" data-auth-add-provider onclick={addProvider}>{t("authConstructor.addProvider")}</button></div>
                {#if restartRequired.length > 0}
                  <div class="card empty" role="status" data-auth-restart>
                    {t("authConstructor.restartRequired")} {restartRequired.join(", ")}
                  </div>
                {/if}
              {:else}
                {#each Object.entries(sectionDef(name).properties ?? {}) as [key, fdef] (key)}
                  {@render field(config[name], key, fdef, name + "." + key)}
                {/each}
              {/if}
            </div>
          </section>
        {/each}
        <div class="row" style="gap: 8px; flex-wrap: wrap">
          <button type="submit" class="primary" data-auth-save>{t("save")}</button>
          <button type="button" data-auth-download onclick={downloadZip}>{t("authConstructor.download")}</button>
          <span class="muted" data-auth-stored={stored ? "true" : "false"}>{stored ? t("authConstructor.stored") : t("authConstructor.defaults")}</span>
        </div>
      </form>

      <div class="stack">
        <section class="card" data-auth-preview>
          <div class="card-head"><h2>{t("authConstructor.preview")}</h2></div>
          <div class="card-body stack">
            <ul class="auth-file-tree" aria-label={t("authConstructor.files")}>
              {#each paths as p (p)}
                <li><button type="button" class={{ primary: selected === p }} data-auth-file={p} aria-pressed={selected === p} onclick={() => (selected = p)}>{p}</button></li>
              {/each}
            </ul>
            {#if selected}<pre data-auth-file-content={selected} style="overflow: auto; max-height: 480px; margin: 0"><code>{tree[selected]}</code></pre>{/if}
          </div>
        </section>
        {#if manifest}
          <section class="card" data-auth-manifest>
            <div class="card-head"><h2>{t("authConstructor.manifest")}</h2></div>
            <div class="card-body stack">
              <div><span class="muted">{t("authConstructor.configSha256")}</span> <code data-auth-config-sha>{manifest.configSha256}</code></div>
              <div><span class="muted">{t("authConstructor.screens")}</span> {manifest.screens.join(", ")}</div>
              <table class="data">
                <thead><tr><th>{t("authConstructor.path")}</th><th>SHA-256</th><th>{t("authConstructor.bytes")}</th></tr></thead>
                <tbody>
                  {#each manifest.files as f (f.path)}
                    <tr data-auth-manifest-file={f.path}><td>{f.path}</td><td><code>{f.sha256}</code></td><td>{f.bytes}</td></tr>
                  {/each}
                </tbody>
              </table>
            </div>
          </section>
        {/if}
      </div>
    </div>
  {/if}
</div>

<style>
  .auth-constructor-grid { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 16px; align-items: start; }
  .auth-file-tree { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 4px; }
  .auth-file-tree button { width: 100%; justify-content: flex-start; text-align: start; font-family: var(--font-mono, monospace); }
  @media (max-width: 960px) { .auth-constructor-grid { grid-template-columns: minmax(0, 1fr); } }
</style>
