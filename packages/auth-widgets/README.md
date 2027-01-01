# @fastygo/auth-widgets

Private, unpublished package. It currently provides only the framework-independent TypeScript client
`@fastygo/auth-widgets/client` for the session-based JSON API of `github.com/fastygo/auth` handlers. The panel does not
import this package yet.

```ts
import { AuthError, createAuthClient } from "@fastygo/auth-widgets/client";

let csrf = "";
const auth = createAuthClient({
  base: "/admin",
  getCsrf: () => csrf,
  setCsrf: (token) => { csrf = token; },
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
- Successful sign-in, `me()`, and password-change responses update the stored CSRF token when they contain a non-empty
  `csrf`. Successful logout clears it.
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
