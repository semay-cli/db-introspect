package main

import (
	"log/slog"
	"os"

	dbintrospect "github.com/semay-cli/db-introspect"
	"github.com/semay-cli/db-introspect/internal/logging"
)

func main() {
	config, err := dbintrospect.LoadConfig()
	if err != nil {
		logging.New(os.Getenv("LOG_LEVEL"), os.Getenv("LOG_FORMAT"), os.Stdout).Error("failed to load configuration", "error", err)
		os.Exit(1)
	}
	logger := logging.New(config.LogLevel, config.LogFormat, os.Stdout)
	config.Logger = logger
	if err := run(config, logger); err != nil {
		logger.Error("db-introspect stopped", "error", err)
		os.Exit(1)
	}
}

func run(config dbintrospect.Config, logger *slog.Logger) error {
	service, err := dbintrospect.New(config)
	if err != nil {
		return err
	}
	defer service.Close()

	logger.Info("read-only database introspection service started")
	return service.Listen()
}
