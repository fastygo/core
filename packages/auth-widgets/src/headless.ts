import {
  AuthError,
  createAuthClient,
  type AuthClient,
  type AuthClientOptions,
  type AuthSession,
  type LoginInput,
  type SocialProvider,
  type SocialStatus,
  type TwoFactorChallengeInput,
} from "./client";

export type ControllerStatus = "idle" | "submitting" | "success" | "error";

export interface ControllerError {
  code: string;
  message: string;
  /** HTTP status; 0 for network errors and local or unexpected errors. */
  status: number;
}

export interface OperationState {
  status: ControllerStatus;
  error: ControllerError | null;
  fields: Record<string, string>;
}

export interface Controller<S> {
  getState(): S;
  /** Called with the new immutable snapshot after each change. Returns an unsubscribe function. */
  subscribe(listener: (state: S) => void): () => void;
}

export type AsyncCallback<A extends unknown[] = []> = (...args: A) => void | Promise<void>;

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

function createRunner<S extends OperationState>(store: Store<S>) {
  return async function run<T>(work: () => Promise<T>): Promise<{ ok: true; value: T } | { ok: false }> {
    store.set(operation(store.getState(), "submitting"));
    try {
      const value = await work();
      store.set(operation(store.getState(), "success"));
      return { ok: true, value };
    } catch (error) {
      store.set(operation(store.getState(), "error", error));
      return { ok: false };
    }
  };
}

/** Translation keys used by the current panel for social authentication errors. */
export const socialErrorTranslationKeys: Readonly<Record<string, string>> = Object.freeze({
  social_different_provider: "socialErrDifferentProvider",
  social_email_taken: "socialErrEmailTaken",
  social_email_not_verified: "socialErrEmailNotVerified",
  social_profile: "socialErrProfile",
  social_email_required: "socialErrEmailRequired",
  social_registration_disabled: "socialErrRegistrationDisabled",
  social_already_linked: "socialErrAlreadyLinked",
  social_identity_in_use: "socialErrIdentityInUse",
  social_unlink_no_password: "socialErrUnlinkNoPassword",
  social_callback_mode: "socialErrCallbackMode",
  password_confirmation_required: "socialErrPasswordNotConfirmed",
  social_unauthenticated: "socialErrNotAuthenticated",
  social_no_session: "socialErrNoSession",
  social_not_configured: "socialErrNotConfigured",
  social_denied: "socialErrDenied",
  social_invalid_state: "socialErrInvalidState",
  social_impersonation: "socialErrImpersonation",
  social_no_tenant: "socialErrNoTenant",
  two_factor_not_stored: "socialErrTwoFactorNotStored",
  email_verification_not_stored: "socialErrEmailVerificationNotStored",
  dev_seed_in_production: "socialErrDevSeedInProduction",
  token_not_found: "socialErrTokenNotFound",
  social_failed: "socialErrFailed",
});

export function socialErrorTranslationKey(error: { code: string; message?: string } | string): string | null {
  const code = typeof error === "string" ? error : error.code;
  if (Object.prototype.hasOwnProperty.call(socialErrorTranslationKeys, code)) {
    return socialErrorTranslationKeys[code]!;
  }
  if (typeof error !== "string" && error.message) return null;
  return "socialErrFailed";
}

function callbackError(code: string): AuthError {
  return new AuthError(0, code, "Social authentication failed.");
}

export type LoginView = "login" | "two-factor" | "forgot" | "reset";

export interface LoginRoute {
  path: string;
  /** Query string, with or without the leading "?". */
  search?: string;
}

export interface LoginOptions {
  dev: boolean;
  passwordEnabled: boolean;
  supportsRemember: boolean;
  supportsReset: boolean;
  social: SocialProvider[];
}

export interface LoginState extends OperationState {
  view: LoginView;
  options: LoginOptions;
  socialError: string;
  resetEmail: string;
  resetToken: string;
  session: AuthSession | null;
  notice: "resetLinkSent" | "passwordResetDone" | null;
  useRecovery: boolean;
}

export interface TwoFactorChallengeState extends OperationState {
  useRecovery: boolean;
  session: AuthSession | null;
}

export interface SessionCallbacks {
  /** Awaited after sign-in, before the controller reports success. The host can reload its metadata here. */
  onAuthenticated?: AsyncCallback<[session: AuthSession]>;
}

export function createTwoFactorChallengeController(
  client: Pick<AuthClient, "twoFactorChallenge">,
  callbacks: SessionCallbacks = {},
) {
  const store = createStore<TwoFactorChallengeState>({
    ...initialOperation(),
    useRecovery: false,
    session: null,
  });
  const run = createRunner(store);

  async function verify(input: string | TwoFactorChallengeInput): Promise<boolean> {
    const state = store.getState();
    const selected =
      typeof input === "string"
        ? state.useRecovery
          ? { recoveryCode: input }
          : { code: input }
        : input;
    const payload: TwoFactorChallengeInput =
      selected.recoveryCode !== undefined
        ? { recoveryCode: selected.recoveryCode.trim() }
        : { code: selected.code!.trim() };
    const result = await run(async () => {
      const session = await client.twoFactorChallenge(payload);
      store.set({ ...store.getState(), session });
      await callbacks.onAuthenticated?.(session);
      return session;
    });
    return result.ok;
  }

  return {
    ...publicStore(store),
    verify,
    setUseRecovery(useRecovery: boolean) {
      store.set(operation({ ...store.getState(), useRecovery }, "idle"));
    },
    reset() {
      store.set({ ...initialOperation(), useRecovery: false, session: null });
    },
  };
}

export interface ForgotPasswordState extends OperationState {}

export function createForgotPasswordController(client: Pick<AuthClient, "forgotPassword">) {
  const store = createStore<ForgotPasswordState>(initialOperation());
  const run = createRunner(store);
  return {
    ...publicStore(store),
    async submit(input: { email: string }): Promise<boolean> {
      return (await run(() => client.forgotPassword({ email: input.email.trim() }))).ok;
    },
    reset() {
      store.set(initialOperation());
    },
  };
}

export interface ResetPasswordInput {
  token?: string;
  email?: string;
  password: string;
  confirmPassword: string;
}

export interface ResetPasswordState extends OperationState {
  token: string;
  email: string;
}

export function createResetPasswordController(
  client: Pick<AuthClient, "resetPassword">,
  options: {
    token?: string;
    email?: string;
    route?: LoginRoute;
    onSuccess?: AsyncCallback;
  } = {},
) {
  const parsed = options.route ? parseResetRoute(options.route) : null;
  const store = createStore<ResetPasswordState>({
    ...initialOperation(),
    token: parsed?.token ?? options.token ?? "",
    email: parsed?.email ?? options.email ?? "",
  });
  const run = createRunner(store);
  return {
    ...publicStore(store),
    setRoute(route: LoginRoute) {
      const next = parseResetRoute(route);
      if (next) store.set({ ...store.getState(), ...next });
    },
    async submit(input: ResetPasswordInput): Promise<boolean> {
      if (input.password !== input.confirmPassword) {
        store.set(operation(store.getState(), "error", mismatch()));
        return false;
      }
      const state = store.getState();
      const result = await run(async () => {
        await client.resetPassword({
          token: input.token ?? state.token,
          email: (input.email ?? state.email).trim(),
          password: input.password,
        });
        await options.onSuccess?.();
      });
      return result.ok;
    },
  };
}

function parseResetRoute(route: LoginRoute): { token: string; email: string } | null {
  if (!route.path.startsWith("/reset-password/")) return null;
  return {
    token: decodeURIComponent(route.path.slice("/reset-password/".length)),
    email: new URLSearchParams(route.search ?? "").get("email") ?? "",
  };
}

/**
 * Combined sign-in screen flow. Standalone controllers above provide the individual recovery and
 * challenge flows.
 */
export function createLoginController(
  client: Pick<
    AuthClient,
    "options" | "login" | "twoFactorChallenge" | "forgotPassword" | "resetPassword" | "socialLoginUrl"
  >,
  settings: SessionCallbacks & { route?: LoginRoute } = {},
) {
  const route = settings.route;
  const parsed = route ? parseResetRoute(route) : null;
  const store = createStore<LoginState>({
    ...initialOperation(),
    view: parsed ? "reset" : route?.path === "/two-factor-challenge" ? "two-factor" : "login",
    options: {
      dev: false,
      passwordEnabled: true,
      supportsRemember: true,
      supportsReset: true,
      social: [],
    },
    socialError: new URLSearchParams(route?.search ?? "").get("socialError") ?? "",
    resetEmail: parsed?.email ?? "",
    resetToken: parsed?.token ?? "",
    session: null,
    notice: null,
    useRecovery: false,
  });
  const run = createRunner(store);
  const patch = (values: Partial<LoginState>) => store.set({ ...store.getState(), ...values });

  return {
    ...publicStore(store),

    async loadOptions(): Promise<void> {
      try {
        const o = await client.options();
        patch({
          options: {
            dev: o.dev,
            passwordEnabled: (o.password ?? []).length > 0,
            supportsRemember: o.remember ?? true,
            supportsReset: o.passwordReset ?? true,
            social: [...(o.social ?? [])],
          },
        });
      } catch {
        // The panel keeps the default options when this request fails.
      }
    },

    async login(input: LoginInput): Promise<boolean> {
      patch({ session: null, notice: null, socialError: "" });
      const payload: LoginInput = { ...input, remember: input.remember ?? false };
      const result = await run(async () => {
        const out = await client.login(payload);
        if (out && "twoFactorRequired" in out && out.twoFactorRequired) {
          patch({ view: "two-factor", useRecovery: false });
          return false;
        }
        const session = out as AuthSession;
        patch({ session });
        await settings.onAuthenticated?.(session);
        return true;
      });
      if (result.ok && !result.value) store.set(operation(store.getState(), "idle"));
      return result.ok && result.value;
    },

    async verifyTwoFactor(input: string | TwoFactorChallengeInput): Promise<boolean> {
      const selected =
        typeof input === "string"
          ? store.getState().useRecovery
            ? { recoveryCode: input }
            : { code: input }
          : input;
      const payload: TwoFactorChallengeInput =
        selected.recoveryCode !== undefined
          ? { recoveryCode: selected.recoveryCode.trim() }
          : { code: selected.code!.trim() };
      return (
        await run(async () => {
          const session = await client.twoFactorChallenge(payload);
          patch({ session });
          await settings.onAuthenticated?.(session);
        })
      ).ok;
    },

    setUseRecovery(useRecovery: boolean) {
      store.set(operation({ ...store.getState(), useRecovery }, "idle"));
    },

    async forgotPassword(input: { email: string }): Promise<boolean> {
      patch({ notice: null });
      const result = await run(async () => {
        await client.forgotPassword({ email: input.email.trim() });
        patch({ notice: "resetLinkSent" });
      });
      return result.ok;
    },

    async resetPassword(input: ResetPasswordInput): Promise<boolean> {
      patch({ notice: null });
      if (input.password !== input.confirmPassword) {
        store.set(operation(store.getState(), "error", mismatch()));
        return false;
      }
      const state = store.getState();
      return (
        await run(async () => {
          await client.resetPassword({
            token: input.token ?? state.resetToken,
            email: (input.email ?? state.resetEmail).trim(),
            password: input.password,
          });
          patch({ view: "login", notice: "passwordResetDone" });
        })
      ).ok;
    },

    setView(view: LoginView) {
      store.set({ ...operation(store.getState(), "idle"), view, notice: null });
    },

    syncRoute(next: LoginRoute) {
      const reset = parseResetRoute(next);
      if (reset) patch({ view: "reset", resetToken: reset.token, resetEmail: reset.email });
      else if (next.path === "/two-factor-challenge") patch({ view: "two-factor" });
    },

    socialLoginUrl: (provider: string) => client.socialLoginUrl(provider),
  };
}

export interface PasswordConfirmationState extends OperationState {
  open: boolean;
  /** Translation key for the confirmation error shown by the panel. */
  errorTranslationKey: "confirmPasswordLimited" | "confirmPasswordInvalid" | "confirmPasswordFailed" | null;
}

/**
 * Password confirmation dialog controller. Use createConfirmableAuthClient to connect it to the
 * client's retry hook, or pass a getter so the client can be created with this controller's callback.
 */
export function createPasswordConfirmationController(
  source:
    | Pick<AuthClient, "confirmPassword">
    | (() => Pick<AuthClient, "confirmPassword">),
) {
  const store = createStore<PasswordConfirmationState>({
    ...initialOperation(),
    open: false,
    errorTranslationKey: null,
  });
  let pending: { resolve: (confirmed: boolean) => void; promise: Promise<boolean> } | null = null;

  function finish(confirmed: boolean) {
    const done = pending;
    pending = null;
    store.set({
      ...operation(store.getState(), confirmed ? "success" : done ? "idle" : store.getState().status),
      open: false,
      errorTranslationKey: null,
    });
    done?.resolve(confirmed);
  }

  function prompt(): Promise<boolean> {
    if (pending) return pending.promise;
    let resolve!: (confirmed: boolean) => void;
    const promise = new Promise<boolean>((r) => {
      resolve = r;
    });
    pending = { resolve, promise };
    store.set({ ...operation(store.getState(), "idle"), open: true, errorTranslationKey: null });
    return promise;
  }

  async function submit(input: { password: string }): Promise<boolean> {
    if (store.getState().status === "submitting" || !input.password) return false;
    const current = pending;
    store.set({ ...operation(store.getState(), "submitting"), errorTranslationKey: null });
    try {
      const client = typeof source === "function" ? source() : source;
      await client.confirmPassword({ password: input.password });
      if (pending !== current) return false;
      finish(true);
      return true;
    } catch (error) {
      if (pending !== current) return false;
      const err = toError(error);
      const errorTranslationKey =
        err.status === 429
          ? "confirmPasswordLimited"
          : err.code === "invalid_credentials"
            ? "confirmPasswordInvalid"
            : "confirmPasswordFailed";
      store.set({ ...operation(store.getState(), "error", error), errorTranslationKey });
      return false;
    }
  }

  function cancel() {
    if (!pending) return;
    finish(false);
  }

  /** Resolves once confirmation succeeds or is cancelled. */
  async function wait(): Promise<boolean> {
    return pending ? pending.promise : false;
  }

  return {
    ...publicStore(store),
    /** Pass this function as createAuthClient's onPasswordConfirmationRequired callback. */
    prompt,
    submit,
    cancel,
    wait,
    dispose: cancel,

    /** Fallback retry helper for hosts whose client does not already retry confirmation errors. */
    async withConfirmation<T>(work: () => Promise<T>): Promise<T> {
      try {
        return await work();
      } catch (error) {
        if (!(error instanceof AuthError) || error.code !== "password_confirmation_required") throw error;
        if (!(await prompt())) throw error;
        return work();
      }
    },
  };
}

export function createConfirmableAuthClient(
  options: Omit<AuthClientOptions, "onPasswordConfirmationRequired">,
) {
  let client: AuthClient;
  const confirmation = createPasswordConfirmationController(() => client);
  client = createAuthClient({ ...options, onPasswordConfirmationRequired: confirmation.prompt });
  return { client, confirmation };
}

export interface SocialAccountsState extends OperationState {
  account: SocialStatus | null;
  availableProviders: SocialProvider[];
  redirectUrl: string | null;
  connectingProvider: string | null;
  notice: "socialLinkSuccess" | "socialUnlinkSuccess" | null;
}

export function createSocialAccountsController(
  client: Pick<AuthClient, "socialStatus" | "connectSocial" | "disconnectSocial">,
  settings: {
    /** Initial query string containing socialError or socialLinked. */
    search?: string;
    onChange?: AsyncCallback<["local"]>;
    /** Host refresh after disconnecting. Its failure is ignored, as in the panel. */
    onDisconnected?: AsyncCallback;
  } = {},
) {
  const query = new URLSearchParams(settings.search ?? "");
  const initialError = query.get("socialError");
  const initial: SocialAccountsState = {
    ...initialOperation(),
    account: null,
    availableProviders: [],
    redirectUrl: null,
    connectingProvider: null,
    notice: query.get("socialLinked") === "1" ? "socialLinkSuccess" : null,
  };
  const store = createStore(initialError ? operation(initial, "error", callbackError(initialError)) : initial);

  function putAccount(account: SocialStatus): SocialAccountsState {
    const copy = { ...account, providers: [...(account.providers ?? [])] };
    return {
      ...store.getState(),
      account: copy,
      availableProviders: copy.linked ? [] : [...copy.providers],
    };
  }

  function start(connectingProvider: string | null = null) {
    store.set({
      ...operation(store.getState(), "submitting"),
      notice: null,
      redirectUrl: null,
      connectingProvider,
    });
  }

  return {
    ...publicStore(store),

    async load(): Promise<boolean> {
      try {
        const account = await client.socialStatus();
        store.set(putAccount(account));
        return true;
      } catch (error) {
        store.set(operation(store.getState(), "error", error));
        return false;
      }
    },

    /** Returns the provider URL. The host must navigate the browser to it. */
    async connect(provider: string): Promise<string | null> {
      start(provider);
      try {
        const out = await client.connectSocial(provider);
        store.set({ ...operation(store.getState(), "success"), redirectUrl: out.url, connectingProvider: null });
        return out.url;
      } catch (error) {
        store.set({ ...operation(store.getState(), "error", error), connectingProvider: null });
        return null;
      }
    },

    async disconnect(): Promise<boolean> {
      start();
      try {
        await client.disconnectSocial();
        const account = store.getState().account;
        const next = account ? putAccount({ ...account, linked: "", label: "" }) : store.getState();
        store.set(next);
        await settings.onChange?.("local");
        store.set({ ...store.getState(), notice: "socialUnlinkSuccess" });
        try {
          await settings.onDisconnected?.();
        } catch {
          // Disconnecting succeeded even if the host could not refresh.
        }
        store.set(operation(store.getState(), "success"));
        return true;
      } catch (error) {
        store.set(operation(store.getState(), "error", error));
        return false;
      }
    },
  };
}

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
