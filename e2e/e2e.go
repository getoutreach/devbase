// Copyright 2022 Outreach Corporation. All Rights Reserved.

// Description: This is the entrypoint of the e2e runner for the devenv.

package main

import (
	"context"
	"os"

	"github.com/getoutreach/devbase/v2/internal/e2e"
	"github.com/getoutreach/gobox/pkg/exec"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

func main() {
	zerolog.SetGlobalLevel(zerolog.InfoLevel)
	log.Logger = log.Output(zerolog.ConsoleWriter{Out: os.Stderr})

	if err := e2e.Run(context.Background(), exec.NewRealExec(), e2e.OptionsFromEnv()); err != nil {
		log.Fatal().Err(err).Msg("Failed to run the e2e tests")
	}
}
