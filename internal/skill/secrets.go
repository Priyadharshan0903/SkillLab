package skill

import (
	"bytes"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
)

var (
	secretNames = []string{".env", ".netrc", ".git-credentials", ".pypirc", "id_rsa", "id_dsa", "id_ecdsa", "id_ed25519"}
	// Files like .env.example show which settings exist, without real values.
	envSamples = []string{".example", ".sample", ".template", ".dist"}

	// A key header on its own is only documentation, so look for key data too.
	privateKeyRE = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----\s+(?:[A-Za-z-]+: [^\n]*\s+)*[A-Za-z0-9+/=]{40,}`)
	tokenRE      = regexp.MustCompile(`\b(?:` + strings.Join([]string{
		`(?:AKIA|ASIA)[A-Z0-9]{16}\b`,         // AWS
		`gh[pousr]_[A-Za-z0-9]{36,}`,          // GitHub
		`github_pat_[A-Za-z0-9_]{60,}`,        // GitHub
		`sk-ant-[A-Za-z0-9_-]{40,}`,           // Anthropic
		`sk-proj-[A-Za-z0-9_-]{40,}`,          // OpenAI
		`xox[abprs]-[0-9]+-[A-Za-z0-9-]{20,}`, // Slack
		`AIza[A-Za-z0-9_-]{35}`,               // Google
	}, "|") + `)`)
)

// Secret is a file that looks like it holds a credential. It never includes the
// credential itself.
type Secret struct {
	File   string
	Reason string
}

// Secrets finds files under dir that should not be published. It catches common
// mistakes, not every possible secret.
func Secrets(dir string) ([]Secret, error) {
	list, err := files(dir)
	if err != nil {
		return nil, err
	}
	var out []Secret
	for _, f := range list {
		if secretName(path.Base(f.rel)) {
			out = append(out, Secret{f.rel, "this kind of file usually holds credentials"})
			continue
		}
		data, err := os.ReadFile(f.path)
		if err != nil {
			return nil, err
		}
		if privateKeyRE.Match(data) {
			out = append(out, Secret{f.rel, "contains a private key"})
		} else if slices.ContainsFunc(tokenRE.FindAll(data, -1), func(token []byte) bool {
			// AWS's documentation keys end in EXAMPLE.
			return !bytes.HasSuffix(token, []byte("EXAMPLE"))
		}) {
			out = append(out, Secret{f.rel, "contains an access token"})
		}
	}
	return out, nil
}

func secretName(name string) bool {
	name = strings.ToLower(name)
	if strings.HasPrefix(name, ".env.") {
		return !slices.ContainsFunc(envSamples, func(s string) bool { return strings.HasSuffix(name, s) })
	}
	return slices.Contains(secretNames, name)
}
