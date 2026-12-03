// Onboarding.test.tsx — boom-93f.1.3: the flow is now reachable TWO ways, and
// the component's entry gate has to tell them apart.
//
// The headline regression this guards is a redirect LOOP. Before the homepage
// promotion the component bounced to "/" whenever the beta flag was unset; now
// "/" sends an allowed anonymous visitor straight back here, so that same
// bounce ping-pongs forever and the homepage never renders. The first test
// below reproduces exactly that symptom.
//
// usePublicConfig + useAuth are mocked so the four inputs (logged-in,
// bootstrapping, server switch, stored preview flag) are driven directly;
// useBetaRegistration and useOnboardingAllowed run for real.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router";
import { ThemeProvider } from "@thebranchdriftcatalyst/catalyst-ui/contexts/Theme";
import type { PublicConfig } from "@shared/types/meta";

let auth: { isLoggedIn: boolean; bootstrapping: boolean; register: () => void };
vi.mock("@shared/features/auth/useAuth", () => ({
  useAuth: () => auth,
}));

let cfg: { config: PublicConfig; isLoading: boolean };
vi.mock("@shared/lib/usePublicConfig", () => ({
  usePublicConfig: () => cfg,
}));

import { Onboarding } from "./Onboarding";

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

const STORAGE_KEY = "boomtime:beta:user_registration";

/**
 * Mounts /onboarding with a sentinel at "/" — the one place the component's
 * gate can send you. Seeing BOUNCED_TO_ROOT means the gate declined to render.
 */
function renderOnboarding() {
  return render(
    <ThemeProvider>
      <MemoryRouter initialEntries={["/onboarding"]}>
        <Routes>
          <Route path="/onboarding" element={<Onboarding />} />
          <Route path="/" element={<div>BOUNCED_TO_ROOT</div>} />
        </Routes>
      </MemoryRouter>
    </ThemeProvider>,
  );
}

const welcomeHeading = () =>
  screen.queryByRole("heading", { name: /Welcome to Boomtime/i });

beforeEach(() => {
  sessionStorage.clear();
  auth = { isLoggedIn: false, bootstrapping: false, register: vi.fn() };
  cfg = { config: { ...BASE, beta_flags: {} }, isLoading: false };
});
afterEach(() => sessionStorage.clear());

describe("Onboarding — entry gate", () => {
  it("RENDERS for an anonymous visitor with no preview flag (no bounce loop)", async () => {
    // The loop reproducer: "/" routes an allowed anonymous visitor here, so
    // bouncing back to "/" would ricochet between the two forever.
    cfg.config.beta_flags = { user_registration: true };
    renderOnboarding();
    await waitFor(() => expect(welcomeHeading()).toBeInTheDocument());
    expect(screen.queryByText("BOUNCED_TO_ROOT")).not.toBeInTheDocument();
  });

  it("bounces an anonymous visitor to '/' when the server VETOES onboarding", async () => {
    // Kill switch off must be byte-identical to the pre-promotion behavior,
    // where RootRedirect then forwards to /login.
    cfg.config.beta_flags = { user_registration: false };
    renderOnboarding();
    await waitFor(() =>
      expect(screen.getByText("BOUNCED_TO_ROOT")).toBeInTheDocument(),
    );
    expect(welcomeHeading()).not.toBeInTheDocument();
  });

  it("bounces a LOGGED-IN user to '/' when the preview flag is not set", async () => {
    // Existing users are not herded through signup; RootRedirect sends them
    // on to /app.
    auth = { isLoggedIn: true, bootstrapping: false, register: vi.fn() };
    renderOnboarding();
    await waitFor(() =>
      expect(screen.getByText("BOUNCED_TO_ROOT")).toBeInTheDocument(),
    );
    expect(welcomeHeading()).not.toBeInTheDocument();
  });

  it("RENDERS for a logged-in user when the preview flag IS set", async () => {
    auth = { isLoggedIn: true, bootstrapping: false, register: vi.fn() };
    sessionStorage.setItem(STORAGE_KEY, "1");
    renderOnboarding();
    await waitFor(() => expect(welcomeHeading()).toBeInTheDocument());
  });

  it("renders neither the flow nor a redirect while auth is bootstrapping", () => {
    // Rendering early would show a logged-in user the whole signup form for a
    // paint, because isLoggedIn is still false mid-bootstrap.
    auth = { isLoggedIn: false, bootstrapping: true, register: vi.fn() };
    renderOnboarding();
    expect(welcomeHeading()).not.toBeInTheDocument();
    expect(screen.queryByText("BOUNCED_TO_ROOT")).not.toBeInTheDocument();
  });
});

describe("Onboarding — preview banner", () => {
  it("is ABSENT on the anonymous homepage (this is the real signup, not a preview)", async () => {
    renderOnboarding();
    await waitFor(() => expect(welcomeHeading()).toBeInTheDocument());
    expect(screen.queryByText(/Beta preview/i)).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Exit preview/i }),
    ).not.toBeInTheDocument();
  });

  it("is PRESENT for a logged-in user walking the preview", async () => {
    auth = { isLoggedIn: true, bootstrapping: false, register: vi.fn() };
    sessionStorage.setItem(STORAGE_KEY, "1");
    renderOnboarding();
    await waitFor(() =>
      expect(screen.getByText(/Beta preview/i)).toBeInTheDocument(),
    );
    expect(
      screen.getByRole("button", { name: /Exit preview/i }),
    ).toBeInTheDocument();
  });
});

describe("Onboarding — welcome step", () => {
  it("offers a returning user a link to /login", async () => {
    // Required by the promotion: "/" no longer lands anyone on /login, so
    // without this an existing user has no visible way to sign in.
    renderOnboarding();
    await waitFor(() => expect(welcomeHeading()).toBeInTheDocument());
    expect(screen.getByRole("link", { name: /Sign in/i })).toHaveAttribute(
      "href",
      "/login",
    );
  });
});

describe("Onboarding — signup step, OIDC branch", () => {
  /**
   * Walks welcome -> why -> demo -> signup. Clicking through rather than
   * rendering SignupStep directly keeps the test honest about what a visitor
   * actually reaches: the step is only meaningful at the end of the flow, and
   * exporting an internal just to shortcut here would test a different thing.
   */
  async function advanceToSignup() {
    const user = userEvent.setup();
    await waitFor(() => expect(welcomeHeading()).toBeInTheDocument());
    await user.click(screen.getByRole("button", { name: /Take the tour/i }));
    await user.click(
      screen.getByRole("button", { name: /See what you can do/i }),
    );
    await user.click(
      screen.getByRole("button", { name: /Create your account/i }),
    );
    await waitFor(() =>
      expect(
        screen.getByRole("heading", { name: /Create your account/i }),
      ).toBeInTheDocument(),
    );
  }

  it("offers the IdP ENROLLMENT url when the server advertises one", async () => {
    cfg.config.oidc_enabled = true;
    cfg.config.oidc_enrollment_url =
      "https://auth.example.test/if/flow/boomtime-enrollment/";
    renderOnboarding();
    await advanceToSignup();

    // Assert the DESTINATION, not merely that a CTA rendered. A CTA that
    // exists but points at the login start is exactly the bug being fixed, so
    // a presence-only assertion would stay green through it.
    expect(
      screen.getByRole("link", { name: /Create an account with Authentik/i }),
    ).toHaveAttribute(
      "href",
      "https://auth.example.test/if/flow/boomtime-enrollment/",
    );
    // The returning-user escape hatch points at the LOGIN start, which is a
    // different endpoint from enrollment — conflating them is the bug this
    // whole branch exists to fix.
    expect(
      screen.getByRole("link", { name: /Sign in with Authentik/i }),
    ).toHaveAttribute("href", "/auth/login/oidc?return_to=/app");
  });

  it("says self-signup is unavailable when NO enrollment url is advertised", async () => {
    // The regression: prod is oidc with autoprovision off, so the old
    // unconditional "Continue with Authentik" CTA sent a new person on a round
    // trip that could only end in a 403.
    cfg.config.oidc_enabled = true;
    cfg.config.oidc_enrollment_url = "";
    renderOnboarding();
    await advanceToSignup();

    expect(screen.getByText(/doesn't offer self-signup/i)).toBeInTheDocument();
    expect(
      screen.queryByRole("link", {
        name: /Create an account with Authentik/i,
      }),
    ).not.toBeInTheDocument();
    // Existing IdP users still get in.
    expect(
      screen.getByRole("link", { name: /Sign in with Authentik/i }),
    ).toHaveAttribute("href", "/auth/login/oidc?return_to=/app");
  });

  it("shows the LOCAL register form when the provider is local", async () => {
    // Unchanged path — an enrollment URL must not leak into a local instance.
    cfg.config.oidc_enabled = false;
    cfg.config.registration_enabled = true;
    cfg.config.oidc_enrollment_url = "";
    renderOnboarding();
    await advanceToSignup();

    expect(screen.getByLabelText(/^Username$/i)).toBeInTheDocument();
    expect(
      screen.queryByRole("link", {
        name: /Create an account with Authentik/i,
      }),
    ).not.toBeInTheDocument();
  });
});
