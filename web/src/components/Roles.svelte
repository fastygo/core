<script lang="ts">
  import { api, ApiError, staleNoticeKey } from "../lib/api";
  import { app, t, toast } from "../lib/state.svelte";

  type Role = { name: string; label: string; grants: Record<string, string[]>; etag?: string };
  let roles = $state<Role[]>([]);
  let resources = $state<string[]>([]);
  let operations = $state<string[]>([]);
  let users = $state<{ username: string; name: string; role: string; roles?: string[]; etag?: string }[]>([]);
  let plugins = $state<string[]>([]);
  let current = $state<string>("");
  let newRole = $state("");
  let error = $state("");
  let canManageRoles = $state(false);

  // A stale roles page must not overwrite a concurrent change: reload and say why.
  function staleConflict(e: unknown): boolean {
    if (!(e instanceof ApiError) || e.status !== 409 || e.code !== "version_conflict") return false;
    try { sessionStorage.setItem(staleNoticeKey, "staleChangeReload"); } catch {}
    window.location.reload();
    return true;
  }

  async function load() {
    try {
      const d = await api("/roles");
      roles = d.roles ?? [];
      resources = d.resources ?? [];
      operations = d.operations ?? [];
      users = d.users ?? [];
      plugins = d.plugins ?? [];
      canManageRoles = d.canManageRoles ?? (app.me?.can?.ops?.includes("roles") ?? false);
      if (!current || !roles.find((r) => r.name === current)) current = roles[0]?.name ?? "";
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
  }
  $effect(() => { load(); });
  const role = $derived(roles.find((r) => r.name === current));

  function has(r: Role, key: string, op: string) {
    const g = [...(r.grants[key] ?? []), ...(r.grants["*"] ?? [])];
    return g.includes(op) || g.includes("*");
  }
  async function toggle(key: string, op: string) {
    if (!canManageRoles || !role || role.name === "admin" || role.name === "ops") return;
    const grants: Record<string, string[]> = {};
    for (const k of [...resources, ...plugins.map((p) => "plugin:" + p)]) {
      const ops = k.startsWith("plugin:") ? ["read"] : operations;
      grants[k] = ops.filter((o) => has(role, k, o));
    }
    const set = new Set(grants[key] ?? []);
    if (set.has(op)) set.delete(op); else set.add(op);
    grants[key] = [...set];
    try {
      await api("/roles/" + role.name, { method: "PUT", json: { label: role.label, grants }, headers: role.etag ? { "If-Match": '"' + role.etag + '"' } : {} });
      toast(t("saved"));
      await load();
    } catch (e) {
      if (staleConflict(e)) return;
      toast(e instanceof Error ? e.message : String(e), true);
    }
  }
  async function add() {
    if (!newRole) return;
    try {
      await api("/roles/" + newRole, { method: "PUT", json: { label: newRole, grants: { "*": ["read"] } } });
      current = newRole;
      newRole = "";
      await load();
    } catch (e) {
      toast(e instanceof Error ? e.message : String(e), true);
    }
  }
  function userRoles(u: { role: string; roles?: string[] }): string[] {
    if (u.roles?.length) return u.roles;
    return u.role ? u.role.split(",").map((s) => s.trim()).filter(Boolean) : [];
  }
  async function toggleUserRole(u: { username: string; name: string; role: string; roles?: string[]; etag?: string }, rName: string) {
    const cur = userRoles(u);
    const next = cur.includes(rName) ? cur.filter((x) => x !== rName) : [...cur, rName];
    if (!next.length) return;
    try {
      await api("/users/" + u.username, { method: "PUT", json: { name: u.name, roles: next }, headers: u.etag ? { "If-Match": '"' + u.etag + '"' } : {} });
      toast(t("saved"));
      await load();
    } catch (e) {
      if (staleConflict(e)) return;
      toast(e instanceof Error ? e.message : String(e), true);
    }
  }
</script>

<div class="page-head"><h1>{canManageRoles ? t("roles") : t("members")}</h1></div>
{#if error}<div class="card empty" role="alert">{error}</div>{/if}
{#if canManageRoles}
  <div class="row" role="tablist">
    {#each roles as r}
      <button role="tab" aria-selected={current === r.name} class={{ primary: current === r.name }} onclick={() => (current = r.name)}>{r.label}</button>
    {/each}
    <input style="width: 160px" placeholder={t("addRole")} aria-label={t("addRole")} bind:value={newRole} />
    <button onclick={add}>{t("addRole")}</button>
  </div>
  {#if role}
    <section class="card matrix">
      <table class="data">
        <thead><tr><th>{t("resources")}</th>{#each operations as op}<th>{op}</th>{/each}</tr></thead>
        <tbody>
          {#each resources as k}
            <tr><td>{k}</td>{#each operations as op}<td><input type="checkbox" aria-label={role.name + " " + k + " " + op} checked={has(role, k, op)} disabled={role.name === "admin" || role.name === "ops"} onchange={() => toggle(k, op)} /></td>{/each}</tr>
          {/each}
          {#each plugins as p}
            <tr><td>{t("plugins")}: {p}</td><td><input type="checkbox" aria-label={role.name + " plugin " + p} checked={has(role, "plugin:" + p, "read")} disabled={role.name === "admin" || role.name === "ops"} onchange={() => toggle("plugin:" + p, "read")} /></td><td colspan={operations.length - 1}></td></tr>
          {/each}
        </tbody>
      </table>
    </section>
  {/if}
{:else}
  <p class="muted">{t("orgMembersHint")}</p>
{/if}
<section class="card">
  <div class="card-head"><h2>{t("users")}</h2></div>
  <table class="data">
    <thead><tr><th>{t("username")}</th><th>Name</th><th>{t("role")}</th></tr></thead>
    <tbody>
      {#each users as u}
        <tr><td>{u.username}</td><td>{u.name}</td><td><div class="row" style="gap: 10px; flex-wrap: wrap">{#each roles as r}<label class="row" style="gap: 4px"><input type="checkbox" checked={userRoles(u).includes(r.name)} onchange={() => toggleUserRole(u, r.name)} /><span>{r.label}</span></label>{/each}</div></td></tr>
      {/each}
    </tbody>
  </table>
</section>
