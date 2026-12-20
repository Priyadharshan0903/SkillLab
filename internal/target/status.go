package target

import "github.com/Priyadharshan0903/SkillLab/internal/skill"

type Status string

const (
	UpToDate       Status = "up_to_date"
	OutOfDate      Status = "out_of_date"
	Edited         Status = "edited"
	Unmanaged      Status = "unmanaged"
	Missing        Status = "missing"
	MissingRemote  Status = "missing_remote"
	Unpublished    Status = "unpublished"
	PendingRemoval Status = "pending_removal"
)

func Compare(installedDir, libraryDir string) (Status, error) {
	state, installedHash, err := inspect(installedDir)
	switch {
	case err != nil:
		return "", err
	case state == unmanaged:
		return Unmanaged, nil
	case state == edited:
		return Edited, nil
	case libraryDir == "":
		return MissingRemote, nil
	case state == absent:
		return Missing, nil
	}
	libraryHash, err := skill.Hash(libraryDir)
	if err != nil {
		return "", err
	}
	if installedHash == libraryHash {
		return UpToDate, nil
	}
	return OutOfDate, nil
}
