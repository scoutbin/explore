package main

import (
	_ "embed"
	"os"

	"github.com/scoutbin/explore/internal/app"
	"github.com/scoutbin/spine"
)

//go:embed spine.json
var manifest []byte

func main() {
	env := spine.OSEnv()
	env.OnUsageError = app.OnUsageError(env)
	os.Exit(spine.Run(spine.MustLoad(manifest), env, os.Args[1:], app.Commands(env, app.OSDeps())...))
}
