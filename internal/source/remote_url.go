package source

// RemoteURL returns the URL of the repo's origin remote.
func (g Git) RemoteURL(dir string) (string, error) {
	return g.run(dir, "remote", "get-url", "origin")
}
