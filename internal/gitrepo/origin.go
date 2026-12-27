package gitrepo

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Origin returns the raw url of the remote "origin" of the repository at
// root. ok is false when the repository has no "origin" remote. A config that
// cannot be read gives an error.
//
// A ".git" file points to a gitdir. When the gitdir has a "commondir" file
// (a worktree), the config of the common dir is read. Otherwise (a submodule)
// the config of the gitdir itself is read.
//
// @created-by T007
// @modified-by T008
// @spec FR-010, FR-011
func Origin(root string) (url string, ok bool, err error) {
	gitDir, err := resolveGitDir(root)
	if err != nil {
		return "", false, err
	}
	cfgDir, err := configDir(gitDir)
	if err != nil {
		return "", false, err
	}
	cfgPath := filepath.Join(cfgDir, "config")
	data, err := os.ReadFile(cfgPath) //nolint:gosec // path comes from the repository layout
	if err != nil {
		return "", false, fmt.Errorf("gitrepo: read config: %w", err)
	}
	url, ok, err = parseOriginURL(string(data))
	if err != nil {
		return "", false, fmt.Errorf("gitrepo: parse %s: %w", cfgPath, err)
	}
	return url, ok, nil
}

// resolveGitDir returns the folder that holds the repository data for root.
//
// @created-by T008
func resolveGitDir(root string) (string, error) {
	dotGit := filepath.Join(root, ".git")
	info, err := os.Stat(dotGit)
	if err != nil {
		return "", fmt.Errorf("gitrepo: %w", err)
	}
	if info.IsDir() {
		return dotGit, nil
	}
	data, err := os.ReadFile(dotGit) //nolint:gosec // path comes from the repository layout
	if err != nil {
		return "", fmt.Errorf("gitrepo: read .git file: %w", err)
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(data)), "\n")
	target, found := strings.CutPrefix(strings.TrimSpace(line), "gitdir:")
	if !found {
		return "", fmt.Errorf("gitrepo: %s has no gitdir line", dotGit)
	}
	target = strings.TrimSpace(target)
	if target == "" {
		return "", fmt.Errorf("gitrepo: %s has an empty gitdir", dotGit)
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(root, filepath.FromSlash(target))
	}
	return filepath.Clean(target), nil
}

// configDir returns the folder that holds "config": the common dir for a
// worktree gitdir, the gitdir itself otherwise.
//
// @created-by T008
func configDir(gitDir string) (string, error) {
	data, err := os.ReadFile(filepath.Join(gitDir, "commondir")) //nolint:gosec // path comes from the repository layout
	if os.IsNotExist(err) {
		return gitDir, nil
	}
	if err != nil {
		return "", fmt.Errorf("gitrepo: read commondir: %w", err)
	}
	common := strings.TrimSpace(string(data))
	if common == "" {
		return gitDir, nil
	}
	if !filepath.IsAbs(common) {
		common = filepath.Join(gitDir, filepath.FromSlash(common))
	}
	return filepath.Clean(common), nil
}
