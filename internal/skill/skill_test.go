package skill

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	tests := map[string]struct {
		in      string
		want    Skill
		wantErr string
	}{
		"list tags":       {in: "---\nname: a-b\ndescription: Does it.\ntags: [go, review]\nagents: [codex]\n---\nBody", want: Skill{Name: "a-b", Description: "Does it.", Tags: []string{"go", "review"}, Agents: []string{"codex"}}},
		"triggers":        {in: "---\nname: a\ndescription: d\ntriggers: [hello skl, 'hello, world']\nmetadata:\n  triggers: daily lesson\n---\n", want: Skill{Name: "a", Description: "d", Triggers: []string{"hello skl", "hello, world", "daily lesson"}}},
		"keywords":        {in: "---\nname: a\ndescription: d\nkeywords: [ppt]\nmetadata:\n  keywords: slides, deck\n---\n", want: Skill{Name: "a", Description: "d", Keywords: []string{"ppt", "slides", "deck"}}},
		"comma tags":      {in: "---\nname: a\ndescription: d\ntags: go, review\n---\n", want: Skill{Name: "a", Description: "d", Tags: []string{"go", "review"}}},
		"metadata tags":   {in: "---\nname: a\ndescription: d\nmetadata:\n  tags: go\n  other: \"2\"\n---\n", want: Skill{Name: "a", Description: "d", Tags: []string{"go"}}},
		"folded, CRLF":    {in: "\xef\xbb\xbf---\r\nname: a\r\ndescription: >\r\n  one\r\n  two\r\n---\r\n", want: Skill{Name: "a", Description: "one two"}},
		"rule in body":    {in: "---\nname: a\ndescription: d\n---\ntext\n---\nmore", want: Skill{Name: "a", Description: "d"}},
		"no frontmatter":  {in: "# Title", wantErr: "missing frontmatter"},
		"unclosed":        {in: "---\nname: a\n", wantErr: "never closed"},
		"empty file":      {in: "", wantErr: "missing frontmatter"},
		"no description":  {in: "---\nname: a\n---\n", wantErr: "description is empty"},
		"unquoted colon":  {in: "---\nname: a\ndescription: Use when: now\n---\n", wantErr: "put quotes"},
		"path as a name":  {in: "---\nname: ../evil\ndescription: d\n---\n", wantErr: "invalid skill name"},
		"uppercase names": {in: "---\nname: Foo\ndescription: d\n---\n", wantErr: "invalid skill name"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := parse([]byte(tt.in))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.Name != tt.want.Name || got.Description != tt.want.Description || !slices.Equal(got.Tags, tt.want.Tags) || !slices.Equal(got.Triggers, tt.want.Triggers) || !slices.Equal(got.Agents, tt.want.Agents) {
				t.Errorf("got %+v, want %+v", *got, tt.want)
			}
		})
	}
}

func TestLoadRequiresMatchingFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "other")
	write(t, filepath.Join(dir, FileName), "---\nname: a\ndescription: d\n---\n", 0o644)
	if _, err := Load(dir); err == nil || !strings.Contains(err.Error(), "must match its folder") {
		t.Errorf("error = %v", err)
	}
}

func TestHashAndCopy(t *testing.T) {
	src := filepath.Join(t.TempDir(), "a")
	write(t, filepath.Join(src, FileName), "x", 0o644)
	write(t, filepath.Join(src, "bin", "run"), "y", 0o755)
	write(t, filepath.Join(src, "scripts", "helper"), "z", 0o644)
	write(t, filepath.Join(src, "references", "r.md"), "z", 0o644)
	base := hash(t, src)

	dst := filepath.Join(t.TempDir(), "b")
	if err := copyFiles(src, dst); err != nil {
		t.Fatal(err)
	}
	if hash(t, dst) != base {
		t.Error("a copy must have the same hash")
	}
	scripts, err := Scripts(dst)
	if err != nil || !slices.Equal(scripts, []string{"bin/run", "scripts/helper"}) {
		t.Errorf("Scripts = %v, %v", scripts, err)
	}

	for _, ignored := range []string{MarkerFile, ".gitignore", ".DS_Store", "scripts/__pycache__/m.pyc"} {
		write(t, filepath.Join(dst, ignored), "n", 0o644)
	}
	if hash(t, dst) != base {
		t.Error("skl's own files and clutter must not change the hash")
	}
	if err := os.Chmod(filepath.Join(dst, FileName), 0o755); err != nil {
		t.Fatal(err)
	}
	if hash(t, dst) == base {
		t.Error("the executable bit must change the hash")
	}
}

func TestSymlinksAreRejected(t *testing.T) {
	src := filepath.Join(t.TempDir(), "a")
	write(t, filepath.Join(src, FileName), "x", 0o644)
	if err := os.Symlink("/etc/hosts", filepath.Join(src, "notes.md")); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "b")
	if err := copyFiles(src, dst); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("error = %v", err)
	}
	if _, err := os.Stat(dst); err == nil {
		t.Error("nothing should have been copied")
	}
}

func hash(t *testing.T, dir string) string {
	t.Helper()
	h, err := Hash(dir)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func write(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func TestSecrets(t *testing.T) {
	dir := t.TempDir()
	body := strings.Repeat("Ab1", 30)
	for name, content := range map[string]string{
		"SKILL.md":           "Set AKIAIOSFODNN7EXAMPLE, ghp_xxx or -----BEGIN PRIVATE KEY-----\n...\n",
		".env.example":       "TOKEN=\n",
		"assets/logo.png":    "\x89PNG\x00",
		"references/id.md":   "id_rsa",
		".env":               "A=1",
		"config/.ENV.local":  "A=1",
		"keys/id_ed25519":    "x",
		"keys/server.pem":    "-----BEGIN RSA PRIVATE KEY-----\nProc-Type: 4,ENCRYPTED\n\n" + body + "\n",
		"scripts/deploy.sh":  "TOKEN=ghp_" + body,
		"scripts/upload.py":  "key = 'AKIA" + "ABCDEFGHIJKLMNOP'",
		"references/call.md": "x-api-key: sk-ant-api03-" + body,
	} {
		write(t, filepath.Join(dir, filepath.FromSlash(name)), content, 0o644)
	}
	found, err := Secrets(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range found {
		got = append(got, s.File)
	}
	want := ".env config/.ENV.local keys/id_ed25519 keys/server.pem references/call.md scripts/deploy.sh scripts/upload.py"
	if strings.Join(got, " ") != want {
		t.Errorf("got  %s\nwant %s", strings.Join(got, " "), want)
	}
}
