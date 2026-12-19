// Command skl installs agent skills from git repos into each project.
package main

import (
	"os"

	"github.com/Priyadharshan0903/SkillLab/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
