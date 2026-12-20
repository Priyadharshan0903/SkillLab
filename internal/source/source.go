package source

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Priyadharshan0903/SkillLab/internal/config"
)

var (
	scpAddressPattern  = regexp.MustCompile(`^(?:[A-Za-z0-9_][\w.-]*@)?([A-Za-z0-9][\w.-]*):([^/].*)$`)
	hostPattern        = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*(\.[A-Za-z0-9-]+)*$`)
	pathSegmentPattern = regexp.MustCompile(`^[A-Za-z0-9_][\w.-]*$`)
)

type remoteAddress struct {
	host, path, cloneURL string
}

func Parse(address string) (config.Source, error) {
	address = strings.TrimSpace(address)
	if path, ok := localPath(address); ok {
		absolutePath, err := filepath.Abs(path)
		if err != nil {
			return config.Source{}, err
		}
		return config.Source{ID: absolutePath, URL: absolutePath}, nil
	}
	remote, err := parseRemote(address)
	if err != nil {
		return config.Source{}, fmt.Errorf("can't use this repo URL: %w", err)
	}
	return config.Source{ID: remote.host + "/" + remote.path, URL: remote.cloneURL}, nil
}

func localPath(address string) (string, bool) {
	if path, ok := strings.CutPrefix(address, "file://"); ok {
		return path, strings.HasPrefix(path, "/")
	}
	if path, ok := strings.CutPrefix(address, "~/"); ok {
		home, err := os.UserHomeDir()
		return filepath.Join(home, path), err == nil
	}
	isLocal := filepath.IsAbs(address) || address == "." || strings.HasPrefix(address, "./") || strings.HasPrefix(address, "../")
	return address, isLocal
}

func parseRemote(address string) (remoteAddress, error) {
	remote, err := splitRemote(address)
	if err != nil {
		return remoteAddress{}, err
	}
	remote.host = strings.ToLower(remote.host)
	remote.path = trimRepoPath(remote.path)
	if !hostPattern.MatchString(remote.host) {
		return remoteAddress{}, errors.New("the host name is not valid")
	}
	for segment := range strings.SplitSeq(remote.path, "/") {
		if !pathSegmentPattern.MatchString(segment) {
			return remoteAddress{}, errors.New("the path should look like owner/repo")
		}
	}
	return remote, nil
}

func splitRemote(address string) (remoteAddress, error) {
	if strings.Contains(address, "://") {
		return splitURL(address)
	}
	if match := scpAddressPattern.FindStringSubmatch(address); match != nil {
		return remoteAddress{host: match[1], path: match[2], cloneURL: address}, nil
	}
	host, path, found := strings.Cut(address, "/")
	if !found || !strings.Contains(host, ".") {
		return remoteAddress{}, errors.New("expected something like github.com/owner/repo or git@github.com:owner/repo.git")
	}
	path = trimRepoPath(path)
	return remoteAddress{host: host, path: path, cloneURL: "git@" + host + ":" + path + ".git"}, nil
}

func splitURL(address string) (remoteAddress, error) {
	parsed, err := url.Parse(address)
	if err != nil {
		return remoteAddress{}, errors.New("it is not a valid URL")
	}
	_, hasPassword := parsed.User.Password()
	switch {
	case parsed.Scheme != "https" && parsed.Scheme != "ssh":
		return remoteAddress{}, errors.New("only https, ssh and local repos are supported")
	case hasPassword || (parsed.Scheme == "https" && parsed.User != nil):
		return remoteAddress{}, errors.New("it contains credentials, which skl would have to store; let git's credential helper or SSH supply them")
	case parsed.RawQuery != "" || parsed.Fragment != "":
		return remoteAddress{}, errors.New("it must not contain ? or #")
	}
	return remoteAddress{host: parsed.Hostname(), path: parsed.Path, cloneURL: address}, nil
}

func trimRepoPath(path string) string {
	return strings.TrimSuffix(strings.Trim(path, "/"), ".git")
}

func SameID(a, b string) bool {
	return strings.EqualFold(a, b)
}

func Dir(home string, source config.Source) string {
	root := filepath.Join(home, ".skilllab", "sources")
	if filepath.IsAbs(source.ID) {
		hash := sha256.Sum256([]byte(source.ID))
		return filepath.Join(root, "local", filepath.Base(source.ID)+"-"+hex.EncodeToString(hash[:4]))
	}
	return filepath.Join(root, filepath.FromSlash(strings.ToLower(source.ID)))
}

func SkillDir(sourceDir, name string) (string, bool) {
	skillsDir := filepath.Join(sourceDir, "skills")
	skillDir := filepath.Join(skillsDir, name)
	if !isRealFolder(skillsDir) || !isRealFolder(skillDir) {
		return "", false
	}
	_, err := os.Stat(filepath.Join(skillDir, "SKILL.md"))
	return skillDir, err == nil
}

func isRealFolder(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir()
}
