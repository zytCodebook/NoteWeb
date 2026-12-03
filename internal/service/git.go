package service

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"devknowledge/internal/fsroot"
)

const gitDeadline = 5 * time.Second
const gitOutputLimit = 8 << 20

type GitResult struct {
	Available bool         `json:"available"`
	Reason    string       `json:"reason,omitempty"`
	Scope     string       `json:"scope,omitempty"`
	Branch    string       `json:"branch,omitempty"`
	Unborn    bool         `json:"unborn,omitempty"`
	Entries   *[]GitEntry  `json:"entries,omitempty"`
	Commits   *[]GitCommit `json:"commits,omitempty"`
	Next      *int         `json:"nextOffset,omitempty"`
}

func trustedGit() string {
	candidates := []string{"/usr/bin/git", "/bin/git", "/usr/local/bin/git"}
	if runtime.GOOS == "windows" {
		candidates = []string{"C:/Program Files/Git/cmd/git.exe", "C:/Program Files (x86)/Git/cmd/git.exe"}
	}
	for _, path := range candidates {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return filepath.Clean(path)
		}
	}
	return ""
}

func gitEnv() []string {
	// The child gets OS bootstrap variables and no repository, configuration,
	// helper, pager, proxy or PATH overrides.
	var child []string
	if runtime.GOOS == "windows" {
		for _, key := range []string{"SystemRoot", "WINDIR", "SystemDrive"} {
			if value, ok := os.LookupEnv(key); ok {
				child = append(child, key+"="+value)
			}
		}
	}
	return append(child, "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "GIT_PAGER=cat",
		"GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=", "GIT_NO_REPLACE_OBJECTS=1", "GIT_ATTR_NOSYSTEM=1")
}

func safeGitConfig(body []byte) bool {
	// Reject unknown configuration so includes, filters, worktree redirects,
	// alternative ref storage and commands cannot expand the read boundary.
	section := ""
	for _, raw := range strings.Split(string(body), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.ContainsAny(line, "\\\x00\r") {
			return false
		}
		line = strings.ToLower(line)
		switch line {
		case "[core]", "[user]":
			section = line
			continue
		}
		if strings.HasPrefix(line, "[branch \"") || strings.HasPrefix(line, "[remote \"") {
			if !strings.HasSuffix(line, "\"]") || strings.Count(line, "\"") != 2 {
				return false
			}
			section = line[1:strings.IndexByte(line, ' ')]
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if !ok {
			return false
		}
		switch section {
		case "[core]":
			switch key {
			case "repositoryformatversion":
				if value != "0" {
					return false
				}
			case "bare":
				if value != "false" {
					return false
				}
			case "filemode", "logallrefupdates", "ignorecase", "precomposeunicode", "symlinks", "autocrlf", "fsmonitor":
			default:
				return false
			}
		case "[user]":
			if key != "name" && key != "email" {
				return false
			}
		case "branch":
			if key != "remote" && key != "merge" {
				return false
			}
		case "remote":
			if key != "url" && key != "fetch" {
				return false
			}
		default:
			return false
		}
	}
	return true
}

type limitedGitBuffer struct{ bytes.Buffer }

func (b *limitedGitBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > gitOutputLimit {
		return 0, errors.New("git output exceeds limit")
	}
	return b.Buffer.Write(p)
}

func runGit(ctx context.Context, exe string, root fsroot.Registration, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, exe, append([]string{"-C", root.Path, "--git-dir=" + filepath.Join(root.Path, ".git"), "--work-tree=" + root.Path,
		"--no-optional-locks", "-c", "core.fsmonitor=false", "-c", "core.quotepath=false",
		"-c", "core.attributesfile=" + os.DevNull, "-c", "core.excludesfile=" + os.DevNull, "--no-pager"}, args...)...)
	cmd.Dir = filepath.Dir(exe)
	cmd.Env = gitEnv()
	cmd.WaitDelay = 200 * time.Millisecond
	var out limitedGitBuffer
	cmd.Stdout = &out
	err := cmd.Run()
	return out.Bytes(), err
}

func (s *Workspaces) Git(ctx context.Context, id string, history bool, offset, count int) (GitResult, error) {
	r, err := s.find(id)
	if err != nil {
		return GitResult{}, err
	}
	var exe string
	if !s.missingGitForTest {
		exe = trustedGit()
	}
	return gitView(ctx, r.Root, exe, history, offset, count), nil
}

// WithMissingGitForTest exercises the real routing and service checks without
// allowing a caller to replace the trusted executable.
func WithMissingGitForTest(s *Workspaces) *Workspaces {
	if !testing.Testing() {
		panic("missing Git override is only available in tests")
	}
	s.missingGitForTest = true
	return s
}

func gitView(ctx context.Context, root fsroot.Registration, exe string, history bool, offset, count int) GitResult {
	fail := func(reason string) GitResult { return GitResult{Reason: reason} }
	if !root.Available() {
		return fail("workspace_unavailable")
	}
	if exe == "" {
		return fail("git_missing")
	}
	ctx, cancel := context.WithTimeout(ctx, gitDeadline)
	defer cancel()
	marker := filepath.Join(root.Path, ".git")
	if _, err := os.Lstat(marker); errors.Is(err, fs.ErrNotExist) {
		for dir := filepath.Dir(root.Path); ; dir = filepath.Dir(dir) {
			if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
				return fail("not_worktree_root")
			}
			if dir == filepath.Dir(dir) {
				break
			}
		}
		return fail("not_repository")
	}
	config, err := root.GitMetadata(ctx)
	if ctx.Err() != nil {
		return fail("git_timeout")
	}
	switch {
	case errors.Is(err, fsroot.ErrGitMetadata):
		return fail("git_metadata_external")
	case errors.Is(err, fsroot.ErrGitWorktree):
		return fail("git_linked_worktree")
	case errors.Is(err, fsroot.ErrGitObjects):
		return fail("git_external_objects")
	}
	if err != nil || !safeGitConfig(config) {
		return fail("unsupported_repository_layout")
	}
	run := func(args ...string) ([]byte, string) {
		data, err := runGit(ctx, exe, root, args...)
		if ctx.Err() != nil {
			return nil, "git_timeout"
		}
		if err != nil {
			return nil, "git_command_failed"
		}
		return data, ""
	}
	raw, reason := run("status", "--porcelain=v2", "--branch", "--untracked-files=normal", "-z", "--ignore-submodules=all", "--", ".")
	if reason != "" {
		return fail(reason)
	}
	branch, unborn, entries, err := parseGitStatus(raw, func(path string) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return root.CheckGitPath(path)
	})
	if ctx.Err() != nil {
		return fail("git_timeout")
	}
	if err != nil {
		return fail("git_output_invalid")
	}
	result := GitResult{Available: true, Scope: "workspace_root", Branch: branch, Unborn: unborn}
	if !history {
		result.Entries = &entries
		return result
	}
	commits := []GitCommit{}
	result.Commits = &commits
	if unborn {
		return result
	}
	count = min(max(1, count), 100)
	raw, reason = run("log", "--no-color", "--date=iso-strict", "-z", "--format=%H%x00%s%x00%an%x00%aI",
		"--max-count="+strconv.Itoa(count+1), "--skip="+strconv.Itoa(offset), "HEAD", "--")
	if reason != "" {
		return fail(reason)
	}
	commits, err = parseGitLog(raw)
	if err != nil {
		return fail("git_output_invalid")
	}
	if len(commits) > count {
		next := offset + count
		result.Next = &next
		commits = commits[:count]
	}
	return result
}
