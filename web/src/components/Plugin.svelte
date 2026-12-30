<script lang="ts">
  import Icon from "../lib/Icon.svelte";
  import { api, base, download } from "../lib/api";
  import { app, t, toast, loadMeta, formatDateTime } from "../lib/state.svelte";
  import { navigate } from "../lib/router.svelte";

  let { name }: { name: string } = $props();
  let data = $state<any>(null);
  let error = $state("");
  let logQ = $state("");
  let month = $state(new Date().toISOString().slice(0, 7));
  let mcpTool = $state("list_resources");
  let mcpResult = $state("");
  let mcpBusy = $state(false);
  let mcpKeys = $state<any[]>([]);
  let keyName = $state("");
  let keyDays = $state(90);
  let keyScopes = $state<Record<string, boolean>>({ "records.read": true, "records.write": false, "pii.read": false, "modules.call": false });
  let createdToken = $state("");
  let keyBusy = $state(false);

  async function loadMcpKeys() {
    if (name !== "mcp") return;
    try {
      const out = await api("/plugins/mcp/keys");
      mcpKeys = out.keys ?? [];
    } catch {
      mcpKeys = [];
    }
  }
  $effect(() => {
    if (name === "mcp") { createdToken = ""; loadMcpKeys(); }
  });
  async function createMcpKey(e: SubmitEvent) {
    e.preventDefault();
    keyBusy = true;
    createdToken = "";
    try {
      const scopes = Object.keys(keyScopes).filter((k) => k !== "pii.read" && keyScopes[k]);
      const out = await api("/plugins/mcp/keys", { method: "POST", json: { name: keyName, scopes, allowPii: keyScopes["pii.read"] === true, expiresInDays: Number(keyDays) || 90 } });
      createdToken = out.token ?? "";
      keyName = "";
      keyScopes["pii.read"] = false;
      await loadMcpKeys();
      toast(t("saved"));
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), true);
    } finally {
      keyBusy = false;
    }
  }
  async function revokeMcpKey(id: string) {
    try {
      await api("/plugins/mcp/keys/" + encodeURIComponent(id), { method: "DELETE" });
      await loadMcpKeys();
      toast(t("revoked"));
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), true);
    }
  }
  let restoringBackup = $state("");
  async function restoreBackup(bname: string) {
    if (!confirm(t("restoreConfirm"))) return;
    restoringBackup = bname;
    try {
      await act("/plugins/backups/" + encodeURIComponent(bname) + "/restore", "POST");
    } finally {
      restoringBackup = "";
    }
  }
  async function runMcpTool() {
    mcpBusy = true;
    try {
      const firstRes = app.resources[0];
      const args = mcpTool === "query_records" && firstRes ? { dataset: firstRes.dataset, collection: firstRes.collection, limit: 5 } : {};
      const out = await api("/plugins/mcp/call", { method: "POST", json: { tool: mcpTool, args } });
      mcpResult = JSON.stringify(out.result, null, 2);
    } catch (e) {
      mcpResult = e instanceof Error ? e.message : String(e);
    } finally {
      mcpBusy = false;
    }
  }
  const plugin = $derived(app.plugins.find((p) => p.name === name));

  async function load() {
    error = "";
    data = null;
    try {
      if (name === "logs") data = await api("/plugins/logs?q=" + encodeURIComponent(logQ));
      else if (name === "calendar") data = await api("/plugins/calendar?month=" + month);
      else if (plugin?.external) data = await api("/plugins/ext/" + name);
      else data = await api("/plugins/" + name);
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
  }
  $effect(() => {
    name; month;
    load();
  });

  async function act(path: string, method = "POST") {
    try {
      await api(path, { method });
      await load();
    } catch (e) {
      toast(e instanceof Error ? e.message : String(e), true);
    }
  }
  async function impersonate(username: string) {
    await api("/plugins/impersonate", { method: "POST", json: { username } });
    await loadMeta();
    navigate("/");
  }
  function shiftMonth(d: number) {
    const [y, m] = month.split("-").map(Number);
    const dt = new Date(Date.UTC(y, m - 1 + d, 1));
    month = dt.toISOString().slice(0, 7);
  }
  const days = $derived.by(() => {
    const [y, m] = month.split("-").map(Number);
    const first = new Date(Date.UTC(y, m - 1, 1));
    const offset = (first.getUTCDay() + 6) % 7;
    const count = new Date(Date.UTC(y, m, 0)).getUTCDate();
    const cells: (number | null)[] = Array(offset).fill(null);
    for (let d = 1; d <= count; d++) cells.push(d);
    return cells;
  });
  function eventsOn(d: number) {
    const key = month + "-" + String(d).padStart(2, "0");
    return (data?.events ?? []).filter((e: any) => String(e.date).startsWith(key));
  }
  const bytes = (n: number) => (n > 1048576 ? (n / 1048576).toFixed(1) + " MB" : (n / 1024).toFixed(1) + " KB");
</script>

<div class="page-head"><h1>{plugin?.label ?? name}</h1></div>
{#if error}
  <div class="card empty" role="alert">{error}</div>
{:else if !data}
  <div class="skeleton"></div>
{:else if name === "queue"}
  <div class="stats">
    <div class="card stat"><span class="muted">Pending</span><span class="value">{data.pending}</span></div>
    <div class="card stat"><span class="muted">Failed</span><span class="value">{(data.failed ?? []).length}</span></div>
  </div>
  <section class="card">
    <div class="table-wrap"><table class="data">
      <thead><tr><th>ID</th><th>Dataset</th><th>Topic</th><th>Attempts</th><th>Error</th><th></th></tr></thead>
      <tbody>
        {#each data.failed ?? [] as j}
          <tr><td><bdi dir="ltr" class="ltr">{j.id}</bdi></td><td><bdi dir="ltr" class="ltr">{j.datasetId}</bdi></td><td>{j.topic}</td><td>{j.attempts}</td><td>{j.lastError}</td><td><button class="sm" onclick={() => act("/plugins/queue/" + j.datasetId + "/" + j.id + "/retry")}>{t("retry")}</button></td></tr>
        {:else}<tr><td colspan="6" class="empty">{t("empty")}</td></tr>{/each}
      </tbody>
    </table></div>
  </section>
{:else if name === "health"}
  <section class="card"><div class="card-body checks">
    {#each data.checks as c}
      <div class="check-row"><span class="dot {c.status}"></span><strong>{c.name}</strong><span class="muted">{c.detail}</span></div>
    {/each}
  </div></section>
  <div class="stats">
    <div class="card stat"><span class="muted">Memory</span><span class="value">{bytes(data.memory)}</span></div>
    <div class="card stat"><span class="muted">Uptime</span><span class="value">{Math.floor(data.uptime / 60)} min</span></div>
    <div class="card stat"><span class="muted">Go</span><span class="value" style="font-size: 18px">{data.go}</span></div>
    <div class="card stat"><span class="muted">Build</span><span class="value" style="font-size: 18px">{data.version}</span></div>
  </div>
{:else if name === "logs"}
  <div class="toolbar card">
    <div class="search"><Icon name="search" /><input type="search" placeholder={t("search")} bind:value={logQ} onchange={load} /></div>
  </div>
  <section class="card"><div class="table-wrap"><table class="data">
    <thead><tr><th>Time</th><th>Level</th><th>Message</th></tr></thead>
    <tbody>
      {#each data.logs ?? [] as l}
        <tr><td class="muted">{formatDateTime(l.at, app.locale)}</td><td><span class={["badge", { danger: l.level === "error" }]}>{l.level}</span></td><td>{l.message}</td></tr>
      {:else}<tr><td colspan="3" class="empty">{t("empty")}</td></tr>{/each}
    </tbody>
  </table></div></section>
{:else if name === "backups"}
  <div class="row"><button class="primary" onclick={() => act("/plugins/backups")}><Icon name="database" />Backup now</button></div>
  <section class="card"><div class="table-wrap"><table class="data">
    <thead><tr><th>Name</th><th>Created</th><th>Size</th><th>Kind</th><th></th></tr></thead>
    <tbody>
      {#each data.backups ?? [] as b}
        <tr><td>{b.name}</td><td>{formatDateTime(b.createdAt, app.locale)}</td><td>{bytes(b.size)}</td><td>{b.kind}</td>
          <td class="row"><button class="sm" onclick={() => download("/plugins/backups/" + b.name, b.name)}>{t("download")}</button><button class="sm danger" aria-busy={restoringBackup === b.name ? "true" : undefined} disabled={restoringBackup !== ""} onclick={() => restoreBackup(b.name)}>{restoringBackup === b.name ? t("restoring") : t("restore")}</button><button class="sm danger" onclick={() => act("/plugins/backups/" + b.name, "DELETE")}>{t("delete")}</button></td></tr>
      {:else}<tr><td colspan="5" class="empty">{t("empty")}</td></tr>{/each}
    </tbody>
  </table></div></section>
{:else if name === "impersonate"}
  <section class="card"><div class="table-wrap"><table class="data">
    <thead><tr><th>{t("username")}</th><th>Name</th><th>{t("role")}</th><th></th></tr></thead>
    <tbody>
      {#each data.users ?? [] as u}
        <tr><td>{u.username}</td><td>{u.name}</td><td><span class="badge">{u.role}</span></td><td>{#if u.username !== app.me?.user.username}<button class="sm" onclick={() => impersonate(u.username)}>{t("signInAs")}</button>{/if}</td></tr>
      {/each}
    </tbody>
  </table></div></section>
{:else if name === "calendar"}
  <div class="row">
    <button class="icon" aria-label={t("previous")} onclick={() => shiftMonth(-1)}><Icon name="chevron-left" /></button>
    <strong>{month}</strong>
    <button class="icon" aria-label={t("next")} onclick={() => shiftMonth(1)}><Icon name="chevron-right" /></button>
  </div>
  <section class="card"><div class="card-body calendar">
    {#each days as d}
      <div class="day">
        {#if d}<strong>{d}</strong>
          {#each eventsOn(d) as e}<a href={base + "/r/" + e.resource + "/" + e.id}>{e.label}</a>{/each}
        {/if}
      </div>
    {/each}
  </div></section>
{:else if name === "mcp"}
  <section class="card"><div class="card-body stack">
    <p style="margin: 0">{data.note}</p>
    <dl class="detail-grid" style="margin: 0">
      <div class="detail-item"><dt>Endpoint</dt><dd><code dir="ltr" class="ltr">{data.endpoint}</code></dd></div>
      <div class="detail-item"><dt>Transport</dt><dd>{data.transport}</dd></div>
    </dl>
    <div class="row">{#each data.resources ?? [] as r}<span class="badge">{r}</span>{/each}</div>
    {#if data.moduleTools?.length}<div class="row">{#each data.moduleTools as m}<span class="badge">{m}</span>{/each}</div>{/if}
    <div class="row">
      <select style="width: auto" bind:value={mcpTool}>
        <option value="list_resources">list_resources</option>
        <option value="query_records">query_records</option>
      </select>
      <button class="primary" disabled={mcpBusy} onclick={runMcpTool}><Icon name="sparkles" />Run RBAC tool</button>
    </div>
    {#if mcpResult}<pre style="margin: 0; padding: 12px; background: var(--muted); border-radius: var(--radius); overflow: auto; max-height: 280px">{mcpResult}</pre>{/if}
  </div></section>
  <section class="card">
    <div class="card-head"><h2>{t("apiKeys")}</h2><span class="badge">{mcpKeys.length}</span></div>
    <div class="card-body stack">
      {#if createdToken}
        <div class="card" role="status" style="padding: 12px; background: var(--muted)">
          <strong>{t("keyCreatedOnce")}</strong>
          <div class="row" style="margin-top: 8px">
            <code dir="ltr" class="ltr" style="word-break: break-all">{createdToken}</code>
            <button class="sm" type="button" onclick={() => { navigator.clipboard?.writeText(createdToken); toast(t("copiedKey")); }}>{t("copyKey")}</button>
          </div>
        </div>
      {/if}
      <form class="row" style="flex-wrap: wrap; gap: 8px" onsubmit={createMcpKey}>
        <input placeholder={t("keyName")} bind:value={keyName} required style="min-width: 180px; width: auto" />
        <input type="number" min="1" max="365" bind:value={keyDays} aria-label={t("expiresInDays")} style="width: 84px" />
        {#each ["records.read", "records.write", "pii.read", "modules.call"] as sc}
          <label class="row" style="gap: 4px"><input type="checkbox" bind:checked={keyScopes[sc]} /><span>{sc}</span></label>
        {/each}
        <button class="primary" type="submit" disabled={keyBusy}>{t("createKey")}</button>
      </form>
      <div class="table-wrap"><table class="data">
        <thead><tr><th>{t("keyName")}</th><th>{t("keyPrefix")}</th><th>{t("scopes")}</th><th>{t("expires")}</th><th></th></tr></thead>
        <tbody>
          {#each mcpKeys as k}
            <tr>
              <td>{k.name}</td>
              <td><code dir="ltr" class="ltr">{k.prefix ? k.prefix + "…" : "…" + k.ending}</code></td>
              <td>{#each k.scopes ?? [] as sc}<span class="badge">{sc}</span> {/each}</td>
              <td class="muted">{formatDateTime(k.expiresAt, app.locale)}</td>
              <td>{#if k.revokedAt}<span class="badge danger">{t("revoked")}</span>{:else}<button class="sm danger" type="button" onclick={() => revokeMcpKey(k.id)}>{t("revoke")}</button>{/if}</td>
            </tr>
          {:else}<tr><td colspan="5" class="empty">{t("empty")}</td></tr>{/each}
        </tbody>
      </table></div>
    </div>
  </section>
{:else if data}
  <section class="card"><div class="card-body">
    <pre style="margin: 0; overflow: auto">{JSON.stringify(data, null, 2)}</pre>
  </div></section>
{/if}
