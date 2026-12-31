import { ApiError } from "./api";
import { t } from "./state.svelte";

export type SocialProvider = { name: string; label: string };
export type SocialStatus = { linked: string; label: string; providers: SocialProvider[] };

const errors = new Map<string, string>([
  ["social_different_provider", "socialErrDifferentProvider"],
  ["social_email_taken", "socialErrEmailTaken"],
  ["social_email_not_verified", "socialErrEmailNotVerified"],
  ["social_profile", "socialErrProfile"],
  ["social_email_required", "socialErrEmailRequired"],
  ["social_registration_disabled", "socialErrRegistrationDisabled"],
  ["social_already_linked", "socialErrAlreadyLinked"],
  ["social_identity_in_use", "socialErrIdentityInUse"],
  ["social_unlink_no_password", "socialErrUnlinkNoPassword"],
  ["social_callback_mode", "socialErrCallbackMode"],
  ["password_confirmation_required", "socialErrPasswordNotConfirmed"],
  ["social_unauthenticated", "socialErrNotAuthenticated"],
  ["social_no_session", "socialErrNoSession"],
  ["social_not_configured", "socialErrNotConfigured"],
  ["social_denied", "socialErrDenied"],
  ["social_invalid_state", "socialErrInvalidState"],
  ["social_impersonation", "socialErrImpersonation"],
  ["social_no_tenant", "socialErrNoTenant"],
  ["two_factor_not_stored", "socialErrTwoFactorNotStored"],
  ["email_verification_not_stored", "socialErrEmailVerificationNotStored"],
  ["dev_seed_in_production", "socialErrDevSeedInProduction"],
  ["token_not_found", "socialErrTokenNotFound"],
  ["social_failed", "socialErrFailed"],
]);

export function socialText(key: string, provider = ""): string {
  return t(key).replace("{provider}", provider);
}

export function socialError(code: string): string {
  return t(errors.get(code) ?? "socialErrFailed");
}

export function socialException(e: unknown): string {
  if (e instanceof ApiError) return e.message && !errors.has(e.code) ? e.message : socialError(e.code);
  return t("socialErrFailed");
}
