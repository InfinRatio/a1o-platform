package main

import (
	"embed"
	"fmt"
	"os"
	"runtime/debug"
	"strconv"
	"strings"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	_ "github.com/joho/godotenv/autoload"

	"github.com/InfinRatio/a1o-platform/agent"
	"github.com/InfinRatio/a1o-platform/common"
	"github.com/InfinRatio/a1o-platform/common/client"
	"github.com/InfinRatio/a1o-platform/common/config"
	"github.com/InfinRatio/a1o-platform/common/i18n"
	"github.com/InfinRatio/a1o-platform/common/logger"
	"github.com/InfinRatio/a1o-platform/controller"
	"github.com/InfinRatio/a1o-platform/middleware"
	"github.com/InfinRatio/a1o-platform/model"
	"github.com/InfinRatio/a1o-platform/relay/adaptor/openai"
	"github.com/InfinRatio/a1o-platform/relay/credential"
	"github.com/InfinRatio/a1o-platform/router"
	// Registers the ChatGPT subscription profile's refresher and capability
	// validator in the upstream registry.
	_ "github.com/InfinRatio/a1o-platform/relay/upstream/anthropic"
	_ "github.com/InfinRatio/a1o-platform/relay/upstream/google"
	_ "github.com/InfinRatio/a1o-platform/relay/upstream/openai"
)

//go:embed web/build/*
var buildFS embed.FS

//go:embed VERSION
var sourceVersion string

func main() {
	if v := strings.TrimSpace(sourceVersion); common.Version == "dev" && v != "" {
		common.Version = v
	}
	if info, ok := debug.ReadBuildInfo(); ok && common.Revision == "unknown" {
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" {
				common.Revision = s.Value
			}
		}
	}
	common.Init()
	logger.SetupLogger()
	logger.SysLogf("A1O Platform %s started", common.Version)

	if os.Getenv("GIN_MODE") != gin.DebugMode {
		gin.SetMode(gin.ReleaseMode)
	}
	if config.DebugEnabled {
		logger.SysLog("running in debug mode")
	}

	// Initialize SQL Database
	model.InitDB()
	model.InitLogDB()
	// Seal user-supplied MCP credentials (Env/Headers) with the same master
	// key infrastructure as upstream account credentials.
	model.CredentialSealerFactory = func() (model.CredentialSealer, error) {
		store, err := credential.DefaultStore()
		if store == nil {
			// A nil *Store must become a nil interface: the typed-nil would
			// slip past the nil checks in model.credentialSealer and panic
			// on first use when UPSTREAM_CREDENTIAL_KEYS is unset.
			return nil, err
		}
		return store, err
	}

	var err error
	err = model.CreateRootAccountIfNeed()
	if err != nil {
		logger.FatalLog("database init error: " + err.Error())
	}
	if err = controller.PrepareSetup(); err != nil {
		logger.FatalLog(err.Error())
	}
	defer func() {
		err := model.CloseDB()
		if err != nil {
			logger.FatalLog("failed to close database: " + err.Error())
		}
	}()

	// Initialize Redis
	err = common.InitRedisClient()
	if err != nil {
		logger.FatalLog("failed to initialize Redis: " + err.Error())
	}

	// Initialize options
	model.InitOptionMap()
	if common.RedisEnabled {
		config.MemoryCacheEnabled = true
	}
	if config.MemoryCacheEnabled {
		logger.SysLog("memory cache enabled")
		logger.SysLog(fmt.Sprintf("sync frequency: %d seconds", config.SyncFrequency))
		model.InitChannelCache()
	}
	if config.MemoryCacheEnabled {
		go model.SyncOptions(config.SyncFrequency)
		go model.SyncChannelCache(config.SyncFrequency)
	}
	if os.Getenv("CHANNEL_TEST_FREQUENCY") != "" {
		frequency, err := strconv.Atoi(os.Getenv("CHANNEL_TEST_FREQUENCY"))
		if err != nil {
			logger.FatalLog("failed to parse CHANNEL_TEST_FREQUENCY: " + err.Error())
		}
		go controller.AutomaticallyTestChannels(frequency)
	}
	if os.Getenv("BATCH_UPDATE_ENABLED") == "true" {
		config.BatchUpdateEnabled = true
		logger.SysLog("batch update enabled with interval " + strconv.Itoa(config.BatchUpdateInterval) + "s")
		model.InitBatchUpdater()
	}
	if config.EnableMetric {
		logger.SysLog("metric enabled, will disable channel if too much request failed")
	}
	openai.InitTokenEncoders()
	client.Init()

	// Work runs (R3): reconcile runs interrupted by the previous process,
	// then start the persistent queue workers.
	agent.DefaultScheduler().Start()

	// Run event logs carry their own retention policy; the loop self-disables
	// when RUN_EVENT_RETENTION_DAYS is unset or zero.
	go model.RunEventRetentionLoop()
	if config.IsMasterNode {
		go model.PrivacyRetentionLoop()
	}

	controller.StartImageWorker()

	// Initialize i18n
	if err := i18n.Init(); err != nil {
		logger.FatalLog("failed to initialize i18n: " + err.Error())
	}

	// Initialize HTTP server
	server := gin.New()
	server.Use(gin.Recovery())
	// This will cause SSE not to work!!!
	//server.Use(gzip.Gzip(gzip.DefaultCompression))
	server.Use(middleware.RequestId())
	server.Use(middleware.Language())
	middleware.SetUpLogger(server)
	// Initialize session store
	store := cookie.NewStore([]byte(config.SessionSecret))
	server.Use(sessions.Sessions("session", store))

	router.SetRouter(server, buildFS)
	var port = os.Getenv("PORT")
	if port == "" {
		port = strconv.Itoa(*common.Port)
	}
	logger.SysLogf("server started on http://localhost:%s", port)
	err = server.Run(os.Getenv("LISTEN_HOST") + ":" + port)
	if err != nil {
		logger.FatalLog("failed to start HTTP server: " + err.Error())
	}
}
