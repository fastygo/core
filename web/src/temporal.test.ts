import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { render, fireEvent, cleanup, waitFor } from "@testing-library/svelte";
import Form from "./components/Form.svelte";
import Cell from "./components/Cell.svelte";
import { toLocalInput, fromLocalInput, saveDateTime } from "./lib/temporal";
import { formatMoneyTotal } from "./lib/money";
import { app } from "./lib/state.svelte";
import type { Field, Row } from "./lib/api";

const field = (name: string, type: string, control: string, column = control): Field =>
  ({ name, label: name, type, control, column, required: false, pii: false, sortable: true });

const resource = {
  dataset: "sales", collection: "activities", label: "Activities", singular: "Activity", icon: "database", titleField: "body",
  fields: [field("body", "string", "text"), field("dueAt", "string", "date"), field("occurredAt", "string", "datetime")],
};
let record: Row;
let saved: any[];

const env = (globalThis as any).process;
const oldTZ = env?.env?.TZ;

beforeEach(() => {
  cleanup();
  if (env?.env) env.env.TZ = "Europe/Moscow";
  saved = [];
  record = { id: "a1", version: 1, createdAt: "2026-12-30T04:35:00Z", updatedAt: "2026-12-30T04:35:00Z",
    data: { body: "Call", dueAt: "2026-12-28", occurredAt: "2026-12-30T04:35:00Z" } } as Row;
  window.scrollTo = () => {};
  vi.stubGlobal("fetch", vi.fn(async (_url: string, init: RequestInit = {}) => {
    if (init.method === "PATCH" || init.method === "POST") {
      const body = JSON.parse(String(init.body));
      saved.push(body.data);
      record = { ...record, version: record.version + 1, data: { ...record.data, ...body.data } };
      return new Response(JSON.stringify({ id: record.id }), { status: 200, headers: { "Content-Type": "application/json" } });
    }
    return new Response(JSON.stringify({ resource, record, records: [record], options: [] }), { status: 200, headers: { "Content-Type": "application/json" } });
  }));
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  if (env?.env) {
    if (oldTZ === undefined) delete env.env.TZ;
    else env.env.TZ = oldTZ;
  }
});

async function openForm() {
  const view = render(Form, { props: { dataset: "sales", collection: "activities", id: "a1" } });
  await waitFor(() => { if (!view.container.querySelector("#in-dueAt")) throw new Error("form not loaded"); });
  return view.container;
}

describe("date and datetime presentation", () => {
  it("uses a date input and shows no time for date-only fields", async () => {
    const c = await openForm();
    const due = c.querySelector("#in-dueAt") as HTMLInputElement;
    expect(due.type).toBe("date");
    expect(due.value).toBe("2026-12-28");
    await fireEvent.submit(c.querySelector("form")!);
    await waitFor(() => expect(saved.length).toBe(1));
    expect(saved[0].dueAt).toBe("2026-12-28");
    cleanup();

    for (const column of ["date", "datetime"]) {
      const cell = render(Cell, { props: { row: record, field: field("dueAt", "string", column), dataset: "sales" } });
      expect(cell.container.textContent?.trim()).toBe(new Date(2026, 11, 28).toLocaleDateString(undefined));
      cleanup();
    }
  });

  it("shows stored UTC in the profile time zone and saves UTC ISO", async () => {
    app.timezone = "Europe/Moscow";
    const c = await openForm();
    const input = c.querySelector("#in-occurredAt") as HTMLInputElement;
    expect(input.type).toBe("datetime-local");
    const d = new Date("2026-12-30T04:35:00Z");
    const local = new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
    expect(input.value).toBe(local);
    expect(d.getTimezoneOffset()).toBe(-180);
    expect(input.value).toBe("2026-12-30T07:35");

    await fireEvent.submit(c.querySelector("form")!);
    await waitFor(() => expect(saved.length).toBe(1));
    expect(saved[0].occurredAt).toBe("2026-12-30T04:35:00Z");
    cleanup();

    const c2 = await openForm();
    const input2 = c2.querySelector("#in-occurredAt") as HTMLInputElement;
    await fireEvent.input(input2, { target: { value: "2027-01-01T01:15" } });
    await fireEvent.submit(c2.querySelector("form")!);
    await waitFor(() => expect(saved.length).toBe(2));
    expect(saved[1].occurredAt).toBe(new Date(2027, 0, 1, 1, 15).toISOString().replace(".000Z", "Z"));
    expect(saved[1].occurredAt).toMatch(/Z$/);
    cleanup();

    const c3 = await openForm();
    expect((c3.querySelector("#in-occurredAt") as HTMLInputElement).value).toBe("2027-01-01T01:15");
    cleanup();
    app.timezone = "UTC";
  });

  it("round-trips offsets, empty values and seconds", () => {
    for (const v of ["2026-12-30T04:35:00Z", "2026-12-31T23:59:00Z", "2026-06-01T00:00:00Z"]) {
      expect(fromLocalInput(toLocalInput(v))).toBe(v);
    }
    expect(toLocalInput("2026-12-30T07:35:00+03:00")).toBe(toLocalInput("2026-12-30T04:35:00Z"));
    expect(toLocalInput("")).toBe("");
    expect(fromLocalInput("")).toBe("");
    const precise = "2026-12-30T04:35:42Z";
    expect(saveDateTime(toLocalInput(precise), precise)).toBe(precise);
  });

  it("formats currency totals", () => {
    expect(formatMoneyTotal(43200, { USD: 43200 }, "number", "en-US")).toBe("$43,200.00");
    expect(formatMoneyTotal(300, { USD: 100, EUR: 200 }, "number", "en-US")).toBe("€200.00 + $100.00");
    expect(formatMoneyTotal(1250, { USD: 1250 }, "money", "en-US")).toBe("$12.50");
  });
});

describe("profile time zone conversion", () => {
  it("round-trips through a non-browser zone", () => {
    expect(toLocalInput("2026-12-30T04:35:00Z", "America/New_York")).toBe("2026-12-29T23:35");
    expect(fromLocalInput("2026-12-29T23:35", "America/New_York")).toBe("2026-12-30T04:35:00Z");
    expect(saveDateTime("2026-12-29T23:35", "2026-12-30T04:35:00Z", "America/New_York")).toBe("2026-12-30T04:35:00Z");
  });
});

describe("Entity v3 date and time field types", () => {
  it("keeps wall-clock datetime fields and saves timestamp fields in UTC", async () => {
    app.timezone = "Europe/Moscow";
    const originalFields = resource.fields;
    resource.fields = [
      field("meeting", "datetime", "datetime"),
      field("publishedAt", "timestamp", "datetime"),
      field("price", "decimal", "decimal", "number"),
    ];
    record.data = { meeting: "2026-12-30T07:35", publishedAt: "2026-12-30T04:35:00Z", price: "12.50" };
    try {
      const view = render(Form, { props: { dataset: "sales", collection: "activities", id: "a1" } });
      const c = view.container;
      await waitFor(() => { if (!c.querySelector("#in-meeting")) throw new Error("form not loaded"); });
      expect((c.querySelector("#in-meeting") as HTMLInputElement).value).toBe("2026-12-30T07:35");
      expect((c.querySelector("#in-publishedAt") as HTMLInputElement).value).toBe("2026-12-30T07:35");
      await fireEvent.input(c.querySelector("#in-meeting")!, { target: { value: "2027-01-01T01:15" } });
      await fireEvent.input(c.querySelector("#in-publishedAt")!, { target: { value: "2027-01-01T01:15:20.250" } });
      await fireEvent.submit(c.querySelector("form")!);
      await waitFor(() => expect(saved.length).toBe(1));
      expect(saved[0]).toEqual({ meeting: "2027-01-01T01:15", publishedAt: "2026-12-31T22:15:20Z", price: "12.50" });
    } finally {
      resource.fields = originalFields;
      app.timezone = "UTC";
    }
  });

  it("prefills creation defaults", async () => {
    const originalFields = resource.fields;
    resource.fields = [
      { ...field("body", "string", "text"), hasDefault: true, default: "New activity" },
      { ...field("active", "boolean", "toggle"), hasDefault: true, default: true },
      { ...field("meeting", "datetime", "datetime"), hasDefault: true, default: "2026-12-30T07:35" },
    ];
    try {
      const view = render(Form, { props: { dataset: "sales", collection: "activities" } });
      const c = view.container;
      await waitFor(() => { if (!c.querySelector("#in-body")) throw new Error("form not loaded"); });
      expect((c.querySelector("#in-body") as HTMLInputElement).value).toBe("New activity");
      expect((c.querySelector("#in-meeting") as HTMLInputElement).value).toBe("2026-12-30T07:35");
      await fireEvent.submit(c.querySelector("form")!);
      await waitFor(() => expect(saved.length).toBe(1));
      expect(saved[0]).toEqual({ body: "New activity", active: true, meeting: "2026-12-30T07:35" });
    } finally {
      resource.fields = originalFields;
    }
  });
});
