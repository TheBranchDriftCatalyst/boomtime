import { useEffect } from "react";
import { useSyncExternalStore } from "react";
import { useSearchParams } from "react-router";
import { usePublicConfig } from "@shared/lib/usePublicConfig";

// Beta user-registration preview flag (boom-93f.1.2).
//
// A global URL param — ?enable_beta_user_registration=true on ANY path —
// forces the new /onboarding flow so we can walk the new registration/
// onboarding UX WHILE STILL LOGGED IN, before it becomes the default. The
// URL is the trigger; sessionStorage is the durable carrier so the flag
// survives navigation within the tab (and clears when the tab closes). This
// mirrors the URL-is-source-of-truth + storage-fallback pattern in
// src/hooks/useTimeRange.ts.
//
// `?enable_beta_user_registration=false` exits the preview. The server can
// also veto the preview instance-wide via /api/v1/config/public
// beta_flags.user_registration=false (an ops kill switch).
//
// boom-93f.1.3 — the flow is no longer preview-only: an ANONYMOUS visitor now
// lands on /onboarding from "/" as the default homepage (see RootRedirect).
// That promotion did NOT delete anything here. The URL flag kept exactly one
// remaining job — forcing an ALREADY-LOGGED-IN user into the flow so the UX
// can be walked without logging out — and the server kill switch grew a second
// one: it now also governs the anonymous homepage. Two consumers reading the
// same server boolean is precisely how they drift, so the read lives in ONE
// place (useOnboardingAllowed) and useBetaRegistration composes it.

const STORAGE_KEY = "boomtime:beta:user_registration";
export const BETA_PARAM = "enable_beta_user_registration";

const listeners = new Set<() => void>();

function readStored(): boolean {
  try {
    return window.sessionStorage.getItem(STORAGE_KEY) === "1";
  } catch {
    return false;
  }
}

function emit() {
  for (const l of listeners) l();
}

export function activateBeta() {
  try {
    window.sessionStorage.setItem(STORAGE_KEY, "1");
  } catch {
    /* storage disabled: preview simply won't persist across nav */
  }
  emit();
}

export function exitBeta() {
  try {
    window.sessionStorage.removeItem(STORAGE_KEY);
  } catch {
    /* ignore */
  }
  emit();
}

function subscribe(cb: () => void): () => void {
  listeners.add(cb);
  return () => listeners.delete(cb);
}

/** Reactive read of the stored preview flag (independent of URL/server gates). */
export function useBetaStored(): boolean {
  return useSyncExternalStore(subscribe, readStored, () => false);
}

export interface BetaRegistration {
  /** True when the preview is active: stored flag set AND server allows it. */
  active: boolean;
  /** Leave the preview (clears the stored flag). */
  exit: () => void;
}

/**
 * Captures the ?enable_beta_user_registration URL param into the durable
 * store, then reports whether the preview is active (stored AND
 * server-allowed). Safe to call from multiple components — the param capture
 * is idempotent and all consumers share one store.
 */
export interface OnboardingAllowed {
  /**
   * Whether the server permits the onboarding flow at all. Only false when the
   * server EXPLICITLY disables it — unknown/loading/standalone defaults to
   * allowed, because a missing config must never crash (or blank) the app on
   * every path, and the flow working before config lands is the friendlier
   * failure mode.
   */
  allowed: boolean;
  /**
   * True while GET /api/v1/config/public is still in flight. Callers that
   * REDIRECT on `allowed` must wait this out rather than act on the optimistic
   * default, or an instance with the kill switch off flashes the onboarding
   * route for one paint before bouncing to /login.
   */
  isLoading: boolean;
}

/**
 * The single read of the server-side onboarding kill switch
 * (/api/v1/config/public beta_flags.user_registration). Consumed by BOTH the
 * anonymous homepage decision (RootRedirect) and the logged-in preview gate
 * (useBetaRegistration below), so there is exactly one place where "does the
 * server allow this flow" is decided.
 */
export function useOnboardingAllowed(): OnboardingAllowed {
  const { config, isLoading } = usePublicConfig();
  return {
    allowed: config?.beta_flags?.user_registration !== false,
    isLoading,
  };
}

export function useBetaRegistration(): BetaRegistration {
  const [params] = useSearchParams();
  const stored = useBetaStored();
  const { allowed: serverAllows } = useOnboardingAllowed();

  useEffect(() => {
    const v = params.get(BETA_PARAM);
    if (v === "true") activateBeta();
    else if (v === "false") exitBeta();
  }, [params]);

  return { active: stored && serverAllows, exit: exitBeta };
}
