package cli

import (
	"fmt"

	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Priyadharshan0903/SkillLab/internal/fileio"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

const (
	pullStampFile = "last-pull"
	// timeBetweenPulls keeps sessions that start close together from all
	// contacting the remote.
	timeBetweenPulls = 10 * time.Minute
	// retryAfterFailure is shorter, so that a pull that failed because the
	// network was down is tried again soon.
	retryAfterFailure = time.Minute
)

// pullState is what the background pull last did. It lives in
// ~/.skilllab/last-pull so that the next session can say when it failed.
type pullState struct {
	Tried  time.Time `json:"tried"`
	Synced time.Time `json:"synced,omitzero"`
	Error  string    `json:"error,omitempty"`
}

func (a *app) pullStatePath() string {
	return filepath.Join(a.home, ".skilllab", pullStampFile)
}

// loadPullState returns the zero state when there is no readable file.
func (a *app) loadPullState() pullState {
	var state pullState
	if err := fileio.ReadJSON(a.pullStatePath(), &state); err != nil {
		return pullState{}
	}
	return state
}

// claimPull reports whether this session should pull, and records the try.
func (a *app) claimPull(now time.Time) bool {
	state := a.loadPullState()
	wait := timeBetweenPulls
	if state.Error != "" {
		wait = retryAfterFailure
	}
	if !state.Tried.IsZero() && now.Sub(state.Tried) < wait {
		return false
	}
	state.Tried = now
	return fileio.WriteJSON(a.pullStatePath(), state) == nil
}

func (a *app) recordPull(now time.Time, pullErr error) {
	state := a.loadPullState()
	state.Tried = now
	if pullErr == nil {
		state.Synced, state.Error = now, ""
	} else {
		state.Error = oneLine(pullErr.Error())
	}
	_ = fileio.WriteJSON(a.pullStatePath(), state)
}

// oneLine keeps every line of a git error, such as the "fatal:" one, but
// joins them so the file stays readable.
func oneLine(text string) string {
	return shortenText(withoutControlCharacters(strings.Join(strings.Fields(text), " ")), 300)
}

func shortenText(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit-1]) + "…"
}

// installedCopies lists the copies, global and in the current project, that
// the library has a newer version of (behind) and the ones that were edited
// after skl installed them. A scope that can't be planned, such as a project
// that names a skill the library no longer has, is left out.
func (a *app) installedCopies() (behind, edited []target.Action) {
	scopes, err := a.scopesInUse(false, false)
	if err != nil {
		return nil, nil
	}
	for _, s := range scopes {
		actions, err := a.plan(s, nil, false)
		if err != nil {
			continue
		}
		for _, action := range actions {
			switch {
			case action.Kind == target.Updated:
				behind = append(behind, action)
			case action.IsEditedCopy():
				edited = append(edited, action)
			}
		}
	}
	return behind, edited
}

func skillNamesIn(actions []target.Action) []string {
	var names []string
	for _, action := range actions {
		names = append(names, action.Skill)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// librarySyncNotes tells the agent, at the start of a session, what the
// background pull couldn't do and which installed skills are behind the
// library. It is empty when there is nothing to say.
func (a *app) librarySyncNotes() string {
	var notes []string
	if state := a.loadPullState(); state.Error != "" {
		synced := "it has not synced yet"
		if !state.Synced.IsZero() {
			synced = "it last synced " + state.Synced.Local().Format("2 Jan 2006 15:04")
		}
		notes = append(notes, fmt.Sprintf("skl couldn't pull the skills library in the background, so %s. Tell the user to run 'skl update', which says what went wrong.", synced))
	}
	if behind, _ := a.installedCopies(); len(behind) > 0 {
		notes = append(notes, fmt.Sprintf("The library has newer versions of these installed skills: %s. Tell the user that 'skl update' gets them; don't run it yourself.",
			withoutControlCharacters(strings.Join(skillNamesIn(behind), ", "))))
	}
	if len(notes) == 0 {
		return ""
	}
	return " NOTE: " + strings.Join(notes, " ")
}

// sessionNotes loads what librarySyncNotes needs. Without skl link there is no
// background pull, so there is nothing to report.
func (a *app) sessionNotes() string {
	if err := a.loadEnvironment(); err != nil || !a.menusOn() {
		return ""
	}
	// Add or remove links for skills that changed in the last background
	// pull. This reads only local files.
	_, _, _ = a.syncMenus()
	return a.librarySyncNotes()
}

// editedCopiesHint explains a push that found nothing new while installed
// copies have edits, which skl push doesn't publish.
func (a *app) editedCopiesHint(edited []target.Action) string {
	if len(edited) == 0 {
		return ""
	}
	var lines []string
	for _, action := range edited {
		lines = append(lines, "  "+withoutControlCharacters(a.shortPath(action.Path)))
	}
	return "These installed copies have edits that aren't in the library:\n" + strings.Join(lines, "\n") +
		"\nTo publish one, run skl import --force <folder>, then skl push.\n"
}
