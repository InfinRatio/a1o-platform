package config

import (
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/InfinRatio/a1o-platform/common/env"

	"github.com/google/uuid"
)

var SystemName = "A1O Platform"
var ServerAddress = "http://localhost:3000"
var Footer = ""
var Logo = ""
var TopUpLink = ""
var ChatLink = ""
var QuotaPerUnit = 500 * 1000.0 // $0.002 / 1K tokens
var DisplayInCurrencyEnabled = true
var DisplayTokenStatEnabled = true

// Any options with "Secret", "Token" in its key won't be return by GetOptions

var SessionSecret = uuid.New().String()

var OptionMap map[string]string
var OptionMapRWMutex sync.RWMutex

var ItemsPerPage = 10
var MaxRecentItems = 100

var PasswordLoginEnabled = true
var PasswordRegisterEnabled = true
var EmailVerificationEnabled = false
var GitHubOAuthEnabled = false
var OidcEnabled = false
var TurnstileCheckEnabled = false
var RegisterEnabled = true

var EmailDomainRestrictionEnabled = false
var EmailDomainWhitelist = []string{
	"gmail.com",
	"163.com",
	"126.com",
	"qq.com",
	"outlook.com",
	"hotmail.com",
	"icloud.com",
	"yahoo.com",
	"foxmail.com",
}

var DebugEnabled = strings.ToLower(os.Getenv("DEBUG")) == "true"
var DebugSQLEnabled = strings.ToLower(os.Getenv("DEBUG_SQL")) == "true"
var MemoryCacheEnabled = strings.ToLower(os.Getenv("MEMORY_CACHE_ENABLED")) == "true"

var LogConsumeEnabled = true

var SMTPServer = ""
var SMTPPort = 587
var SMTPAccount = ""
var SMTPFrom = ""
var SMTPToken = ""

var GitHubClientId = ""
var GitHubClientSecret = ""

var LarkClientId = ""
var LarkClientSecret = ""

var OidcClientId = ""
var OidcClientSecret = ""
var OidcWellKnown = ""
var OidcAuthorizationEndpoint = ""
var OidcTokenEndpoint = ""
var OidcUserinfoEndpoint = ""

var MessagePusherAddress = ""
var MessagePusherToken = ""

var TurnstileSiteKey = ""
var TurnstileSecretKey = ""

var QuotaForNewUser int64 = 0
var QuotaForInviter int64 = 0
var QuotaForInvitee int64 = 0
var ChannelDisableThreshold = 5.0
var AutomaticDisableChannelEnabled = false
var AutomaticEnableChannelEnabled = false
var QuotaRemindThreshold int64 = 1000
var PreConsumedQuota int64 = 500
var ApproximateTokenEnabled = false
var RetryTimes = 0

// Built-in chat runtime options, editable through the option table.
var ChatSandboxEnabled = false

// ChatSandboxNetworkEnabled allows sandboxed code to reach the network. The
// default (false) launches every run in a network namespace with no
// connectivity. Both modes require Bubblewrap isolation.
var ChatSandboxNetworkEnabled = false
var ChatSandboxTimeoutSeconds = 30
var ChatContextBudgetTokens = 32000
var ChatMaxToolIterations = 8
var ChatMaxFileBytes = int64(20 << 20)

// ChatMCPStdioEnabled permits stdio MCP servers, which execute an
// administrator-configured command on the gateway host. It defaults to off,
// so launching host commands is an explicit opt-in even for admins.
var ChatMCPStdioEnabled = false

// ChatWebToolsEnabled exposes the Norma WebSearch/WebFetch tools to chat and
// work runs. WebFetch calls carry an SSRF guard that rejects URLs resolving
// to private, loopback, or link-local addresses; the guard is not optional.
var ChatWebToolsEnabled = true

// ChatWebSearchBackend selects the Norma search backend: "ddgs" (DuckDuckGo
// scrape, no key), "brave-free" (needs ChatWebSearchAPIKey), or "tavily"
// (needs ChatWebSearchAPIKey). Empty defaults to "ddgs".
var ChatWebSearchBackend = "ddgs"

// ChatWebSearchAPIKey authenticates the configured search backend when it
// requires one.
var ChatWebSearchAPIKey = ""

// ChatWebSearchProxy optionally routes search requests through an http(s)
// proxy URL — useful when the search endpoint is unreachable directly.
var ChatWebSearchProxy = ""

// ChatMemoryEnabled exposes the Norma RecallMemory/RecordMemory tools. Each
// user's memories live under data/memory/users/<id>/ as markdown files.
var ChatMemoryEnabled = true

// WorkSubagentEnabled registers the Norma Agent delegation tool on work runs
// (chat stays single-agent). Subagent legs bill through the parent run.
var WorkSubagentEnabled = true

// WorkSubagentMaxTurns bounds each subagent's harness turns.
var WorkSubagentMaxTurns = 12

// ChatMCPStdioAllowlist bounds the commands stdio MCP servers may launch, as
// a comma-separated list of executable names matched against the resolved
// command's base name. "*" allows every command; an empty list allows none.
var ChatMCPStdioAllowlist = "npx,uvx,bunx,python3,node"

// Work runtime options (R3): the queue lives in the agent_runs table, and
// these fix the lease/heartbeat terms, worker capacity, and run budgets set
// out in the runtime reconstruction plan. Environment-configured only.
var (
	// WorkWorkerCount caps concurrently executing work runs per instance.
	WorkWorkerCount = env.Int("WORK_WORKER_COUNT", 2)
	// WorkUserConcurrency caps one user's concurrently running work runs
	// across all instances (best-effort: the check races the claim).
	WorkUserConcurrency = env.Int("WORK_USER_CONCURRENCY", 1)
	// WorkLeaseSeconds is the claim lease term; WorkHeartbeatSeconds the
	// renewal interval. A lost renewal (lease expired or cancel requested)
	// stops the worker.
	WorkLeaseSeconds     = int64(env.Int("WORK_LEASE_SECONDS", 60))
	WorkHeartbeatSeconds = int64(env.Int("WORK_HEARTBEAT_SECONDS", 20))
	// WorkRunTimeoutSeconds bounds one work run's wall clock; the run fails
	// when the budget is exhausted.
	WorkRunTimeoutSeconds = env.Int("WORK_RUN_TIMEOUT_SECONDS", 1800)
	// WorkMaxToolIterations bounds the model/tool steps of one work run.
	WorkMaxToolIterations = env.Int("WORK_MAX_TOOL_ITERATIONS", 32)
	// RunEventRetentionDays prunes the event logs of runs quiet for longer
	// than this many days; 0 keeps event logs forever.
	RunEventRetentionDays = env.Int("RUN_EVENT_RETENTION_DAYS", 30)
)

var RootUserEmail = ""

var IsMasterNode = os.Getenv("NODE_TYPE") != "slave"

var requestInterval, _ = strconv.Atoi(os.Getenv("POLLING_INTERVAL"))
var RequestInterval = time.Duration(requestInterval) * time.Second

var SyncFrequency = env.Int("SYNC_FREQUENCY", 10*60) // unit is second

var BatchUpdateEnabled = false
var BatchUpdateInterval = env.Int("BATCH_UPDATE_INTERVAL", 5)

var RelayTimeout = env.Int("RELAY_TIMEOUT", 0) // unit is second

var GeminiSafetySetting = env.String("GEMINI_SAFETY_SETTING", "BLOCK_NONE")

// Upstream routing policies decide which candidate sources (API-key channels
// versus subscription-account channels) may serve a request. api_only is the
// default and preserves the behavior of existing deployments.
const (
	RoutingPolicyAPIOnly             = "api_only"
	RoutingPolicySubscriptionOnly    = "subscription_only"
	RoutingPolicySubscriptionThenAPI = "subscription_then_api"
	RoutingPolicyMixed               = "mixed"
)

var ValidUpstreamRoutingPolicies = map[string]bool{
	RoutingPolicyAPIOnly:             true,
	RoutingPolicySubscriptionOnly:    true,
	RoutingPolicySubscriptionThenAPI: true,
	RoutingPolicyMixed:               true,
}

var UpstreamRoutingPolicy = env.String("UPSTREAM_ROUTING_POLICY", RoutingPolicyAPIOnly)

// UpstreamMaxInflight caps the total in-flight subscription requests so a
// subscription outage cannot exhaust process capacity needed by API traffic.
// 0 disables the cap.
var UpstreamMaxInflight = env.Int("UPSTREAM_MAX_INFLIGHT", 100)

// UpstreamLeaseWaitSeconds bounds how long a subscription attempt waits for
// account capacity before failing over to another channel. 0 fails fast.
var UpstreamLeaseWaitSeconds = env.Int("UPSTREAM_LEASE_WAIT_SECONDS", 3)

// All duration's unit is seconds
// Shouldn't larger then RateLimitKeyExpirationDuration
var (
	GlobalApiRateLimitNum            = env.Int("GLOBAL_API_RATE_LIMIT", 480)
	GlobalApiRateLimitDuration int64 = 3 * 60

	GlobalWebRateLimitNum            = env.Int("GLOBAL_WEB_RATE_LIMIT", 240)
	GlobalWebRateLimitDuration int64 = 3 * 60

	CriticalRateLimitNum            = 20
	CriticalRateLimitDuration int64 = 20 * 60
)

var RateLimitKeyExpirationDuration = 20 * time.Minute

// Optional relay request limits (per one-minute window). A zero site cap
// preserves the old behavior. A token can only lower, not exceed, the cap.
var APITokenRPM = env.Int("API_TOKEN_RPM", 0)
var APIUserRPM = env.Int("API_USER_RPM", 0)

var EnableMetric = env.Bool("ENABLE_METRIC", false)
var MetricQueueSize = env.Int("METRIC_QUEUE_SIZE", 10)
var MetricSuccessRateThreshold = env.Float64("METRIC_SUCCESS_RATE_THRESHOLD", 0.8)
var MetricSuccessChanSize = env.Int("METRIC_SUCCESS_CHAN_SIZE", 1024)
var MetricFailChanSize = env.Int("METRIC_FAIL_CHAN_SIZE", 128)

var InitialRootToken = os.Getenv("INITIAL_ROOT_TOKEN")

// InitialRootPassword seeds the bootstrap root account; when unset the
// startup code mints a random password instead of a known default.
var InitialRootPassword = os.Getenv("INITIAL_ROOT_PASSWORD")

var InitialRootAccessToken = os.Getenv("INITIAL_ROOT_ACCESS_TOKEN")

var GeminiVersion = env.String("GEMINI_VERSION", "v1")

var OnlyOneLogFile = env.Bool("ONLY_ONE_LOG_FILE", false)

var RelayProxy = env.String("RELAY_PROXY", "")
var UserContentRequestProxy = env.String("USER_CONTENT_REQUEST_PROXY", "")
var UserContentRequestTimeout = env.Int("USER_CONTENT_REQUEST_TIMEOUT", 30)

var EnforceIncludeUsage = env.Bool("ENFORCE_INCLUDE_USAGE", false)
var TestPrompt = env.String("TEST_PROMPT", "Output only your specific model name with no additional text.")
