import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, fireEvent } from "@testing-library/svelte";
import IdleGuard from "./components/IdleGuard.svelte";

describe("IdleGuard", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it("shows idle warning dialog before session timeout and clears on Stay signed in", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({ ok: true }), { status: 200 })));
    const { container } = render(IdleGuard, { props: { timeoutSeconds: 10 } });
    expect(container.querySelector('[role="dialog"]')).toBeNull();

    await vi.advanceTimersByTimeAsync(6500);
    const dialog = container.querySelector('[role="dialog"]');
    expect(dialog).not.toBeNull();

    const stayBtn = dialog!.querySelector("button.primary") as HTMLButtonElement;
    await fireEvent.click(stayBtn);
    expect(container.querySelector('[role="dialog"]')).toBeNull();
  });
});
