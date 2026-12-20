package cli

import (
	"fmt"
	"strings"

	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

type result struct {
	Scope   string          `json:"scope"`
	Root    string          `json:"root"`
	Actions []target.Action `json:"actions"`
	Warning string          `json:"warning,omitempty"`
}

func newResult(s *scope, actions []target.Action) result {
	return result{Scope: s.kind(), Root: s.root, Actions: append([]target.Action{}, actions...)}
}

func conflictsIn(actions []target.Action) []target.Action {
	var conflicts []target.Action
	for _, action := range actions {
		if action.Kind == target.Conflict {
			conflicts = append(conflicts, action)
		}
	}
	return conflicts
}

func (a *app) report(results ...result) error {
	return a.reportWithFiles(nil, results...)
}

func (a *app) reportWithFiles(files []fileChange, results ...result) error {
	conflictCount := 0
	for i := range results {
		conflictCount += len(conflictsIn(results[i].Actions))
		results[i].Warning = a.rememberSyncedProject(results[i])
	}
	output := map[string]any{"ok": conflictCount == 0, "results": append([]result{}, results...)}
	if len(files) > 0 {
		output["files"] = files
	}
	a.print(output, func() {
		for _, file := range files {
			a.printf("%-9s  %s\n", file.Action, a.shortPath(file.Path))
		}
		for _, r := range results {
			a.printResult(r)
		}
		if conflictCount > 0 {
			a.printf("\nLeft alone: %d. See the reasons above.\n", conflictCount)
		}
	})
	if conflictCount > 0 {
		return errAlreadyReported
	}
	return nil
}

func (a *app) rememberSyncedProject(r result) (warning string) {
	if r.Scope != "project" || len(conflictsIn(r.Actions)) > 0 {
		return ""
	}
	if err := a.rememberProject(r.Root); err != nil {
		return fmt.Sprintf("Project synced, but could not register it for --all: %v", err)
	}
	return ""
}

func (a *app) printResult(r result) {
	upToDate := true
	for _, action := range r.Actions {
		if action.Kind == target.Unchanged {
			continue
		}
		upToDate = false
		a.printf("%-9s  %s  (%s)\n", action.Kind, a.shortPath(action.Path), strings.Join(action.Agents, ", "))
		if action.Reason != "" {
			a.printf("           %s\n", action.Reason)
		}
		for _, script := range action.Scripts {
			a.printf("           contains a script, not run: %s\n", withoutControlCharacters(script))
		}
	}
	if upToDate {
		a.printf("The %s skills are up to date.\n", r.Scope)
	}
	if r.Warning != "" {
		a.printf("Warning: %s\n", withoutControlCharacters(r.Warning))
	}
}
