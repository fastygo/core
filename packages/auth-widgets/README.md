# @fastygo/auth-widgets

Private, unpublished package. It provides the framework-independent TypeScript client
`@fastygo/auth-widgets/client` for the session-based JSON API of `github.com/fastygo/auth` handlers, and
`@fastygo/auth-widgets/headless` controllers built on that client. The panel does not import this package yet.

```ts
import { AuthError, createAuthClient } from "@fastygo/auth-widgets/client";

let csrf = "";
const auth = createAuthClient({
  base: "/admin",
  getCsrf: () => csrf,
  setCsrf: (token) => { csrf = token; },
  tenant: () => activeTenantId,
  onUnauthenticated: () => { /* show sign-in */ },
  onPasswordConfirmationRequired: async () => {
    // Ask for the password and call auth.confirmPassword({ password }).
    return false;
  },
});

const result = await auth.login({ username: "ann", password: "..." });
if ("twoFactorRequired" in result) {
  await auth.twoFactorChallenge({ code: "123456" });
}
```

`base` is the mount prefix: requests go to `<base>/api/...`. Use `""` when the handlers are mounted at the root.
`fetch` can be replaced, for example in tests. The host owns the CSRF storage through `getCsrf` and `setCsrf`.

## Methods

| Method | Endpoint |
| --- | --- |
| `options()` | `GET /api/auth/options` |
| `login({ username or email, password, remember? })` | `POST /api/auth/login` |
| `logout()` | `POST /api/auth/logout` |
| `me()` | `GET /api/auth/me` |
| `twoFactorChallenge({ code } or { recoveryCode })` | `POST /api/auth/two-factor-challenge` |
| `forgotPassword({ email })` | `POST /api/auth/forgot-password` |
| `resetPassword({ token, email, password })` | `POST /api/auth/reset-password` |
| `confirmPassword({ password })` | `POST /api/auth/confirm` |
| `changePassword({ currentPassword, newPassword })` | `POST /api/profile/password` |
| `changeEmail({ currentPassword, email })` | `POST /api/profile/email` |
| `enableTwoFactor()` | `POST /api/profile/two-factor/enable` |
| `confirmTwoFactor({ code })` | `POST /api/profile/two-factor/confirm` |
| `disableTwoFactor()` | `POST /api/profile/two-factor/disable` |
| `regenerateRecoveryCodes()` | `POST /api/profile/two-factor/recovery-codes` |
| `socialLoginUrl(provider)` | Returns the URL for `GET /api/auth/social/{provider}/redirect` |
| `socialStatus()` | `GET /api/profile/social` |
| `connectSocial(provider)` | `POST /api/profile/social/{provider}/connect` |
| `disconnectSocial()` | `POST /api/profile/social/disconnect` |

The browser must navigate to `socialLoginUrl(provider)` and to the `url` returned by `connectSocial(provider)`; these
provider redirects are not fetched by the client.

## Behavior

- Requests use `credentials: "same-origin"`. Every non-GET request sends `X-CSRF-Token`.
- `tenant` is optional: `string | (() => string | null | undefined)`. Use the ID of the tenant that the host displays.
  A getter is read for each request that needs the header. Every non-GET request except the
  allowlisted auth endpoints (`login`, `logout`, `two-factor-challenge`, `forgot-password`, `reset-password`) sends
  `X-Adminity-Tenant` when a non-empty tenant value is available. Without one, the client adds no tenant header.
  `createConfirmableAuthClient` forwards `tenant` to both the client and password confirmation.
- On a multi-tenant AdminitY server, hosts other than the AdminitY panel must pass `tenant`, or inject
  `X-Adminity-Tenant` through `options.fetch`, for account-writing calls: password confirmation, password and email
  changes, two-factor settings, and connecting or disconnecting social accounts. A missing or mismatched header makes the
  server respond with 409. The client throws an `AuthError` with `code: "tenant_changed"` and does not retry; reload the
  host for the current tenant.
- To inject the header yourself, copy `init.headers` into a new `Headers` object, set `X-Adminity-Tenant` for account
  writes, and pass the result to `fetch` with the remaining options.
- Successful sign-in, `me()`, password-change, and two-factor confirmation and disabling responses update the stored CSRF
  token when they contain a non-empty `csrf`. If an older server omits it after confirming or disabling two-factor
  authentication, the client calls `me()` once before resolving. Successful logout clears it.
- A `password_confirmation_required` response outside `/api/auth/` calls `onPasswordConfirmationRequired`. If the callback
  returns `true`, the request is retried once. Concurrent requests share one callback. If the callback cancels, or the
  CSRF token changed while it was pending, the original error is thrown.
- `onUnauthenticated` is called for 401 responses outside `/api/auth/`, matching the panel. Sign-in failures under
  `/api/auth/` are only thrown.
- Failures throw `AuthError` with `status`, `code`, `message`, and optional `fields`. Network failures have status `0` and
  code `network_error`.

## Tests

```sh
bun run --cwd packages/auth-widgets test
```

## Headless controllers

Every controller provides `getState()`, which returns an immutable snapshot, and `subscribe(listener)`, which returns
an unsubscribe function. Subscribers are called after each change. Each state has `status`
(`idle`, `submitting`, `success`, or `error`), `error` (`code`, `message`, HTTP `status`), and `fields` copied from
`AuthError.fields`. Form data is passed to actions; user passwords are not stored in controller state.

| Controller | Actions |
| --- | --- |
| `createLoginController(client, options?)` | `loadOptions()`, `login(input)`, `verifyTwoFactor(input)`, `setUseRecovery(boolean)`, `forgotPassword(input)`, `resetPassword(input)`, `setView(view)`, `syncRoute(route)`, `socialLoginUrl(provider)` |
| `createTwoFactorChallengeController(client, callbacks?)` | `verify({ code })`, `verify({ recoveryCode })`, `verify(code)`, `setUseRecovery(boolean)`, `reset()` |
| `createForgotPasswordController(client)` | `submit({ email })`, `reset()` |
| `createResetPasswordController(client, options?)` | `submit({ token?, email?, password, confirmPassword })`, `setRoute(route)` |
| `createPasswordConfirmationController(client or getter)` | `prompt()`, `submit({ password })`, `cancel()`, `wait()`, `dispose()`, `withConfirmation(work)` |
| `createSocialAccountsController(client, options?)` | `load()`, `connect(provider)`, `disconnect()` |
| `createSecuritySettingsController(client, options?)` | `initialize(profile)`, `changePassword(input)`, `changeEmail(input)`, `enableTwoFactor()`, `confirmTwoFactor({ code })`, `disableTwoFactor()`, `regenerateRecoveryCodes()`, `clearRecoveryCodes()` |

Actions store failures in controller state and return `false`, except social `connect(provider)`, which returns the URL
for browser navigation or `null`. Login returns `true` only when sign-in is complete; if a second factor is required,
`view` becomes `two-factor`. Pass `onAuthenticated` to reload host data before sign-in reports success.
Controllers do not navigate or access the DOM.

Connect password confirmation to the client's retry hook with `createConfirmableAuthClient`:

```ts
import { createConfirmableAuthClient, createSecuritySettingsController } from "@fastygo/auth-widgets/headless";

const { client, confirmation } = createConfirmableAuthClient({
  base: "/admin",
  getCsrf: () => csrf,
  setCsrf: (token) => { csrf = token; },
  tenant: () => activeTenantId,
});

// Render the dialog when confirmation.getState().open is true, then call
// confirmation.submit({ password }) or confirmation.cancel().
const security = createSecuritySettingsController(client);
await security.disableTwoFactor();
```

Alternatively, construct `createPasswordConfirmationController(() => client)` and pass its `prompt` function as
`createAuthClient`'s `onPasswordConfirmationRequired`. Do not also wrap such a client in `withConfirmation`; that helper
is for requests whose client does not already handle confirmation.
