package skill

import (
	"bytes"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
)

const (
	awsKeyPattern            = `(?:AKIA|ASIA)[A-Z0-9]{16}\b`
	githubTokenPattern       = `gh[pousr]_[A-Za-z0-9]{36,}`
	githubFineGrainedPattern = `github_pat_[A-Za-z0-9_]{60,}`
	anthropicKeyPattern      = `sk-ant-[A-Za-z0-9_-]{40,}`
	openAIKeyPattern         = `sk-proj-[A-Za-z0-9_-]{40,}`
	slackTokenPattern        = `xox[abprs]-[0-9]+-[A-Za-z0-9-]{20,}`
	googleKeyPattern         = `AIza[A-Za-z0-9_-]{35}`

	awsDocumentationKeySuffix = "EXAMPLE"
)

var (
	credentialFileNames = []string{".env", ".netrc", ".git-credentials", ".pypirc", "id_rsa", "id_dsa", "id_ecdsa", "id_ed25519"}
	sampleEnvSuffixes   = []string{".example", ".sample", ".template", ".dist"}

	privateKeyPattern  = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----\s+(?:[A-Za-z-]+: [^\n]*\s+)*[A-Za-z0-9+/=]{40,}`)
	accessTokenPattern = regexp.MustCompile(`\b(?:` + strings.Join([]string{
		awsKeyPattern, githubTokenPattern, githubFineGrainedPattern, anthropicKeyPattern,
		openAIKeyPattern, slackTokenPattern, googleKeyPattern,
	}, "|") + `)`)
)

type Secret struct {
	File   string
	Reason string
}

func Secrets(dir string) ([]Secret, error) {
	files, err := listFiles(dir)
	if err != nil {
		return nil, err
	}
	var found []Secret
	for _, file := range files {
		if isCredentialFile(path.Base(file.relativePath)) {
			found = append(found, Secret{file.relativePath, "this kind of file usually holds credentials"})
			continue
		}
		data, err := os.ReadFile(file.path)
		if err != nil {
			return nil, err
		}
		if privateKeyPattern.Match(data) {
			found = append(found, Secret{file.relativePath, "contains a private key"})
		} else if containsAccessToken(data) {
			found = append(found, Secret{file.relativePath, "contains an access token"})
		}
	}
	return found, nil
}

func isCredentialFile(name string) bool {
	name = strings.ToLower(name)
	if strings.HasPrefix(name, ".env.") {
		return !slices.ContainsFunc(sampleEnvSuffixes, func(suffix string) bool { return strings.HasSuffix(name, suffix) })
	}
	return slices.Contains(credentialFileNames, name)
}

func containsAccessToken(data []byte) bool {
	return slices.ContainsFunc(accessTokenPattern.FindAll(data, -1), func(token []byte) bool {
		return !bytes.HasSuffix(token, []byte(awsDocumentationKeySuffix))
	})
}
