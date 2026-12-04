// The "/" landing decision, extracted so the core register module can lazy()
// it — keeping registration side-effect free (no auth/hook module is evaluated
// until this route actually renders, mirroring the lazy tab bodies).
//
// Rendered as a route element, so it sees the AuthProvider mounted by
// RootLayout.
//
// boom-93f.1.5 — "/" used to be a two-way fork (logged in ? /app : /login).
// The onboarding flow is now the public homepage, so the anonymous arm forks
// again on the server kill switch:
//
//   logged in                        -> /app         (unchanged)
//   anonymous, onboarding allowed    -> /onboarding   (NEW default)
//   anonymous, onboarding vetoed     -> /login        (the pre-flag behavior)
//
// The vetoed arm is deliberately byte-identical to what every anonymous
// visitor got before this change, which is what makes the kill switch a real
// revert and not just a cosmetic flag. /login is still registered and still
// directly reachable — returning users are NOT routed through onboarding, and
// the welcome step carries a "Sign in" link for anyone who lands there anyway.
import { Navigate } from "react-router";
import { Spinner } from "@thebranchdriftcatalyst/catalyst-ui/ui/spinner";

import { useAuth } from "@shared/features/auth/useAuth";
import { useOnboardingAllowed } from "@shared/features/onboarding/betaRegistration";

export function RootRedirect() {
  const { isLoggedIn, bootstrapping } = useAuth();
  const { allowed, isLoading } = useOnboardingAllowed();

  // Two independent bootstraps gate this decision, and they are waited on
  // independently on purpose: a LOGGED-IN user goes to /app regardless of the
  // public config, so making them block on that fetch would add latency to the
  // common path for a value their branch never reads. Only the anonymous arm
  // needs the config — and it must wait, because usePublicConfig serves an
  // optimistic "allowed" default while loading, which would otherwise flash
  // /onboarding on an instance that has the switch off.
  if (bootstrapping || (!isLoggedIn && isLoading)) {
    return (
      <div className="flex h-screen items-center justify-center">
        <Spinner />
      </div>
    );
  }
  if (isLoggedIn) return <Navigate to="/app" replace />;
  return <Navigate to={allowed ? "/onboarding" : "/login"} replace />;
}
