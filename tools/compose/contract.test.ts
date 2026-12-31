import { afterEach, expect, test } from "bun:test";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { compileManifestScreens, validateGeneratedScreens, validateSpecAgainstContract, type PanelContract } from "./svelte-emitter";

const contract: PanelContract = {
  version: 1,
  resources: [{ dataset: "shop", collection: "orders", fields: [{ name: "status" }] }],
  actions: [],
  routes: [
    { method: "GET", path: "/admin/api/resources/{dataset}/{collection}/records", operationId: "get_api_resources_dataset_collection_records" },
    { method: "POST", path: "/admin/api/resources/{dataset}/{collection}/bulk", operationId: "post_api_resources_dataset_collection_bulk" },
  ],
};
let dir = "";
afterEach(() => { if (dir) rmSync(dir, { recursive: true, force: true }); dir = ""; });

const detail = () => ({
  specVersion: 2, kind: "screen", id: "orders", route: "/r/shop/orders/:id",
  data: { orders: { operation: "get_api_resources_dataset_collection_records", params: { dataset: { $: "shop.dataset" }, collection: "orders", "filter.status": "new" } } },
  actions: { remove: { type: "api", operation: "post_api_resources_dataset_collection_bulk", params: { dataset: "shop", collection: "orders", action: "delete" } } },
  view: { use: "Text", text: "Orders" },
});

function setup(specs: any[], c: any = contract) {
  dir = mkdtempSync(join(tmpdir(), "contract-test-"));
  const mod = join(dir, "design", "modules", "shop");
  mkdirSync(mod, { recursive: true });
  const screens = specs.map((s, i) => {
    const rel = "design/modules/shop/screen" + i + ".json";
    writeFileSync(join(dir, rel), JSON.stringify(s));
    return rel;
  });
  writeFileSync(join(mod, "manifest.json"), JSON.stringify({ screens }));
  const cp = join(dir, "contract.json");
  writeFileSync(cp, JSON.stringify(c));
  return { manifest: join(mod, "manifest.json"), out: join(dir, "generated"), cp };
}

test("generated detail and list screens are read back and checked against the contract", () => {
  const list = {
    specVersion: 2, kind: "screen", id: "order-list", route: "/r/shop/orders",
    data: { orders: { operation: "get_api_resources_dataset_collection_records" } },
    view: { use: "Table" },
  };
  const board = { ...detail(), id: "board", route: "/r/shop/board", customRoute: true };
  const f = setup([detail(), list, board]);
  const res = compileManifestScreens(f.manifest, f.out, false, f.cp);
  const files = res.files.filter((n) => n.endsWith(".svelte"));
  expect(validateGeneratedScreens(f.out, files, contract, ["/r/shop/board"])).toEqual([]);
  expect(compileManifestScreens(f.manifest, f.out, true, f.cp).diffs).toEqual([]);

  const p = join(f.out, "OrdersScreen.svelte");
  writeFileSync(p, readFileSync(p, "utf8").replaceAll('"collection": "orders"', '"collection": "missing"'));
  expect(validateGeneratedScreens(f.out, files, contract, ["/r/shop/board"]).join("\n")).toContain("shop/missing");

  const q = join(f.out, "OrderListScreen.svelte");
  writeFileSync(q, readFileSync(q, "utf8").replace('routeParams.collection || "orders"', 'routeParams.collection || "missing"'));
  expect(validateGeneratedScreens(f.out, files, contract, ["/r/shop/board"]).join("\n")).toContain("OrderListScreen.svelte");
});

test("resource parameters, filters and actions that differ from the contract fail", () => {
  const s: any = detail();
  s.data.orders.params.collection = "missing";
  expect(validateSpecAgainstContract(s, contract).join("\n")).toContain("shop/missing");

  const filter: any = detail();
  filter.data.orders.params = { ...filter.data.orders.params, "filter.unknown": "x" } as any;
  expect(validateSpecAgainstContract(filter, contract).join("\n")).toContain('unknown field "unknown"');

  const action: any = detail();
  action.actions.remove.params.action = "unknown";
  expect(validateSpecAgainstContract(action, contract).join("\n")).toContain("unknown bulk action");

  expect(validateSpecAgainstContract({ ...detail(), route: "/r/shop/board" }, contract).join("\n")).toContain("shop/board");
  expect(validateSpecAgainstContract(detail(), { ...contract, resources: [], routes: [] }).length).toBeGreaterThan(0);
});

test("build fails on an invalid contract or a mismatched screen", () => {
  const bad: any = detail();
  bad.actions.remove.operation = "post_api_missing";
  const f = setup([bad]);
  const build = () => Bun.spawnSync(["bun", join(import.meta.dir, "cli.ts"), "build", "--manifest", f.manifest, "--out", join(dir, "dist"), "--generated", f.out, "--contract", f.cp]);
  const first = build();
  expect(first.exitCode).not.toBe(0);
  expect(first.stderr.toString()).toContain("post_api_missing");

  writeFileSync(f.cp, JSON.stringify({ version: 1 }));
  const second = build();
  expect(second.exitCode).not.toBe(0);
  expect(second.stderr.toString()).toContain("Invalid panel contract");
});
