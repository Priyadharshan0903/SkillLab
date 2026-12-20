package source

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	const id = "github.com/Owner/my-skills"
	tests := []struct{ in, id, url string }{
		{"github.com/Owner/my-skills", id, "git@github.com:Owner/my-skills.git"},
		{"GitHub.com/Owner/my-skills.git", id, "git@GitHub.com:Owner/my-skills.git"},
		{"github.com/Owner/my-skills/.git", id, "git@github.com:Owner/my-skills/.git"},
		{"git@github.com:Owner/my-skills.git", id, "git@github.com:Owner/my-skills.git"},
		{"https://github.com/Owner/my-skills", id, "https://github.com/Owner/my-skills"},
		{"https://github.com/Owner/my-skills.git/", id, "https://github.com/Owner/my-skills.git/"},
		{"ssh://git@github.com:22/Owner/my-skills.git", id, "ssh://git@github.com:22/Owner/my-skills.git"},
		{"/srv/skills", "/srv/skills", "/srv/skills"},
		{"file:///srv/skills", "/srv/skills", "/srv/skills"},
	}
	for _, tt := range tests {
		got, err := Parse(tt.in)
		if err != nil || got.ID != tt.id || got.URL != tt.url {
			t.Errorf("Parse(%q) = %+v, %v", tt.in, got, err)
		}
	}
}

func TestParseRejects(t *testing.T) {
	for _, in := range []string{
		"", "my-skills", "owner/repo", "--upload-pack=x", "-oProxyCommand=x:y",
		"http://github.com/o/r", "ext::sh -c x", "git@-oProxyCommand=x:o/r",
		"github.com/../../etc", "https://github.com/o/../r", "git@github.com:../x", "github.com/o/-r",
	} {
		if got, err := Parse(in); err == nil {
			t.Errorf("Parse(%q) = %+v, want an error", in, got)
		}
	}
}

func TestParseNeverEchoesCredentials(t *testing.T) {
	for _, in := range []string{"https://me:s3cret@github.com/o/r", "https://s3cret@github.com/o/r", "https://s3cret@github.com:bad/o/r"} {
		_, err := Parse(in)
		if err == nil || strings.Contains(err.Error(), "s3cret") {
			t.Errorf("Parse(%q) error = %v", in, err)
		}
	}
}
