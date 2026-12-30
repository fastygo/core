import { describe, it, expect } from "vitest";
import { listFilterFields } from "./lib/filters";
import type { Field } from "./lib/api";

const field = (name: string, extra: Partial<Field> = {}): Field => ({
  name, label: name, type: "string", control: "text", column: "text", required: false, pii: false, sortable: true, ...extra,
});

describe("list filter fields", () => {
  it("uses registered hints and keeps schema order by default", () => {
    const fields = [field("title"), field("category", { filterable: true }), field("status"), field("createdAt")];
    expect(listFilterFields(fields).map((f) => f.name)).toEqual(["category", "status", "createdAt"]);
  });

  it("puts filters with an explicit order first", () => {
    const fields = [
      field("createdAt"),
      field("category", { filterable: true, filterOrder: 1 }),
      field("status", { filterOrder: 0 }),
    ];
    expect(listFilterFields(fields).map((f) => f.name)).toEqual(["status", "category", "createdAt"]);
  });
});
