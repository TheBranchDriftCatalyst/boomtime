// Package config parses the BOOM_* environment variables into a Config struct.
// It mirrors hakatime's ServerSettings (App.hs) and CLI DB settings (Cli.hs).
package config

import (
	"log/slog"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// RemoteWriteConfig configures forwarding heartbeats to another Wakatime server.
type RemoteWriteConfig struct {
	URL   string
	Token string
}

// Config holds all runtime configuration.
type Config struct {
	// Version is the git-describe string stamped into the binary at build time
	// (see cmd/boomtime/main.go and the ldflags used by the Dockerfile /
	// Taskfile). Never loaded from the env — the CLI sets it after Load().
	Version string

	// Branch, Commit, BuildTime are stamped into the binary at build time
	// alongside Version. Empty when unset (e.g. bare `go run`). Surfaced by
	// the public /healthz endpoint.
	Branch    string
	Commit    string
	BuildTime string

	Port               int
	APIPrefix          string
	BadgeURL           string
	DashboardPath      string
	ShieldsIOURL       string
	EnableRegistration bool
	SessionExpiry      int64 // hours
	LogLevel           string
	Env                string // "dev" or "prod"
	HTTPLog            bool

	// AuthProvider selects the identity backend (boom-93f / boom-0oe.11).
	// "local" = today's username+password + refresh cookie. "oidc" =
	// Authentik (the OIDCResolver, landing in a later bead). Read here now so
	// the public config endpoint and FE can branch the signup CTA before the
	// resolver swap lands. Default "local" preserves today's behavior.
	AuthProvider string

	// OIDC (Authentik) config (boom-0oe.11). Consumed only when
	// AuthProvider=="oidc"; staged otherwise. See docs/design/user-model-and-
	// oidc.md §6.
	OIDCIssuer string // discovery base, trailing slash required
	// OIDCAuthorizeURL optionally overrides the BROWSER-facing authorization
	// endpoint (BOOM_OIDC_AUTHORIZE_URL). Needed in split-horizon dev: the pod
	// discovers + exchanges tokens via the cluster-internal issuer
	// (authentik-server:9000), but the browser must be redirected to a
	// host-reachable URL (localhost:9000). Empty = use the discovered endpoint.
	OIDCAuthorizeURL  string
	OIDCClientID      string            // OAuth2 client_id (Authentik app)
	OIDCClientSecret  string            // OAuth2 client_secret (from a Secret)
	OIDCRedirectURL   string            // {origin}/auth/callback/oidc
	OIDCGroupToRole   map[string]string // Authentik group name → boomtime role
	OIDCAutoprovision bool              // mint a boomtime user on first login
	// OIDCProvisionGroups (BOOM_OIDC_PROVISION_GROUPS, comma-separated) is an
	// allowlist of provider groups that may be AUTOPROVISIONED. It narrows
	// OIDCAutoprovision, which is otherwise all-or-nothing: on, ANY identity the
	// IdP lets through the application gets a boomtime row minted on first
	// login.
	//
	// That bluntness is a real problem in this deployment. The Authentik
	// application is bound to the `talos-apps` group, which is shared across a
	// dozen other homelab apps, so "can reach boomtime" is a far wider
	// population than "should have a boomtime account". With this set to
	// `boomtime-users`, a self-enrolled user siloed into that one group is
	// provisioned and nobody else is — the rest get the same 403 as before.
	//
	// EMPTY (the default) means no group requirement, i.e. byte-identical to
	// the behaviour before this existed. Gates PROVISIONING ONLY: an identity
	// with an existing link logs in regardless, because revoking access is
	// Authentik's job (drop them from the application's bound group and they
	// never reach the callback) and locking out an operator-created account on
	// a group change would be a surprising place to enforce it.
	OIDCProvisionGroups []string
	// OIDCEnrollmentURL (BOOM_OIDC_ENROLLMENT_URL) is the IdP SELF-ENROLLMENT
	// entry point, advertised to the FE so the onboarding signup step has
	// somewhere to send a brand-new person (boom-93f.1.4).
	//
	// It is a separate URL from the login start on purpose. /auth/login/oidc
	// begins an authorization flow, which authenticates an identity that already
	// exists; it offers no way to create one. Authentik's enrollment flow is its
	// own flow with its own URL, and this deployment deliberately does NOT wire
	// that flow as the IdP's GLOBAL enrollment flow (doing so sprouts a "Sign
	// up" link on the login page of every application sharing the IdP). So the
	// only way to reach it is to link it directly, which means boomtime has to
	// be told where it is.
	//
	// Empty (the default) means the FE shows no signup CTA and says to ask an
	// administrator — the honest answer when no self-enrollment exists, and what
	// every instance without this configured already did.
	OIDCEnrollmentURL string
	OIDCAutolinkEmail bool // DEPRECATED no-op (boom-93f.12): username-based autolink was removed as an account-takeover vector. Parsed for env compat only; nothing reads it. Use the authenticated link flow (HandleLink).

	// GitHub stats (boom-2ip Phase 1): per-user GitHub OAuth-App connect +
	// encrypted token storage. STRICTLY default-off and inert until BOTH the
	// gate is flipped AND the OAuth-App credentials + state signing key are
	// configured. See GithubConnectEnabled() for the exact predicate the
	// routes + public-config flag key off.
	//
	//   FeatureGithubStats       — BOOM_FEATURE_GITHUB_STATS master gate (default false).
	//   GithubOAuthClientID      — BOOM_GITHUB_OAUTH_CLIENT_ID (OAuth-App client_id).
	//   GithubOAuthClientSecret  — BOOM_GITHUB_OAUTH_CLIENT_SECRET (from a Secret).
	//   GithubOAuthRedirectURL   — BOOM_GITHUB_OAUTH_REDIRECT_URL ({origin}/auth/github/callback).
	//   OAuthStateSigningKey     — BOOM_OAUTH_STATE_SIGNING_KEY, the HMAC key for
	//                              the CSRF/owner-binding `state` (internal/oauth).
	FeatureGithubStats bool
	// FeatureBooks (BOOM_FEATURE_BOOKS, default false) is the master gate for
	// the catalyst-books + catalyst-audiobooks domains and the shared Amazon
	// connect flow (internal/amazon). Off = every /api/v1/amazon/* route and
	// the domains are dark. See docs/design/catalyst-domains-spike.md.
	FeatureBooks bool

	// FeatureBooksLiberation (BOOM_FEATURE_BOOKS_LIBERATION, default false) gates
	// the Libation rebuild (boom-w20s): Audible content licensing, AAXC download,
	// DRM strip, and the M4B library sink. NESTED under FeatureBooks — see
	// LiberationEnabled(), which is the only predicate callers should use.
	// Ships off: a first sweep of a large library is hundreds of GB, so it must
	// be a deliberate act rather than a side effect of enabling books.
	FeatureBooksLiberation bool

	// FeatureBooksAnnotations (BOOM_FEATURE_BOOKS_ANNOTATIONS, default false)
	// gates the annotation corpus (boom-siwi.5): the Kindle notebook sweep that
	// pulls highlights + notes into book_annotations, and the read endpoint that
	// serves them. NESTED under FeatureBooks — see AnnotationsEnabled(), which is
	// the only predicate callers should use. Off, the job kinds do not register,
	// the pipeline steps stay nil (and RunPipeline skips nil steps), and the
	// route is not mounted: byte-identical to before the flag existed.
	FeatureBooksAnnotations bool
	// BooksLibraryPath (BOOM_BOOKS_LIBRARY_PATH) is the library ROOT liberated
	// M4Bs are written under — a PVC or NFS mount that a media scanner
	// (Audiobookshelf/Plex/Jellyfin) also reads. Empty disables liberation even
	// when the flag is on, so a missing mount can never be mistaken for a
	// working one. The directory must already exist; liberate.NewFSSink refuses
	// to create it.
	BooksLibraryPath string
	// BooksWorkPath (BOOM_BOOKS_WORK_PATH, default os.TempDir()) is scratch for
	// download + ffmpeg convert. Deliberately separable from the library so the
	// remux does not run against NFS and so half-written files are never visible
	// to a scanner. A cross-filesystem commit is the expected case and is
	// handled (liberate/sink.go).
	BooksWorkPath string
	// BooksNamingTemplate (BOOM_BOOKS_NAMING_TEMPLATE) overrides the library
	// layout. Empty = liberate.DefaultTemplate.
	BooksNamingTemplate string
	// BooksFfmpegPath (BOOM_BOOKS_FFMPEG_PATH, default "ffmpeg") locates the
	// binary that performs the DRM strip + remux.
	BooksFfmpegPath string
	// BooksLiberateConcurrency (BOOM_BOOKS_LIBERATE_CONCURRENCY, default 2) caps
	// concurrent book liberations. Unlike the Hardcover kinds (capped at 1
	// because Hardcover's rate limit is a GLOBAL resource), this is bounded by
	// disk and CDN throughput, so a small fan-out is safe.
	BooksLiberateConcurrency int

	// HardcoverDryRun (BOOM_HARDCOVER_DRYRUN, default TRUE) blocks + logs every
	// Hardcover WRITE (mutation) instead of executing it. Fail-safe on: nothing
	// touches a user's real Hardcover library until this is explicitly disabled.
	HardcoverDryRun         bool
	GithubOAuthClientID     string
	GithubOAuthClientSecret string
	GithubOAuthRedirectURL  string
	OAuthStateSigningKey    string

	// FeatureBilling advertises whether the Stripe SaaS billing surface
	// (checkout / webhooks / tier flips, boom-93f Phase 4) is live. Default
	// off; flipped on once the billing subsystem ships. Surfaced by
	// /api/v1/config/public so the FE can show/hide pricing + upgrade UI.
	FeatureBilling bool

	// BetaUserRegistration is the server-side kill switch for the routed
	// onboarding flow (boom-93f.1). Default true.
	//
	// boom-93f.1.3 WIDENED what this governs, so the name now undersells it.
	// It started as a veto over the FE's ?enable_beta_user_registration=true
	// preview (client-driven flag, gated server-side). Onboarding is now the
	// PUBLIC HOMEPAGE, so this additionally decides where an anonymous visitor
	// to "/" lands:
	//
	//   true  -> "/" renders the onboarding flow (welcome/tour/signup)
	//   false -> "/" renders /login, exactly as it did before the promotion,
	//            AND the logged-in preview stays vetoed
	//
	// That makes false a genuine revert rather than a cosmetic flag, which is
	// the point: an operator can take a prod instance back to the old landing
	// without an FE rebuild. Surfaced to the FE as
	// /api/v1/config/public beta_flags.user_registration.
	BetaUserRegistration bool

	// FeatureUserModel is the master switch for the user-demarcation substrate
	// (boom-0oe.1). Default OFF: apihelpers.Identify returns an all-capability
	// Identity so no gate ever fires and behavior is byte-identical to
	// pre-substrate. When ON, the resolver reads the real role/capabilities
	// and fails closed on disabled accounts. The migration + columns exist
	// regardless — this flag only affects the READ/GATE paths.
	FeatureUserModel bool

	// FeatureRollupSkip lets ingest skip the expensive rollup/gap machinery
	// for identities that lack CapGenerateRollups (boom-0oe.3). No effect
	// unless FeatureUserModel is also on. Surfaced by /healthz for ops.
	FeatureRollupSkip bool

	// FeatureAdminCLI gates the admin CLI-runner HTTP surface
	// (/api/v1/admin/cli/{spec,run,complete} — internal/admin +
	// internal/climeta). Default OFF and fully inert: when off the routes
	// are never registered, so the endpoints 404 like any unknown path.
	// When on, they remain double-gated (BOOM_ADMIN_USERS allowlist via
	// requireAdmin + CapAdmin route middleware).
	FeatureAdminCLI bool

	// CookieSecure controls the Secure attribute on the refresh_token cookie
	// (boom-b5x part 1). Defaults to true when BOOM_ENV names a production
	// environment ("prod" / "production") so a prod deploy behind TLS never
	// forgets the flag. In dev the default is false so browsers accept the
	// cookie on http://localhost. Explicit override via BOOM_COOKIE_SECURE
	// (true|false) always wins — useful for dev users who want to smoke-test
	// the prod cookie shape against a local HTTPS reverse proxy.
	CookieSecure bool

	DBHost string
	DBPort int
	DBName string
	DBUser string
	DBPass string

	// DB observability (see internal/db/observability.go). Query logging is
	// off by default; arg logging is redacted and off by default.
	DBLogQueries    bool // BOOM_DB_LOG_QUERIES: structured per-query slog logging
	DBLogArgs       bool // BOOM_DB_LOG_ARGS: log (redacted) query args
	DBN1Threshold   int  // BOOM_DB_N1_THRESHOLD: queries/request to WARN
	DBN1DupThresh   int  // BOOM_DB_N1_DUP_THRESHOLD: identical normalized statements/request to WARN
	DBExplainSlowMs int  // BOOM_DB_EXPLAIN_SLOW_MS: dev-only auto-EXPLAIN for reads slower than this (0=off)

	// HeartbeatLogSampleN: emit ONE sampled "heartbeats ingested" summary line
	// per this many heartbeats (BOOM_HEARTBEAT_LOG_SAMPLE_N, default 100). The
	// ingest success path is otherwise silent — this proves it's alive + flowing
	// without a per-heartbeat flood. 0 disables the sampled line entirely.
	HeartbeatLogSampleN int

	RemoteWrite *RemoteWriteConfig
	GithubToken string

	// FeatureLabelImages is the master switch for the ComfyUI-generated label
	// archetype images (boom-myv). Requires BOTH FeatureLabelImages=on AND a
	// non-empty ComfyUIShimURL — either missing means the feature is off,
	// including the startup image-generation worker and any regenerate CLI
	// probes. Public /api/v1/labels/:id/image still serves any rows already
	// in the DB even when the flag is later toggled off (the feature gate
	// only guards writes/generation, not reads).
	FeatureLabelImages bool

	// ComfyUIShimURL is the base URL of the comfyui-shim (OpenAI-shaped
	// /v1/images/generations). Empty = feature auto-disabled EVEN IF
	// FeatureLabelImages=on; a WARN is logged at startup in that case so
	// the operator notices the misconfig instead of silently getting no
	// images. See internal/comfyui/client.go for the request contract.
	ComfyUIShimURL string

	// ComfyUIModel is the shim pipeline name to pass in the `model` field
	// on every generation request. Default: sdxl-illustrious-xl (the
	// anime/emblem-friendly SDXL derivative — matches the memeification
	// aesthetic). Operators iterate by changing this env var and rerunning
	// `boomtime label-images regenerate --all` to swap the whole set.
	ComfyUIModel string

	// LabelImagesReconcile controls the startup "fill any missing label images"
	// reconcile pass (labelimages.Worker.Run). Values: "auto" (default), "on",
	// "off". Under the queue broker (BOOM_QUEUE_BROKER=rabbitmq) the worker pod
	// used to ALSO run the AMQP consumer, so running the direct reconcile there
	// double-generates every regen (one image via the job, one via the
	// reconcile). "auto" therefore runs the reconcile ONLY under the in-process
	// broker; "on" forces it (e.g. a dedicated fill-in run), "off" disables it.
	// From BOOM_LABEL_IMAGES_RECONCILE. See LabelImagesReconcileEnabled.
	LabelImagesReconcile string

	// AdminUsers is the set of usernames allowed to hit admin-only routes
	// (currently: /api/v1/admin/label-images/*, which drives the Admin tab
	// in the FE). Populated from BOOM_ADMIN_USERS as a comma-separated
	// list. Empty (the default) disables admin routes entirely — safer
	// default than "all users are admins".
	AdminUsers map[string]struct{}

	// boom-9v4: OpenAI-shaped chat completion endpoint used by the
	// avatar prompt-synthesis SSE endpoint (POST /api/v1/admin/avatar/
	// synthesize-prompt). The FE never talks to a third-party LLM
	// directly — every stream flows through the boomtime server so the
	// API key never leaves the host.
	//
	// LLMAPIKey is the Authorization: Bearer value; when empty the
	// endpoint returns 503 with a clear "LLM not configured" message so
	// the operator immediately sees what needs setting.
	// LLMBaseURL defaults to https://api.openai.com/v1 (any OpenAI-
	// compatible provider works — Anthropic-compat proxies, Groq, local
	// llama.cpp servers, etc.).
	// LLMModel defaults to gpt-4o-mini (cheap; fine for a one-paragraph
	// portrait prompt).
	LLMAPIKey  string
	LLMBaseURL string
	LLMModel   string

	// WakatimeAPIKey is the server-configured key used to import history from
	// wakatime.com when the request body omits apiToken. Sourced from
	// WAKATIME_API_KEY, falling back to BOOM_REMOTE_WRITE_TOKEN. Never exposed.
	// TODO: Change this so its gone entirely, this needs to come form the user, and
	// probably be stored encrypted and secure per user
	WakatimeAPIKey string

	// NOTE: the stats-card grade calibration (BOOM_GRADE_*) is NO LONGER held here.
	// It moved to the stats domain (stats.ApplyGradeConfigFromEnv, called at boot)
	// so this config package stays domain-neutral — a standalone books binary that
	// imports config must not drag in the code domain (boom-zp2s decoupling).

	// DefaultTimezone (boom-dg7) is the IANA name applied by db.ResolveTimezone
	// when a user has NOT picked an explicit timezone yet
	// (users.timezone = ''). Sourced from BOOM_DEFAULT_TIMEZONE; validated at
	// Load-time with time.LoadLocation — an invalid value logs a WARN and
	// falls back to "UTC" (never bootloops the server on a bad env var).
	// Empty string means "no operator default; fall through to UTC in the
	// resolver". Users who explicitly pick a zone via the Settings picker
	// always win over this default.
	DefaultTimezone string

	// Role selects which loops this process runs: "server" (HTTP API +
	// cross-pod progress relay), "worker"
	// (image-job execution — AMQP consumer or, historically, the in-process
	// Pool — no HTTP API), or "all" (today's single-process behavior).
	// Default "all". BOOM_ROLE, overridable via `boomtime run --role`.
	// See IsServerRole / IsWorkerRole.
	Role string

	// QueueBroker selects the image-job transport (worker-topology
	// decoupling, boom-8bz follow-up): "inprocess" (today's in-memory
	// Registry+Pool, welded enqueue->execute in one process) or "rabbitmq"
	// (AMQP producer/consumer + Dragonfly/Redis cross-pod progress bus).
	// Default "inprocess" so nothing changes until a deliberate cutover —
	// see BrokerRabbit and docs/design/worker-topology-decoupling.md.

	// RabbitMQ + Dragonfly wiring — only read when QueueBroker=="rabbitmq".
	RedisAddr     string // Dragonfly/Redis host:port, e.g. boomtime-cache:6379
	RedisPassword string // usually empty in-cluster

	// RabbitMgmtURL is the operator/human-facing RabbitMQ management UI
	// base URL (BOOM_RABBITMQ_MGMT_URL) — surfaced by AdminLabelImagesInfo
	// so the Admin tab can link straight to it. Purely informational: the
	// server never calls it. Empty = no link shown (default; also the
	// correct value under broker=inprocess, where there's no broker to
	// link to). Set per-overlay: local -> http://localhost:15672 (Tilt
	// port-forward), prod -> the LAN-gated IngressRoute host.

	// S3 / MinIO object storage for the durable social-card cache (boom-fym5).
	// When endpoint + bucket + both credentials are set, the og.png handler
	// serves each user's rendered card from S3 (one object per user, refreshed
	// daily) instead of rasterizing on every request. Unset = disabled: the
	// handler falls back to live rendering (the local-dev default).
	S3Endpoint  string // host:port, no scheme, e.g. minio-hl.minio.svc:9000
	S3Bucket    string // e.g. boomtime-cards
	S3AccessKey string
	S3SecretKey string
	S3UseSSL    bool // TLS to the S3 endpoint (in-cluster MinIO: false)
	// S3Region is the bucket region (BOOM_S3_REGION, default us-east-1). MinIO
	// ignores it, but the AWS SigV4 signer wants a non-empty value. Shared by the
	// social-card cache (boom-fym5) and the durable job-log store (boom-hney).
	S3Region string

	// catalyst-go-jobs (boom-hney): the job provider + the periodic github-stats
	// refresh cadence.
	//   JobsProvider — "local" (Postgres broker, default) or "rabbitmq"/"celery"
	//                  (reuses the image-queue's RabbitMQ connection). See
	//                  internal/jobs' Provider boundary.
	//   GithubStatsRefreshInterval — how often to refresh every connected user's
	//                  GitHub stats; 0 = off. Additionally gated behind
	//                  FeatureGithubStats (GithubStatsRefreshEnabled()).
	GithubStatsRefreshInterval time.Duration
	// AudibleSyncInterval — how often the periodic catalyst-audiobooks forward
	// sync runs; 0 = off. Additionally gated behind FeatureBooks
	// (AudibleSyncEnabled()). Audible data changes slowly, so a several-hour
	// cadence is plenty.
	AudibleSyncInterval time.Duration
	// HardcoverSyncInterval — how often the periodic Hardcover pull + match run;
	// 0 = off. Additionally gated behind FeatureBooks (HardcoverSyncEnabled()). This
	// is what propagates a user's Hardcover shelf edits (and newly-shelved books the
	// local shelf-match rung can then link) back into boomtime automatically.
	HardcoverSyncInterval time.Duration
	// JobsUnified (BOOM_JOBS_UNIFIED, default false) registers the label-image
	// kind on catalyst-go-jobs (boom-hney.3) — proving the fold. Prod stays on
	// the imagejobs pipeline + its dedicated admin UI; the live cutover (reroute
	// enqueue + migrate the label-images WS/UI, then delete imagejobs) is a
	// deliberate future flip, not this flag.
	// JobsWorkers (BOOM_JOBS_WORKERS, default 4) is how many jobs ONE process
	// runs concurrently (boom-jokv). Before the worker pool the executor was
	// strictly sequential, so a long job blocked every other kind on the pod and
	// per-kind concurrency caps could only bind across pods — a cap of 5 admitted
	// 1. Safe to raise: ClaimNext uses FOR UPDATE SKIP LOCKED, so N in-process
	// claimers behave like N pods.
	//
	// This is NOT the same dial as a per-kind cap. This bounds the pod; the
	// KindLimiter bounds a kind fleet-wide. A kind stays capped no matter how
	// many workers exist.
	JobsWorkers int
	// JobsDrain (BOOM_JOBS_DRAIN, default false): run as a one-shot ScaledJob
	// worker — build the registry, drain all due jobs to completion, then exit
	// (boom-hney). The always-on server keeps it false (scheduler + API); KEDA
	// ScaledJob pods set it true.
	JobsDrain bool
	// Kind-routing (boom-hney): JobsKinds (BOOM_JOBS_KINDS) = claim ONLY these
	// kinds (empty = any) — set on ScaledJob heavy workers. JobsExcludeKinds
	// (BOOM_JOBS_EXCLUDE_KINDS) = skip these kinds — set on the always-on server
	// so heavy kinds fall through to the ScaledJob.
	JobsKinds        []string
	JobsExcludeKinds []string
	// JobsLeaseTTL (BOOM_JOBS_LEASE_TTL_SECS, default 120s) is the stale-job
	// reaper's lease: a running row whose heartbeat_at (COALESCEd onto
	// locked_at/started_at) is older than this is treated as lost — its worker pod
	// died — and reset to queued (or failed if attempts are exhausted). Comfortably
	// larger than the 30s handler heartbeat so a live job never trips it.
	JobsLeaseTTL time.Duration

	// Persistent reading-monitor tuning (catalyst-books §5.1) now lives ENTIRELY in
	// books.MonitorConfig (internal/domains/books/monitorconfig.go) — the single
	// source of truth for every knob + coefficient, loaded via
	// books.LoadMonitorConfig(). main.go loads it and threads it to the engine;
	// the admin handler loads it for the recommendation coefficients. It is
	// intentionally NOT a field here so config.go carries no reading-monitor state.
}

func getEnv(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return def
}

func getEnvInt(key string, def int) int {
	if v, ok := os.LookupEnv(key); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return n
		}
	}
	return def
}

func getEnvFloat(key string, def float64) float64 {
	if v, ok := os.LookupEnv(key); ok {
		if n, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
			return n
		}
	}
	return def
}

func getEnvBool(key string, def bool) bool {
	if v, ok := os.LookupEnv(key); ok {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "1", "true", "yes", "on":
			return true
		case "0", "false", "no", "off":
			return false
		}
	}
	return def
}

// isProdEnvName mirrors cmd/boomtime.isProdEnv but stays inside package config
// so downstream defaults (like CookieSecure) can key off it without importing
// main. Kept private — external callers should read Config.CookieSecure /
// Config.IsDev instead of re-deriving the classification.
func isProdEnvName(env string) bool {
	switch strings.ToLower(strings.TrimSpace(env)) {
	case "prod", "production":
		return true
	}
	return false
}

// Load reads configuration from the environment, applying hakatime's defaults.
func Load() *Config {
	env := getEnv("BOOM_ENV", "prod")
	dev := env == "dev"
	// In dev, default the DB query tracer + slow-query EXPLAIN on so they're
	// visible in the Logs tab; both remain overridable via their BOOM_DB_* vars.
	explainSlowDefault := 0
	if dev {
		explainSlowDefault = 250
	}
	c := &Config{
		Port:               getEnvInt("BOOM_PORT", 8080),
		APIPrefix:          getEnv("BOOM_API_PREFIX", ""),
		BadgeURL:           getEnv("BOOM_BADGE_URL", ""),
		DashboardPath:      getEnv("BOOM_DASHBOARD_PATH", ""),
		ShieldsIOURL:       getEnv("BOOM_SHIELDS_IO_URL", "https://img.shields.io"),
		EnableRegistration: getEnvBool("BOOM_ENABLE_REGISTRATION", true),
		SessionExpiry:      int64(getEnvInt("BOOM_SESSION_EXPIRY", 24)),
		LogLevel:           getEnv("BOOM_LOG_LEVEL", "info"),
		Env:                env,
		HTTPLog:            getEnvBool("BOOM_HTTP_LOG", true),

		// boom-93f: user-model / OIDC / billing advertisement flags. All
		// default to today's behavior (local auth, no billing) and are
		// surfaced read-only via GET /api/v1/config/public.
		AuthProvider:        getEnv("BOOM_AUTH_PROVIDER", "local"),
		OIDCIssuer:          getEnv("BOOM_OIDC_ISSUER", ""),
		OIDCAuthorizeURL:    getEnv("BOOM_OIDC_AUTHORIZE_URL", ""),
		OIDCClientID:        getEnv("BOOM_OIDC_CLIENT_ID", ""),
		OIDCClientSecret:    getEnv("BOOM_OIDC_CLIENT_SECRET", ""),
		OIDCRedirectURL:     getEnv("BOOM_OIDC_REDIRECT_URL", ""),
		OIDCGroupToRole:     parseGroupToRole(getEnv("BOOM_AUTHENTIK_GROUP_TO_ROLE", "")),
		OIDCAutoprovision:   getEnvBool("BOOM_OIDC_AUTOPROVISION", false),
		OIDCProvisionGroups: parseCSVList(getEnv("BOOM_OIDC_PROVISION_GROUPS", "")),
		OIDCEnrollmentURL:   strings.TrimSpace(getEnv("BOOM_OIDC_ENROLLMENT_URL", "")),
		OIDCAutolinkEmail:   getEnvBool("BOOM_OIDC_AUTOLINK_EMAIL", false),
		// boom-2ip Phase 1: per-user GitHub connect. Gate default OFF; the
		// three OAuth values + the state signing key stay empty until an
		// operator provisions them, and GithubConnectEnabled() stays false
		// until ALL are present — so this is inert on a default boot.
		FeatureGithubStats:      getEnvBool("BOOM_FEATURE_GITHUB_STATS", false),
		FeatureBooks:            getEnvBool("BOOM_FEATURE_BOOKS", false),
		FeatureBooksLiberation:  getEnvBool("BOOM_FEATURE_BOOKS_LIBERATION", false),
		FeatureBooksAnnotations: getEnvBool("BOOM_FEATURE_BOOKS_ANNOTATIONS", false),
		HardcoverDryRun:         getEnvBool("BOOM_HARDCOVER_DRYRUN", true),
		GithubOAuthClientID:     getEnv("BOOM_GITHUB_OAUTH_CLIENT_ID", ""),
		GithubOAuthClientSecret: getEnv("BOOM_GITHUB_OAUTH_CLIENT_SECRET", ""),
		GithubOAuthRedirectURL:  getEnv("BOOM_GITHUB_OAUTH_REDIRECT_URL", ""),
		OAuthStateSigningKey:    getEnv("BOOM_OAUTH_STATE_SIGNING_KEY", ""),

		FeatureBilling:       getEnvBool("BOOM_FEATURE_BILLING", false),
		BetaUserRegistration: getEnvBool("BOOM_BETA_USER_REGISTRATION", true),
		FeatureUserModel:     getEnvBool("BOOM_FEATURE_USER_MODEL", false),
		FeatureRollupSkip:    getEnvBool("BOOM_FEATURE_ROLLUP_SKIP", false),
		FeatureAdminCLI:      getEnvBool("BOOM_FEATURE_ADMIN_CLI", false),

		DBHost: getEnv("BOOM_DB_HOST", "localhost"),
		DBPort: getEnvInt("BOOM_DB_PORT", 5432),
		DBName: getEnv("BOOM_DB_NAME", "boomtime"),
		DBUser: getEnv("BOOM_DB_USER", "test"),
		DBPass: getEnv("BOOM_DB_PASS", "test"),

		DBLogQueries:  getEnvBool("BOOM_DB_LOG_QUERIES", dev),
		DBLogArgs:     getEnvBool("BOOM_DB_LOG_ARGS", false),
		DBN1Threshold: getEnvInt("BOOM_DB_N1_THRESHOLD", 20),
		DBN1DupThresh: getEnvInt("BOOM_DB_N1_DUP_THRESHOLD", 10),

		HeartbeatLogSampleN: getEnvInt("BOOM_HEARTBEAT_LOG_SAMPLE_N", 100),
		DBExplainSlowMs:     getEnvInt("BOOM_DB_EXPLAIN_SLOW_MS", explainSlowDefault),

		GithubToken: getEnv("GITHUB_TOKEN", ""),

		// boom-myv: ComfyUI-generated label archetype images. Feature gate
		// requires BOTH flag-on AND a non-empty shim URL. See docs on the
		// FeatureLabelImages / ComfyUIShimURL / ComfyUIModel fields above.
		FeatureLabelImages:   getEnvBool("BOOM_FEATURE_LABEL_IMAGES", false),
		ComfyUIShimURL:       getEnv("BOOM_COMFYUI_SHIM_URL", ""),
		ComfyUIModel:         getEnv("BOOM_COMFYUI_MODEL", "sdxl-illustrious-xl"),
		LabelImagesReconcile: getEnv("BOOM_LABEL_IMAGES_RECONCILE", "auto"),
		AdminUsers:           parseAdminUsers(getEnv("BOOM_ADMIN_USERS", "")),

		// boom-9v4: LLM (OpenAI-compat) for avatar prompt synthesis SSE.
		LLMAPIKey:  getEnv("BOOM_LLM_API_KEY", ""),
		LLMBaseURL: strings.TrimRight(getEnv("BOOM_LLM_BASE_URL", "https://api.openai.com/v1"), "/"),
		LLMModel:   getEnv("BOOM_LLM_MODEL", "gpt-4o-mini"),

		// boom-b5x.1: cookie Secure flag. Default = "true in prod, false in
		// dev". BOOM_COOKIE_SECURE=true|false forces either mode explicitly.
		CookieSecure: getEnvBool("BOOM_COOKIE_SECURE", isProdEnvName(env)),
	}

	// boom-93f.19: in a production env the refresh cookie MUST carry Secure
	// (it only travels over TLS). An explicit BOOM_COOKIE_SECURE=false there is
	// almost certainly a copied-from-dev misconfig that would expose the cookie
	// over plain HTTP — ignore it, force Secure=true, and WARN so the operator
	// sees the override was overridden rather than silently taking effect. The
	// dev default (false, for http://localhost) is untouched.
	if isProdEnvName(env) && !c.CookieSecure {
		slog.Warn("BOOM_COOKIE_SECURE=false ignored in a production environment — forcing Secure=true on the refresh cookie",
			"env", env)
		c.CookieSecure = true
	}

	rwURL := getEnv("BOOM_REMOTE_WRITE_URL", "")
	rwToken := getEnv("BOOM_REMOTE_WRITE_TOKEN", "")
	if rwURL != "" && rwToken != "" {
		c.RemoteWrite = &RemoteWriteConfig{URL: rwURL, Token: rwToken}
	}

	// Effective import key: WAKATIME_API_KEY, else BOOM_REMOTE_WRITE_TOKEN.
	c.WakatimeAPIKey = getEnv("WAKATIME_API_KEY", "")
	if c.WakatimeAPIKey == "" {
		c.WakatimeAPIKey = rwToken
	}

	// boom-worker-topology: role/broker gate for the image-job pipeline.
	// Both default to today's single-process, in-memory behavior — see the
	// Role / QueueBroker doc comments above.
	c.Role = getEnv("BOOM_ROLE", "all")
	c.RedisAddr = getEnv("BOOM_REDIS_ADDR", "")
	c.RedisPassword = getEnv("BOOM_REDIS_PASSWORD", "")

	// S3 / MinIO durable social-card cache (boom-fym5). All-or-nothing:
	// S3Enabled() gates the handler on all four being present.
	c.S3Endpoint = getEnv("BOOM_S3_ENDPOINT", "")
	c.S3Bucket = getEnv("BOOM_S3_BUCKET", "")
	c.S3AccessKey = getEnv("BOOM_S3_ACCESS_KEY", "")
	c.S3SecretKey = getEnv("BOOM_S3_SECRET_KEY", "")
	c.S3UseSSL = strings.EqualFold(getEnv("BOOM_S3_USE_SSL", "false"), "true")
	c.S3Region = getEnv("BOOM_S3_REGION", "us-east-1")

	// catalyst-go-jobs (boom-hney).
	c.GithubStatsRefreshInterval = parseJobInterval(getEnv("BOOM_GITHUB_STATS_REFRESH_INTERVAL", "8h"))
	c.AudibleSyncInterval = parseJobInterval(getEnv("BOOM_AUDIBLE_SYNC_INTERVAL", "6h"))
	// catalyst-books liberation (boom-w20s). No default library path: an empty
	// value means "not configured", which LiberationEnabled() treats as off.
	c.BooksLibraryPath = strings.TrimSpace(getEnv("BOOM_BOOKS_LIBRARY_PATH", ""))
	c.BooksWorkPath = strings.TrimSpace(getEnv("BOOM_BOOKS_WORK_PATH", os.TempDir()))
	c.BooksNamingTemplate = strings.TrimSpace(getEnv("BOOM_BOOKS_NAMING_TEMPLATE", ""))
	c.BooksFfmpegPath = strings.TrimSpace(getEnv("BOOM_BOOKS_FFMPEG_PATH", "ffmpeg"))
	c.BooksLiberateConcurrency = getEnvInt("BOOM_BOOKS_LIBERATE_CONCURRENCY", 2)
	c.HardcoverSyncInterval = parseJobInterval(getEnv("BOOM_HARDCOVER_SYNC_INTERVAL", "8h"))
	c.JobsWorkers = getEnvInt("BOOM_JOBS_WORKERS", 4)
	c.JobsDrain = getEnvBool("BOOM_JOBS_DRAIN", false)
	c.JobsKinds = splitCSV(getEnv("BOOM_JOBS_KINDS", ""))
	c.JobsExcludeKinds = splitCSV(getEnv("BOOM_JOBS_EXCLUDE_KINDS", ""))
	c.JobsLeaseTTL = time.Duration(getEnvInt("BOOM_JOBS_LEASE_TTL_SECS", 120)) * time.Second

	// boom-dg7: operator-wide default TZ for users with no explicit pick.
	// Validate here so an invalid IANA name never lands into the resolver —
	// a bogus value from the env would cause every subsequent AT TIME ZONE
	// query to error at PG time. Silent fall-through to "UTC" plus a WARN.
	c.DefaultTimezone = validateDefaultTimezone(getEnv("BOOM_DEFAULT_TIMEZONE", ""))

	return c
}

// validateDefaultTimezone parses `raw` against time.LoadLocation. Returns raw
// when valid; empty string (meaning "no default; UTC wins in the resolver")
// when raw is empty; empty string with a WARN log when raw is set but
// invalid so the operator sees the misconfig without a server crash.
func validateDefaultTimezone(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if _, err := time.LoadLocation(raw); err != nil {
		slog.Warn("invalid BOOM_DEFAULT_TIMEZONE — falling back to UTC in the resolver",
			"raw", raw, "err", err)
		return ""
	}
	return raw
}

// HasServerWakatimeKey reports whether a server-configured import key is present.
func (c *Config) HasServerWakatimeKey() bool {
	return c.WakatimeAPIKey != ""
}

// GithubTokenValue satisfies stats.Config — the accessor exists so the
// stats domain can read GitHub token state live per-request WITHOUT
// importing internal/config (which imports internal/stats for
// GradeConfig; the reverse import would form a cycle). Live reads matter
// because commits_test mutates hz.Cfg.GithubToken after handler
// construction and expects the change to take effect.
func (c *Config) GithubTokenValue() string { return c.GithubToken }

// DefaultTimezoneValue satisfies stats.Config — same import-cycle
// rationale as GithubTokenValue. Threaded through db.ResolveTimezone as
// the 3-level chain's operator default.
func (c *Config) DefaultTimezoneValue() string { return c.DefaultTimezone }

// DatabaseURL returns a pgx-compatible connection string.
//
// Built with net/url rather than fmt.Sprintf so the userinfo is PERCENT-ENCODED.
// A password from `openssl rand -base64 32` routinely contains '/' and '+', and
// strong generators also emit '%', '#' and '?' — every one of those terminates
// or re-routes the authority section of a URL. Interpolating them raw yielded
// either a pgx parse error or, worse, a DSN that silently pointed at a
// different host/database, with an error message naming neither the real
// problem nor the offending env var. url.UserPassword escapes the credential,
// net.JoinHostPort brackets an IPv6 literal, and url.URL escapes the database
// name in the path.
//
// The rendered string is BYTE-IDENTICAL to the old fmt.Sprintf form for values
// that need no escaping (the overwhelmingly common case), so nothing about the
// documented `postgres://USER:PASS@HOST:PORT/DBNAME?sslmode=disable` shape
// changes.
func (c *Config) DatabaseURL() string {
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(c.DBUser, c.DBPass),
		Host:     net.JoinHostPort(c.DBHost, strconv.Itoa(c.DBPort)),
		Path:     "/" + c.DBName,
		RawQuery: "sslmode=disable",
	}
	return u.String()
}

// IsDev reports whether the server runs in development mode (text logs).
func (c *Config) IsDev() bool {
	return strings.EqualFold(c.Env, "dev")
}

// IsProd reports whether BOOM_ENV names a production environment
// ("prod"/"production", case-insensitive). Exported so the standalone
// catalyst-books binary can apply the SAME fail-fast startup gates
// cmd/boomtime applies (encryption key, etc.) without re-deriving the
// classification — a private copy in each main package is exactly how the
// standalone binary drifted out of step in the first place.
func (c *Config) IsProd() bool { return isProdEnvName(c.Env) }

// parseAdminUsers splits a comma-separated username list into a set. Empty
// input returns nil so IsAdmin(u) is a cheap "always false" for the
// default off configuration.
func parseAdminUsers(csv string) map[string]struct{} {
	csv = strings.TrimSpace(csv)
	if csv == "" {
		return nil
	}
	out := map[string]struct{}{}
	for _, name := range strings.Split(csv, ",") {
		name = strings.TrimSpace(name)
		if name != "" {
			out[name] = struct{}{}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// parseGroupToRole parses BOOM_AUTHENTIK_GROUP_TO_ROLE — a comma-separated list
// of "group:role" pairs (e.g. "boomtime-admin:admin,boomtime-full:full") — into
// a map. Malformed pairs (no colon, empty side) are skipped. First match wins
// at resolve time (see auth.RoleFromGroups); an identity in no mapped group
// falls back to RoleLight (fail-closed to the cheapest tier).
// parseCSVList splits a comma-separated env value into trimmed, non-empty
// entries. Returns nil (not an empty slice) for an empty/blank input so callers
// can treat "unset" and "no entries" identically — which matters here because
// nil is what disables the provisioning gate.
func parseCSVList(csv string) []string {
	var out []string
	for _, item := range strings.Split(csv, ",") {
		if v := strings.TrimSpace(item); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func parseGroupToRole(csv string) map[string]string {
	csv = strings.TrimSpace(csv)
	if csv == "" {
		return nil
	}
	out := map[string]string{}
	for _, pair := range strings.Split(csv, ",") {
		i := strings.IndexByte(pair, ':')
		if i < 0 {
			continue
		}
		group := strings.TrimSpace(pair[:i])
		role := strings.TrimSpace(pair[i+1:])
		if group != "" && role != "" {
			out[group] = role
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// IsAdmin reports whether `username` is on the admin allowlist. Empty list
// (default) means nobody is an admin — safer than "everybody is an admin".
func (c *Config) IsAdmin(username string) bool {
	if len(c.AdminUsers) == 0 {
		return false
	}
	_, ok := c.AdminUsers[username]
	return ok
}

// LabelImagesEnabled reports whether the label-images feature (boom-myv) is
// operationally on: BOTH the master flag must be set AND a shim URL must be
// configured. Callers can key any generation-side branch off this single
// method — reads (GET /api/v1/labels/:id/image) do NOT check this so already-
// generated images keep serving after a flag flip.
func (c *Config) LabelImagesEnabled() bool {
	return c.FeatureLabelImages && strings.TrimSpace(c.ComfyUIShimURL) != ""
}

// IsServerRole reports whether this process should run the HTTP API +
// cross-pod progress relay. True for both "server" and "all" (the
// default) — only an explicit "worker" role turns this off.
func (c *Config) IsServerRole() bool {
	return c.Role == "server" || c.Role == "all"
}

// IsWorkerRole reports whether this process should run image-job execution
// (the AMQP consumer under broker=rabbitmq, or start the label-images
// reconcile loop). True for both "worker" and "all" (the default) — only
// an explicit "server" role turns this off.
func (c *Config) IsWorkerRole() bool {
	return c.Role == "worker" || c.Role == "all"
}

// S3Enabled reports whether the durable social-card cache is configured — all
// of endpoint + bucket + both credentials must be present. When false the
// og.png handler renders live on every request (the unconfigured / local-dev
// default), so the feature degrades gracefully rather than erroring.
func (c *Config) S3Enabled() bool {
	return c.S3Endpoint != "" && c.S3Bucket != "" &&
		c.S3AccessKey != "" && c.S3SecretKey != ""
}

// GithubStatsRefreshEnabled reports whether the periodic github-stats refresh
// job should be scheduled: the master GitHub feature must be on AND a positive
// interval configured.
func (c *Config) GithubStatsRefreshEnabled() bool {
	return c.FeatureGithubStats && c.GithubStatsRefreshInterval > 0
}

// splitCSV splits a comma-separated env value into a trimmed, empty-dropped
// slice ("" → nil). Used for the jobs kind-routing filters.
func splitCSV(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if v := strings.TrimSpace(p); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// parseJobInterval reads a Go duration ("8h", "30m"); "off"/"0"/"" disable it
// (0). An unparseable/negative value also disables — fail safe, not loud.
func parseJobInterval(s string) time.Duration {
	s = strings.TrimSpace(s)
	if s == "" || s == "0" || strings.EqualFold(s, "off") {
		return 0
	}
	d, err := time.ParseDuration(s)
	if err != nil || d < 0 {
		return 0
	}
	return d
}

// LabelImagesReconcileEnabled reports whether the startup "fill missing images"
// reconcile pass should run. "on"/"off" force it; "auto" (the default) runs it.
//
// "auto" used to mean "only under the in-process broker", because the RabbitMQ
// worker's AMQP consumer would also generate and the two together
// double-generated every job. With one job system that ambiguity is gone: regen
// is a catalyst-go-jobs kind and its own per-label dedup (Store.PendingID)
// prevents a double-fire, so auto simply runs.
func (c *Config) LabelImagesReconcileEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(c.LabelImagesReconcile)) {
	case "on", "true", "1", "yes":
		return true
	case "off", "false", "0", "no":
		return false
	default: // "auto" / "" — always on; dedup handles what the broker check used to
		return true
	}
}

// LLMEnabled reports whether an LLM API key is configured for the avatar
// prompt-synthesis endpoint (boom-9v4). Handlers gate on this and return
// 503 when off so the FE renders a clear "server not configured" state
// instead of a mystery 500. BaseURL + Model always have defaults, so only
// the key gates the feature.
func (c *Config) LLMEnabled() bool {
	return strings.TrimSpace(c.LLMAPIKey) != ""
}

// GithubConnectEnabled reports whether the per-user GitHub connect feature
// (boom-2ip Phase 1) is operationally live. INERT-SAFE by construction: it
// requires the master gate AND a full OAuth-App credential set AND the state
// signing key. Any one missing → false, so the /auth/github/* routes don't
// register, the /api/v1/config/public flag stays false, and the FE card renders
// nothing. The signing key is folded into the predicate on purpose — the CSRF
// `state` cannot be minted safely without it, so "configured" must include it.
func (c *Config) GithubConnectEnabled() bool {
	return c.FeatureGithubStats &&
		strings.TrimSpace(c.GithubOAuthClientID) != "" &&
		strings.TrimSpace(c.GithubOAuthClientSecret) != "" &&
		strings.TrimSpace(c.OAuthStateSigningKey) != ""
}

// BooksEnabled reports whether the catalyst-books/audiobooks domains + the
// shared Amazon connect flow are on (BOOM_FEATURE_BOOKS). The Amazon device
// credential itself needs no extra config — the OAuth is reverse-engineered
// against Amazon, not an app we register — so the flag alone gates it.
func (c *Config) BooksEnabled() bool { return c.FeatureBooks }

// LiberationEnabled reports whether the catalyst-books liberation pipeline
// (boom-w20s) may run: books on, the liberation flag on, AND a library root
// configured. ONE predicate, checked everywhere — mirroring AudibleSyncEnabled().
//
// The library-path term is not redundant with the flag. Turning the feature on
// without a mounted library is the single most damaging misconfiguration
// available here (audiobooks written to a pod's ephemeral layer, gone on the
// next deploy), so "configured" and "enabled" are deliberately the same question.
func (c *Config) LiberationEnabled() bool {
	return c.FeatureBooks && c.FeatureBooksLiberation && c.BooksLibraryPath != ""
}

// AnnotationsEnabled reports whether the annotation corpus is live: the books
// feature is on AND the annotations flag is set. Unlike LiberationEnabled there
// is no "configured" term to fold in — the ingest needs nothing beyond the
// Amazon credential the books domain already requires.
func (c *Config) AnnotationsEnabled() bool {
	return c.FeatureBooks && c.FeatureBooksAnnotations
}

// AudibleSyncEnabled reports whether the periodic catalyst-audiobooks forward
// sync schedule should run: the books feature is on AND a positive interval is
// configured. Mirrors GithubStatsRefreshEnabled().
func (c *Config) AudibleSyncEnabled() bool {
	return c.FeatureBooks && c.AudibleSyncInterval > 0
}

// HardcoverSyncEnabled reports whether the periodic Hardcover pull + match
// schedule should run: the books feature is on AND a positive interval is
// configured. Mirrors AudibleSyncEnabled().
func (c *Config) HardcoverSyncEnabled() bool {
	return c.FeatureBooks && c.HardcoverSyncInterval > 0
}

// OIDCEnabled reports whether the OIDC (Authentik) auth provider is selected
// (boom-93f / boom-0oe.11). Derived from BOOM_AUTH_PROVIDER. The FE reads this
// via /api/v1/config/public to swap the signup CTA to "Continue with
// Authentik" and to hide the local password form when appropriate.
func (c *Config) OIDCEnabled() bool {
	return strings.EqualFold(strings.TrimSpace(c.AuthProvider), "oidc")
}
