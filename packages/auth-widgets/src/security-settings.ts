// The account security controller lives in its own module, separate from headless.ts.
// headless.ts is part of the panel's initial bundle through the login screen, so a
// controller imported from there by the lazily loaded profile screen would be moved
// into the initial bundle. Keep this controller in sync with any copy exported by headless.

import { AuthError, type AuthClient } from "./client";
import type {
  AsyncCallback,
  Controller,
  ControllerStatus,
  OperationState,
} from "./headless";

function operation<T extends OperationState>(state: T, status: ControllerStatus, error?: unknown): T {
  if (status !== "error") return { ...state, status, error: null, fields: {} };
  const err = toError(error);
  return {
    ...state,
    status,
    error: { code: err.code, message: err.message, status: err.status },
    fields: { ...(err.fields ?? {}) },
  };
}

function toError(error: unknown): AuthError {
  if (error instanceof AuthError) return error;
  return new AuthError(0, "error", error instanceof Error ? error.message : String(error));
}

function mismatch(): AuthError {
  return new AuthError(0, "passwords_mismatch", "Passwords do not match.", {
    confirmPassword: "Passwords do not match.",
  });
}

function initialOperation(): OperationState {
  return { status: "idle", error: null, fields: {} };
}

function freeze<T>(value: T): T {
  if (value && typeof value === "object" && !Object.isFrozen(value)) {
    for (const child of Object.values(value)) freeze(child);
    Object.freeze(value);
  }
  return value;
}

function createStore<S extends object>(initial: S) {
  let state = freeze(structuredClone(initial));
  const listeners = new Set<(state: S) => void>();
  return {
    getState: () => state,
    subscribe(listener: (state: S) => void) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    set(next: S) {
      state = freeze(structuredClone(next));
      for (const listener of [...listeners]) listener(state);
    },
  };
}

type Store<S extends object> = ReturnType<typeof createStore<S>>;

export type SecuritySection = "password" | "email" | "twoFactor";

export interface SecuritySettingsState extends OperationState {
  action: SecurityAction | null;
  sections: Record<SecuritySection, OperationState>;
  email: string;
  twoFactorEnabled: boolean;
  setup: { secret: string; qrSvg: string; otpauthUrl: string } | null;
  recoveryCodes: string[];
}

export type SecurityAction =
  | "changePassword"
  | "changeEmail"
  | "enableTwoFactor"
  | "confirmTwoFactor"
  | "disableTwoFactor"
  | "regenerateRecoveryCodes";

export function createSecuritySettingsController(
  client: Pick<
    AuthClient,
    | "changePassword"
    | "changeEmail"
    | "enableTwoFactor"
    | "confirmTwoFactor"
    | "disableTwoFactor"
    | "regenerateRecoveryCodes"
  >,
  settings: {
    email?: string;
    twoFactorEnabled?: boolean;
    onEmailChanged?: AsyncCallback<[email: string]>;
  } = {},
) {
  const store = createStore<SecuritySettingsState>({
    ...initialOperation(),
    action: null,
    sections: {
      password: initialOperation(),
      email: initialOperation(),
      twoFactor: initialOperation(),
    },
    email: settings.email ?? "",
    twoFactorEnabled: settings.twoFactorEnabled ?? false,
    setup: null,
    recoveryCodes: [],
  });
  let revision = 0;

  function update(section: SecuritySection, action: SecurityAction, status: ControllerStatus, error?: unknown, primary = true) {
    const current = store.getState();
    const sectionState = operation(initialOperation(), status, error);
    const next = {
      ...current,
      sections: { ...current.sections, [section]: sectionState },
    };
    store.set(primary ? { ...next, ...sectionState, action } : next);
  }

  async function run(
    section: SecuritySection,
    action: SecurityAction,
    work: () => Promise<void>,
  ): Promise<boolean> {
    const currentRevision = ++revision;
    update(section, action, "submitting");
    try {
      await work();
      update(section, action, "success", undefined, currentRevision === revision);
      return true;
    } catch (error) {
      update(section, action, "error", error, currentRevision === revision);
      return false;
    }
  }

  function patch(values: Partial<SecuritySettingsState>) {
    store.set({ ...store.getState(), ...values });
  }

  return {
    ...publicStore(store),

    /** Initialize from the host's profile response. */
    initialize(values: { email?: string; twoFactorEnabled?: boolean }) {
      patch({
        email: values.email ?? store.getState().email,
        twoFactorEnabled: values.twoFactorEnabled ?? store.getState().twoFactorEnabled,
      });
    },

    async changePassword(input: {
      currentPassword: string;
      newPassword: string;
      confirmPassword: string;
    }): Promise<boolean> {
      if (input.newPassword !== input.confirmPassword) {
        ++revision;
        update("password", "changePassword", "error", mismatch());
        return false;
      }
      return run("password", "changePassword", async () => {
        await client.changePassword({
          currentPassword: input.currentPassword,
          newPassword: input.newPassword,
        });
      });
    },

    changeEmail(input: { currentPassword: string; email: string }): Promise<boolean> {
      return run("email", "changeEmail", async () => {
        const email = input.email.trim();
        await client.changeEmail({ currentPassword: input.currentPassword, email });
        patch({ email });
        await settings.onEmailChanged?.(email);
      });
    },

    enableTwoFactor(): Promise<boolean> {
      patch({ recoveryCodes: [] });
      return run("twoFactor", "enableTwoFactor", async () => {
        const out = await client.enableTwoFactor();
        if (out.enabled) {
          patch({ twoFactorEnabled: true, setup: null });
        } else {
          patch({ setup: { secret: out.secret, qrSvg: out.qrSvg, otpauthUrl: out.otpauthUrl ?? "" } });
        }
      });
    },

    confirmTwoFactor(input: { code: string }): Promise<boolean> {
      return run("twoFactor", "confirmTwoFactor", async () => {
        const out = await client.confirmTwoFactor({ code: input.code.trim() });
        patch({ twoFactorEnabled: true, setup: null, recoveryCodes: [...(out.recoveryCodes ?? [])] });
      });
    },

    disableTwoFactor(): Promise<boolean> {
      return run("twoFactor", "disableTwoFactor", async () => {
        await client.disableTwoFactor();
        patch({ twoFactorEnabled: false, setup: null, recoveryCodes: [] });
      });
    },

    regenerateRecoveryCodes(): Promise<boolean> {
      return run("twoFactor", "regenerateRecoveryCodes", async () => {
        const out = await client.regenerateRecoveryCodes();
        patch({ recoveryCodes: [...(out.recoveryCodes ?? [])] });
      });
    },

    clearRecoveryCodes() {
      patch({ recoveryCodes: [] });
    },
  };
}

function publicStore<S extends object>(store: Store<S>): Controller<S> {
  return { getState: store.getState, subscribe: store.subscribe };
}
