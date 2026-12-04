import { useState } from "react";
import { useForm } from "react-hook-form";
import { Link, Navigate } from "react-router";
import { z } from "zod";
import { Boxes, Download, Github, Layers, Wand2 } from "lucide-react";
import { Button } from "@thebranchdriftcatalyst/catalyst-ui/ui/button";
import { Spinner } from "@thebranchdriftcatalyst/catalyst-ui/ui/spinner";
import { Card, CardContent } from "@thebranchdriftcatalyst/catalyst-ui/ui/card";
import { Input } from "@thebranchdriftcatalyst/catalyst-ui/ui/input";
import { Label } from "@thebranchdriftcatalyst/catalyst-ui/ui/label";
import { useAuth } from "@shared/features/auth/useAuth";
import { usePublicConfig } from "@shared/lib/usePublicConfig";
import {
  useBetaRegistration,
  useOnboardingAllowed,
} from "@shared/features/onboarding/betaRegistration";
import { OnboardingBackdrop } from "@boomtime/features/onboarding/OnboardingBackdrop";
import { WhyStep } from "@boomtime/features/onboarding/OnboardingWhy";
import { markWelcomed } from "@boomtime/features/onboarding/useFirstRunWelcome";
import { ApiError } from "@shared/lib/api";

// Routed onboarding flow (boom-93f.1.2): welcome -> what-is-boomtime demo
// -> signup.
//
// boom-93f.1.5 promoted this from a preview to the PUBLIC HOMEPAGE. It is now
// reached two different ways, and the distinction matters because only one of
// them is a "preview":
//
//   1. DEFAULT (anonymous): RootRedirect sends "/" here. No flag, no banner —
//      this is simply what a visitor sees first.
//   2. PREVIEW (logged in): the RootLayout gate forces a logged-in user here
//      when ?enable_beta_user_registration=true, so the UX can be walked
//      without logging out. Shows the banner + "Exit preview".
//
//
// The signup step branches on the server auth provider: "oidc" shows the
// "Continue with Authentik" CTA; "local" shows the username/password form
// against POST /auth/register.
//
// STALE-COMMENT CORRECTION: this used to say the OIDC login start "lands in a
// later phase". It landed — internal/identity/oidc.go (boom-0oe.11) serves
// GET /auth/login/oidc + /auth/callback/oidc, and prod runs
// BOOM_AUTH_PROVIDER=oidc.
//
// Completing the OIDC branch mints a boomtime user only when
// BOOM_OIDC_AUTOPROVISION is on; otherwise the callback 403s an identity it has
// never seen (see "rejects an unknown identity with 403 when autoprovision is
// off" in internal/shared/auth/oidc_callback_test.go). That used to make this
// CTA a guaranteed dead end for a new person on prod, which boom-93f.1.6 fixed
// from both ends: prod turned autoprovision on behind a provision-group gate,
// and /config/public now advertises oidc_enrollment_url so this step can send a
// new visitor to a flow that can actually create an identity. An instance that
// configures NO enrollment URL still gets an honest refusal rather than a CTA
// that cannot work — see the signup step below.

// The feature bullets shown on the demo step. Kept in sync with the copy in
// WelcomeModal (the localStorage first-run modal) so the two onboarding
// surfaces tell the same story.
const FEATURES = [
  {
    icon: Download,
    title: "Import history",
    body: "Pull your existing Wakatime data by date range — a first-class migration path, not an afterthought.",
  },
  {
    icon: Wand2,
    title: "Curation",
    body: "Rename or hide projects, languages, and machines to keep the view honest.",
  },
  {
    icon: Boxes,
    title: "Spaces",
    body: "Named, rule-based scopes — group work by client, product, or whatever axis matters.",
  },
  {
    icon: Layers,
    title: "Widgets",
    body: "Embed compact stat cards in READMEs and dashboards. Scope them per space.",
  },
];

const signupSchema = z
  .object({
    username: z.string().min(1, "Username is required"),
    password: z.string().min(8, "The password is too short (minimum 8 characters)"),
    confirmPassword: z.string(),
  })
  .refine((v) => v.password === v.confirmPassword, {
    message: "The passwords do not match",
    path: ["confirmPassword"],
  });
type SignupValues = z.infer<typeof signupSchema>;

type Step = "welcome" | "why" | "demo" | "signup";

export function Onboarding() {
  const { active, exit } = useBetaRegistration();
  const { config } = usePublicConfig();
  const { allowed, isLoading } = useOnboardingAllowed();
  const { isLoggedIn, bootstrapping } = useAuth();
  const [step, setStep] = useState<Step>("welcome");

  // Wait out both bootstraps before deciding. Acting early is not merely a
  // cosmetic flash here: `isLoggedIn` starts false while auth bootstraps, so an
  // un-gated render would show the full signup flow to a logged-in user for a
  // paint before bouncing them to /app.
  if (bootstrapping || isLoading) {
    return (
      <div className="flex min-h-screen items-center justify-center">
        <Spinner />
      </div>
    );
  }

  // Two legitimate ways to be here (see the header): the preview flag, or being
  // the anonymous homepage on an instance that allows it.
  //
  // CAREFUL — this condition and RootRedirect's are two halves of one loop. "/"
  // sends an allowed anonymous visitor HERE, so bouncing that same visitor back
  // to "/" (which the pre-promotion `if (!active)` did, since they have no
  // stored flag) ping-pongs forever. The `isHomepage` arm is what breaks it, and
  // it must stay in agreement with RootRedirect's anonymous arm — both read the
  // server switch through useOnboardingAllowed for exactly that reason.
  const isHomepage = !isLoggedIn && allowed;
  if (!active && !isHomepage) {
    // Bounce through "/" rather than navigating anywhere specific: RootRedirect
    // already owns the whole landing decision, so this needs no opinion about
    // where a logged-in user (incl. one who just registered) or a visitor on a
    // kill-switched instance should end up. It also keeps the "leaving the
    // preview is just clearing the flag" property — exit() flips `active`,
    // re-renders, and lands here. No imperative navigate() races the gate.
    return <Navigate to="/" replace />;
  }

  return (
    <div className="relative flex min-h-screen items-center justify-center overflow-x-hidden bg-muted/30 p-4 py-10">
      <OnboardingBackdrop />
      <div className="relative z-10 w-full max-w-lg space-y-3">
        {/* Preview banner — makes it unmistakable this is the beta flow, not
            the real signup, especially since the viewer may be logged in.
            PREVIEW ONLY: for the anonymous homepage this IS the real signup, so
            labelling it a beta preview would be a lie, and "Exit preview" would
            be a dead control (there is no stored flag to clear). */}
        {active && (
          <div className="flex items-center justify-between rounded-md border border-primary/40 bg-primary/10 px-3 py-2 text-xs">
            <span className="font-medium text-primary">
              Beta preview · new registration &amp; onboarding flow
            </span>
            <button
              type="button"
              onClick={exit}
              className="text-muted-foreground underline-offset-2 hover:text-foreground hover:underline"
            >
              Exit preview
            </button>
          </div>
        )}

        <Card className="w-full">
          <CardContent className="pt-6">
            {step === "welcome" && (
              <WelcomeStep onNext={() => setStep("why")} />
            )}
            {step === "why" && (
              <WhyStep
                onBack={() => setStep("welcome")}
                onNext={() => setStep("demo")}
              />
            )}
            {step === "demo" && (
              <DemoStep
                onBack={() => setStep("why")}
                onNext={() => setStep("signup")}
              />
            )}
            {step === "signup" && (
              <SignupStep
                oidcEnabled={config.oidc_enabled}
                oidcEnrollmentURL={config.oidc_enrollment_url}
                registrationEnabled={config.registration_enabled}
                onBack={() => setStep("demo")}
                // Finishing suppresses AppShell's first-run WelcomeModal, which
                // would otherwise re-tell this exact story on the /app landing
                // immediately after the tour.
                //
                // exit() then covers BOTH entry paths without branching. In
                // preview it clears the stored flag; on the homepage there is no
                // flag and it is a no-op — but registering already flipped the
                // auth store, so `isHomepage` is now false either way and the
                // gate above forwards through "/" to /app on this re-render.
                onDone={() => {
                  markWelcomed();
                  exit();
                }}
              />
            )}
          </CardContent>
        </Card>

        <StepDots step={step} />
      </div>
    </div>
  );
}

function StepDots({ step }: { step: Step }) {
  const order: Step[] = ["welcome", "why", "demo", "signup"];
  return (
    <div className="flex justify-center gap-1.5">
      {order.map((s) => (
        <span
          key={s}
          aria-hidden
          className={
            "h-1.5 w-1.5 rounded-full " +
            (s === step ? "bg-primary" : "bg-muted-foreground/30")
          }
        />
      ))}
    </div>
  );
}

function WelcomeStep({ onNext }: { onNext: () => void }) {
  return (
    <div className="flex flex-col items-center gap-4 text-center">
      <img src="/boomtime.svg" alt="Boomtime" className="h-14 w-14 rounded-2xl" />
      <div className="space-y-1.5">
        <h1 className="text-2xl font-semibold">Welcome to Boomtime</h1>
        <p className="text-sm text-muted-foreground">
          A self-hosted, Wakatime-compatible coding-time tracker. Point your
          editor plugin at this server and your keystrokes turn into dashboards.
        </p>
      </div>
      <Button className="w-full" onClick={onNext}>
        Take the tour
      </Button>
      {/* Required by the homepage promotion, not decoration: "/" no longer
          lands an anonymous visitor on /login, so without this a RETURNING
          user has no visible route to sign in — only a tour toward creating a
          second account. /login stays registered and directly reachable. */}
      <p className="text-xs text-muted-foreground">
        Already have an account?{" "}
        <Link
          to="/login"
          className="font-medium text-primary underline-offset-2 hover:underline"
        >
          Sign in
        </Link>
      </p>
    </div>
  );
}

function DemoStep({ onBack, onNext }: { onBack: () => void; onNext: () => void }) {
  return (
    <div className="space-y-5">
      <div className="space-y-1 text-center">
        <h2 className="text-lg font-semibold">What you can do</h2>
        <p className="text-sm text-muted-foreground">
          The essentials, in one minute.
        </p>
      </div>
      <ul className="space-y-3 text-sm">
        {FEATURES.map((f) => (
          <li key={f.title} className="flex gap-3">
            <f.icon className="mt-0.5 h-4 w-4 shrink-0 text-primary" />
            <div>
              <div className="font-medium">{f.title}</div>
              <div className="text-muted-foreground">{f.body}</div>
            </div>
          </li>
        ))}
      </ul>
      <div className="flex gap-2">
        <Button variant="secondary" className="flex-1" onClick={onBack}>
          Back
        </Button>
        <Button className="flex-1" onClick={onNext}>
          Create your account
        </Button>
      </div>
    </div>
  );
}

function SignupStep({
  oidcEnabled,
  oidcEnrollmentURL,
  registrationEnabled,
  onBack,
  onDone,
}: {
  oidcEnabled: boolean;
  oidcEnrollmentURL: string;
  registrationEnabled: boolean;
  onBack: () => void;
  onDone: () => void;
}) {
  const { register: registerUser } = useAuth();
  const [error, setError] = useState("");
  const {
    register,
    handleSubmit,
    formState: { errors, isSubmitting },
  } = useForm<SignupValues>();

  async function onSubmit(values: SignupValues) {
    const parsed = signupSchema.safeParse(values);
    if (!parsed.success) {
      setError(parsed.error.issues[0]?.message ?? "Invalid input");
      return;
    }
    try {
      await registerUser({
        username: parsed.data.username,
        password: parsed.data.password,
      });
      setError("");
      onDone();
    } catch (e) {
      const msg = e instanceof ApiError ? e.message : "Unknown error";
      setError(`Registration failed: ${msg}`);
    }
  }

  return (
    <div className="space-y-4">
      <div className="space-y-1 text-center">
        <h2 className="text-lg font-semibold">Create your account</h2>
        <p className="text-sm text-muted-foreground">
          One account, all your coding stats.
        </p>
      </div>

      {/* OIDC path. When the server reports the Authentik provider, signup goes
          through the IdP and the local register form is hidden.
          
          boom-93f.1.6 — this used to send everyone to /auth/login/oidc and
          promise they could "sign in (or sign up) through the identity
          provider". That was wrong for the people this step exists for: the
          login start only AUTHENTICATES an identity that already exists, and
          prod runs autoprovision off, so a genuinely new visitor got a 403
          after a round trip through Authentik. Self-enrollment is a SEPARATE
          IdP flow with its own URL, which the server now advertises as
          oidc_enrollment_url. No URL configured = no self-signup on this
          instance, and saying so plainly beats a CTA that cannot work. */}
      {oidcEnabled ? (
        oidcEnrollmentURL ? (
          <div className="space-y-3">
            {/* A real <a>, not a button with an onClick location assignment:
                this is a cross-origin navigation to the IdP, so middle-click,
                cmd-click and keyboard activation should all behave like the
                link it is — and the destination becomes assertable in a test
                instead of hiding behind a side effect. */}
            <Button asChild className="w-full">
              <a href={oidcEnrollmentURL}>
                <Github className="mr-2 h-4 w-4" />
                Create an account with Authentik
              </a>
            </Button>
            <p className="text-center text-xs text-muted-foreground">
              You'll set a username and password with the identity provider,
              then come back signed in.
            </p>
            {/* Returning users land here too — the signup step is one click
                from the welcome screen, so give them the login start rather
                than making them back out to /login. */}
            <p className="text-center text-xs text-muted-foreground">
              Already have an account?{" "}
              <a
                href="/auth/login/oidc?return_to=/app"
                className="font-medium text-primary underline-offset-2 hover:underline"
              >
                Sign in with Authentik
              </a>
            </p>
          </div>
        ) : (
          <div className="space-y-4">
            <p className="text-center text-sm text-muted-foreground">
              This server doesn't offer self-signup. Ask an administrator to
              create an account for you.
            </p>
            <a
              href="/auth/login/oidc?return_to=/app"
              className="block text-center text-xs font-medium text-primary underline-offset-2 hover:underline"
            >
              Already have an account? Sign in with Authentik
            </a>
            <Button variant="secondary" className="w-full" onClick={onBack}>
              Back
            </Button>
          </div>
        )
      ) : registrationEnabled ? (
        <form onSubmit={handleSubmit(onSubmit)} className="space-y-4">
          <div className="space-y-1.5">
            <Label htmlFor="ob-username">Username</Label>
            <Input id="ob-username" autoFocus {...register("username")} />
            {errors.username && (
              <p className="text-xs text-destructive">{errors.username.message}</p>
            )}
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="ob-password">Password</Label>
            <Input id="ob-password" type="password" {...register("password")} />
            {errors.password && (
              <p className="text-xs text-destructive">{errors.password.message}</p>
            )}
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="ob-confirm">Confirm password</Label>
            <Input id="ob-confirm" type="password" {...register("confirmPassword")} />
            {errors.confirmPassword && (
              <p className="text-xs text-destructive">
                {errors.confirmPassword.message}
              </p>
            )}
          </div>
          <div className="flex gap-2">
            <Button
              type="button"
              variant="secondary"
              className="flex-1"
              onClick={onBack}
            >
              Back
            </Button>
            <Button type="submit" className="flex-1" disabled={isSubmitting}>
              {isSubmitting ? "Creating…" : "Finish"}
            </Button>
          </div>
          {error && (
            <p className="text-center text-sm text-destructive">{error}</p>
          )}
        </form>
      ) : (
        <div className="space-y-4">
          <p className="text-center text-sm text-muted-foreground">
            Registration is currently disabled on this server. Ask an
            administrator to create an account for you.
          </p>
          <Button variant="secondary" className="w-full" onClick={onBack}>
            Back
          </Button>
        </div>
      )}
    </div>
  );
}
