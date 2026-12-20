package cli

import "strings"

func diffLines(oldText, newText string) string {
	oldLines, newLines := splitLines(oldText), splitLines(newText)
	common := commonLineCounts(oldLines, newLines)

	var diff strings.Builder
	i, j := 0, 0
	for i < len(oldLines) || j < len(newLines) {
		switch {
		case i < len(oldLines) && j < len(newLines) && oldLines[i] == newLines[j]:
			i++
			j++
		case j == len(newLines) || (i < len(oldLines) && common[i+1][j] >= common[i][j+1]):
			diff.WriteString("    - " + oldLines[i] + "\n")
			i++
		default:
			diff.WriteString("    + " + newLines[j] + "\n")
			j++
		}
	}
	return diff.String()
}

func commonLineCounts(oldLines, newLines []string) [][]int {
	counts := make([][]int, len(oldLines)+1)
	for i := range counts {
		counts[i] = make([]int, len(newLines)+1)
	}
	for i := len(oldLines) - 1; i >= 0; i-- {
		for j := len(newLines) - 1; j >= 0; j-- {
			if oldLines[i] == newLines[j] {
				counts[i][j] = counts[i+1][j+1] + 1
			} else {
				counts[i][j] = max(counts[i+1][j], counts[i][j+1])
			}
		}
	}
	return counts
}

func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}
