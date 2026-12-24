package main

import (
	"fmt"
	"os"

	"github.com/fabcode246/deva/internal/tui"
)

func cmdTUI(cfg *config, args []string) int {
	fs := newFlagSet("tui", "tui [project]\n  interactive project browser and kanban task board")
	if _, code := parseFlags(fs, args); code >= 0 {
		return code
	}
	if fs.NArg() > 1 {
		return usageErr("tui takes at most one project")
	}
	if !isTerminal(os.Stdin) || !isTerminal(os.Stdout) {
		return failf("tui needs an interactive terminal")
	}

	reg, err := load(cfg)
	if err != nil {
		return fail(err)
	}
	if len(reg.Projects) == 0 {
		fmt.Println(dim("no projects tracked yet — try `deva add .` or `deva scan ~/dev`"))
		return 0
	}

	initial := ""
	if fs.NArg() == 1 {
		i, err := reg.ResolveIndex(fs.Arg(0))
		if err != nil {
			return fail(err)
		}
		initial = reg.Projects[i].Name
	} else if wd, err := os.Getwd(); err == nil {
		if p := projectForDir(reg, wd); p != nil {
			initial = p.Name
		}
	}

	if err := tui.Run(tui.Options{
		StorePath: cfg.storePath,
		TasksPath: cfg.tasksPath,
		Project:   initial,
	}); err != nil {
		return fail(err)
	}
	return 0
}
