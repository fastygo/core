export interface SocialProvider {
  name: string;
  label: string;
}

export interface AuthUser {
  id: string;
  username: string;
  name: string;
  role: string;
  email?: string;
  twoFactorEnabled?: boolean;
  emailVerified?: boolean;
}

/** Returned by /api/auth/me and successful sign-in. Hosts may add fields. */
export interface AuthSession {
  user: AuthUser;
  csrf: string;
}

export type TwoFactorRequired = { twoFactorRequired: true };
export type LoginResult = AuthSession | TwoFactorRequired;

export interface AuthOptions {
  password: string[];
  redirect: boolean;
  dev: boolean;
  remember: boolean;
  twoFactor: boolean;
  passwordReset: boolean;
  social: SocialProvider[];
}

export type LoginInput =
  | { username: string; email?: never; password: string; remember?: boolean }
  | { email: string; username?: never; password: string; remember?: boolean };

export type TwoFactorChallengeInput =
  | { code: string; recoveryCode?: never }
  | { recoveryCode: string; code?: never };

export type Ok = { ok: true };

export type TwoFactorSetup =
  | { secret: string; otpauthUrl: string; qrSvg: string; enabled?: never }
  | { enabled: true; secret?: never; otpauthUrl?: never; qrSvg?: never };

export interface SocialStatus {
  linked: string;
  label: string;
  providers: SocialProvider[];
}

export class AuthError extends Error {
  readonly status: number;
  readonly code: string;
  readonly fields?: Record<string, string>;

  constructor(status: number, code: string, message: string, fields?: Record<string, string>) {
    super(message);
    this.name = "AuthError";
    this.status = status;
    this.code = code;
    if (fields !== undefined) this.fields = fields;
  }
}

export type AuthFetch = (input: string, init?: RequestInit) => Promise<Response>;

export interface AuthClientOptions {
  /** Mount prefix, for example "/admin", or "" when mounted at the root. */
  base: string;
  getCsrf: () => string;
  setCsrf: (token: string) => void;
  /** Active tenant ID (or getter) sent as X-Adminity-Tenant on non-exempt unsafe requests. */
  tenant?: string | (() => string | null | undefined);
  fetch?: AuthFetch;
  /** Called for 401 responses outside /api/auth/, which report sign-in failures themselves. */
  onUnauthenticated?: (error: AuthError) => void;
  /** Confirm the password. Resolve to true to retry the original request once. */
  onPasswordConfirmationRequired?: (error: AuthError) => boolean | Promise<boolean>;
}

type RecordValue = Record<string, unknown>;

function isRecord(value: unknown): value is RecordValue {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function normalizeError(res: Response, data: unknown): AuthError {
  const error = isRecord(data) && isRecord(data.error) ? data.error : {};
  const code = typeof error.code === "string" && error.code !== "" ? error.code : "error";
  const message =
    typeof error.message === "string" && error.message !== ""
      ? error.message
      : res.statusText || "HTTP " + res.status;
  let fields: Record<string, string> | undefined;
  if (isRecord(error.fields)) {
    fields = {};
    for (const [key, value] of Object.entries(error.fields)) {
      if (typeof value === "string") fields[key] = value;
    }
  }
  return new AuthError(res.status, code, message, fields);
}

const TENANT_HEADER_EXEMPT_PATHS = new Set([
  "/auth/login",
  "/auth/logout",
  "/auth/two-factor-challenge",
  "/auth/forgot-password",
  "/auth/reset-password",
]);

const CSRF_ROTATING_PATHS = new Set([
  "/profile/two-factor/confirm",
  "/profile/two-factor/disable",
]);

export function createAuthClient(options: AuthClientOptions) {
  const base = options.base.replace(/\/+$/, "");
  const send: AuthFetch = options.fetch ?? ((input, init) => globalThis.fetch(input, init));
  let pendingConfirmation: Promise<boolean> | null = null;
  let confirmationRevision = 0;

  function confirm(error: AuthError): Promise<boolean> {
    if (!pendingConfirmation) {
      const callback = options.onPasswordConfirmationRequired!;
      pendingConfirmation = Promise.resolve()
        .then(() => callback(error))
        .then((confirmed) => {
          if (confirmed) confirmationRevision++;
          return confirmed;
        })
        .finally(() => {
          pendingConfirmation = null;
        });
    }
    return pendingConfirmation;
  }

  async function transmit<T>(method: "GET" | "POST", path: string, body?: unknown): Promise<T> {
    const headers = new Headers();
    const init: RequestInit = { method, headers, credentials: "same-origin" };
    if (method !== "GET") {
      headers.set("X-CSRF-Token", options.getCsrf());
      if (!TENANT_HEADER_EXEMPT_PATHS.has(path)) {
        const tenantId = typeof options.tenant === "function" ? options.tenant() : options.tenant;
        if (tenantId) headers.set("X-Adminity-Tenant", tenantId);
      }
    }
    if (body !== undefined) {
      headers.set("Content-Type", "application/json");
      init.body = JSON.stringify(body);
    }

    let res: Response;
    let text: string;
    try {
      res = await send(base + "/api" + path, init);
      text = await res.text();
    } catch (cause) {
      const error = new AuthError(
        0,
        "network_error",
        cause instanceof Error ? cause.message : String(cause),
      );
      error.cause = cause;
      throw error;
    }

    let data: unknown;
    let parsed = true;
    try {
      data = text === "" ? undefined : JSON.parse(text);
    } catch {
      parsed = false;
    }

    if (!res.ok) {
      const error = normalizeError(res, data);
      if (res.status === 401 && !path.startsWith("/auth/")) options.onUnauthenticated?.(error);
      throw error;
    }
    if (!parsed || !isRecord(data)) {
      throw new AuthError(res.status, "invalid_response", "The server returned an invalid JSON response.");
    }
    if (typeof data.csrf === "string" && data.csrf !== "") {
      options.setCsrf(data.csrf);
    } else if (method === "POST" && CSRF_ROTATING_PATHS.has(path)) {
      // Older servers rotate the token without returning it.
      await transmit<AuthSession>("GET", "/auth/me");
    }
    return data as T;
  }

  async function request<T>(method: "GET" | "POST", path: string, body?: unknown): Promise<T> {
    const session = options.getCsrf();
    const revision = confirmationRevision;
    try {
      return await transmit<T>(method, path, body);
    } catch (error) {
      if (
        !(error instanceof AuthError) ||
        error.code !== "password_confirmation_required" ||
        !options.onPasswordConfirmationRequired ||
        path.startsWith("/auth/")
      ) {
        throw error;
      }
      if (session !== options.getCsrf()) throw error;
      if (revision === confirmationRevision) {
        if (!(await confirm(error))) throw error;
      }
      if (session !== options.getCsrf()) throw error;
      return transmit<T>(method, path, body);
    }
  }

  const get = <T>(path: string) => request<T>("GET", path);
  const post = <T>(path: string, body?: unknown) => request<T>("POST", path, body);

  return {
    options: () => get<AuthOptions>("/auth/options"),
    login: (input: LoginInput) => post<LoginResult>("/auth/login", input),
    async logout(): Promise<Ok> {
      const result = await post<Ok>("/auth/logout");
      options.setCsrf("");
      return result;
    },
    me: () => get<AuthSession>("/auth/me"),
    twoFactorChallenge: (input: TwoFactorChallengeInput) =>
      post<AuthSession>("/auth/two-factor-challenge", input),
    forgotPassword: (input: { email: string }) =>
      post<{ ok: true; message: string }>("/auth/forgot-password", input),
    resetPassword: (input: { token: string; email: string; password: string }) =>
      post<Ok>("/auth/reset-password", input),
    confirmPassword: (input: { password: string }) =>
      post<{ confirmed: true; expiresAt: string }>("/auth/confirm", input),
    changePassword: (input: { currentPassword: string; newPassword: string }) =>
      post<{ ok: true; csrf: string }>("/profile/password", input),
    changeEmail: (input: { currentPassword: string; email: string }) =>
      post<{ ok: true; email: string }>("/profile/email", input),
    enableTwoFactor: () => post<TwoFactorSetup>("/profile/two-factor/enable"),
    confirmTwoFactor: (input: { code: string }) =>
      post<{ ok: true; recoveryCodes: string[]; csrf?: string }>("/profile/two-factor/confirm", input),
    disableTwoFactor: () => post<Ok & { csrf?: string }>("/profile/two-factor/disable"),
    regenerateRecoveryCodes: () =>
      post<{ recoveryCodes: string[] }>("/profile/two-factor/recovery-codes"),
    /** Browser navigation URL for signing in with a social provider. */
    socialLoginUrl: (provider: string) =>
      base + "/api/auth/social/" + encodeURIComponent(provider) + "/redirect",
    socialStatus: () => get<SocialStatus>("/profile/social"),
    /** Returns the provider URL to which the browser must navigate. */
    connectSocial: (provider: string) =>
      post<{ url: string }>("/profile/social/" + encodeURIComponent(provider) + "/connect"),
    disconnectSocial: () =>
      post<{ ok: true; linked: "" }>("/profile/social/disconnect"),
  };
}

export type AuthClient = ReturnType<typeof createAuthClient>;
