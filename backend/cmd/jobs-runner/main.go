// Command jobs-runner is the scheduler and worker process. It must start after
// admin-api, which owns the plugin migrations.
package main

import (
	"context"
	"flag"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/logx"

	"dragz-admin/backend/internal/config"
	"dragz-admin/backend/internal/jobs"
	"dragz-admin/backend/internal/jobs/runner"
	"dragz-admin/backend/internal/kernel"
	"dragz-admin/backend/internal/security"
	"dragz-admin/backend/internal/store"
	"dragz-admin/backend/plugins/all"
)

var configFile = flag.String("f", "etc/jobs-runner.yaml", "the config file")

func main() {
	flag.Parse()

	var c config.Config
	conf.MustLoad(*configFile, &c, conf.UseEnv())
	logx.Must(c.Validate())

	db, err := store.Open(c.Database.Driver, c.Database.DataSource)
	logx.Must(err)
	defer db.Close()
	platformDB := db
	if dsn := c.Database.PlatformDataSource; dsn != "" && dsn != c.Database.DataSource {
		platformDB, err = store.Open(c.Database.Driver, dsn)
		logx.Must(err)
		defer platformDB.Close()
	}

	var secretBox *security.SecretBox
	if key := strings.TrimSpace(c.Security.ConfigMasterKey); key != "" {
		secretBox, err = security.NewSecretBox(key)
		logx.Must(err)
	}
	pluginRegistry, err := kernel.Build(all.All())
	logx.Must(err)
	jobRegistry, err := kernel.BuildJobRegistry(pluginRegistry.Plugins(), jobs.CoreDefinitions())
	logx.Must(err)
	compiledPlugins := make([]string, 0, len(pluginRegistry.Metas()))
	for _, meta := range pluginRegistry.Metas() {
		compiledPlugins = append(compiledPlugins, meta.ID)
	}
	pluginState := runner.NewPluginStateLoader(db, compiledPlugins)

	repo := store.NewAuthRepository(db)
	repo.SetPlatformDB(platformDB)
	tenants := store.NewTenantRepository(db)
	tenants.SetPlatformDB(platformDB)
	executor := jobs.NewExecutor(repo, db, secretBox).
		WithTenants(tenants).
		WithPlatformDB(platformDB).
		WithRegistry(jobRegistry)
	r, err := runner.NewRunner(c, repo, executor, db, jobRegistry, pluginState)
	logx.Must(err)

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	logx.Info("starting jobs-runner")
	runnerErr := make(chan error, 1)
	httpErr := make(chan error, 1)
	go func() { runnerErr <- r.Run(ctx) }()
	go func() { httpErr <- r.ServeHTTP(ctx, c.Host, c.Port, c.Metrics.Enabled) }()
	select {
	case err := <-runnerErr:
		cancel()
		if httpErrValue := <-httpErr; httpErrValue != nil {
			logx.Must(httpErrValue)
		}
		if err != nil && err != context.Canceled {
			logx.Must(err)
		}
	case err := <-httpErr:
		cancel()
		if runnerErrValue := <-runnerErr; runnerErrValue != nil && runnerErrValue != context.Canceled {
			logx.Error(runnerErrValue)
		}
		logx.Must(err)
	}
	logx.Info("jobs-runner stopped")
}
