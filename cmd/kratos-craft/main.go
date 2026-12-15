package main

import (
	"os"

	"github.com/yhagus/kratos-craft/internal/cli"
)

func main() {
	if err := cli.NewCommand().Execute(); err != nil {
		os.Exit(1)
	}
}
