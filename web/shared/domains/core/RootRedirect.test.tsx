// RootRedirect.test.tsx — boom-93f.1.3: "/" is now a THREE-way landing
// decision, not two. Onboarding became the public homepage, so an anonymous
// visitor goes to /onboarding instead of /login, unless the server kill switch
// (config/public beta_flags.user_registration) vetoes it.
//
// Non-tautological on purpose: these assert the DESTINATION ROUTE that actually
// rendered, via sentinel elements mounted at /app, /login and /onboarding — not
// the value of the hook the component reads. Swapping either arm of the fork, or
// dropping the loading guard, turns these red.
//
// usePublicConfig is mocked (not useOnboardingAllowed) so the real
// single-owner hook is the thing under test rather than a stub of it.
import { beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router";
import { ThemeProvider } from "@thebranchdriftcatalyst/catalyst-ui/contexts/Theme";
import type { PublicConfig } from "@shared/types/meta";

let auth: { isLoggedIn: boolean; bootstrapping: boolean };
vi.mock("@shared/features/auth/useAuth", () => ({
  useAuth: () => auth,
}));

let cfg: { config: PublicConfig; isLoading: boolean };
vi.mock("@shared/lib/usePublicConfig", () => ({
  usePublicConfig: () => cfg,
}));

import { RootRedirect } from "./RootRedirect";

const BASE: PublicConfig = {
  registration_enabled: true,
  auth_provider: "local",
  oidc_enabled: false,
  billing_enabled: false,
  beta_flags: {},
  github_connect_enabled: false,
  books_enabled: false,
  oidc_enrollment_url: "",
};

/** Mounts "/" with sentinels at every possible destination. */
function renderRoot() {
  return render(
    <ThemeProvider>
      <MemoryRouter initialEntries={["/"]}>
        <Routes>
          <Route path="/" element={<RootRedirect />} />
          <Route path="/app" element={<div>AT_APP</div>} />
          <Route path="/login" element={<div>AT_LOGIN</div>} />
          <Route path="/onboarding" element={<div>AT_ONBOARDING</div>} />
        </Routes>
      </MemoryRouter>
    </ThemeProvider>,
  );
}

function expectLanded(where: "AT_APP" | "AT_LOGIN" | "AT_ONBOARDING") {
  expect(screen.getByText(where)).toBeInTheDocument();
}
function expectLandedNowhere() {
  for (const s of ["AT_APP", "AT_LOGIN", "AT_ONBOARDING"]) {
    expect(screen.queryByText(s), s).not.toBeInTheDocument();
  }
}

beforeEach(() => {
  auth = { isLoggedIn: false, bootstrapping: false };
  cfg = { config: { ...BASE, beta_flags: {} }, isLoading: false };
});

describe("RootRedirect — the '/' landing fork", () => {
  it("sends a LOGGED-IN user to /app", () => {
    auth = { isLoggedIn: true, bootstrapping: false };
    renderRoot();
    expectLanded("AT_APP");
  });

  it("sends an ANONYMOUS visitor to /onboarding — the new homepage", () => {
    cfg.config.beta_flags = { user_registration: true };
    renderRoot();
    expectLanded("AT_ONBOARDING");
  });

  it("treats an UNKNOWN flag as allowed (server advertises no beta_flags)", () => {
    cfg.config.beta_flags = {};
    renderRoot();
    expectLanded("AT_ONBOARDING");
  });

  it("falls back to /login when the server VETOES onboarding — the pre-promotion landing", () => {
    cfg.config.beta_flags = { user_registration: false };
    renderRoot();
    expectLanded("AT_LOGIN");
  });

  it("does NOT redirect an anonymous visitor while the public config is still loading", () => {
    // The guard that matters: usePublicConfig serves an optimistic "allowed"
    // default in flight, so acting now would flash /onboarding on an instance
    // that has the switch off.
    cfg = { config: { ...BASE, beta_flags: {} }, isLoading: true };
    renderRoot();
    expectLandedNowhere();
  });

  it("sends a logged-in user to /app WITHOUT waiting on the public config", () => {
    // Their branch never reads the flag, so blocking would only add latency.
    auth = { isLoggedIn: true, bootstrapping: false };
    cfg = { config: { ...BASE, beta_flags: {} }, isLoading: true };
    renderRoot();
    expectLanded("AT_APP");
  });

  it("does not redirect anywhere while auth is still bootstrapping", () => {
    auth = { isLoggedIn: false, bootstrapping: true };
    renderRoot();
    expectLandedNowhere();
  });
});
