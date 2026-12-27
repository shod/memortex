package version_test

import (
	"bufio"
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/shod/memortex/internal/version"
)

// The tests in this file read .goreleaser.yaml and .github/workflows/release.yml, so a broken
// release config fails in CI before a tag, not during the release. Each requirement is a
// function that returns problem messages; a table test proves that each check fails on a
// broken copy of the real config.

// repoFS is the repository root. Paths in it use forward slashes.
var repoFS = os.DirFS("../..")

// Compile-time references to the link-time variables. A rename breaks the test build, so the
// ldflags names below cannot drift from the code.
var (
	_ = &version.Version
	_ = &version.Commit
	_ = &version.BuildDate
)

// stampNames are the variables that every build sets with -X.
var stampNames = []string{"Version", "Commit", "BuildDate"}

// wantTargets is the exact platform list for each binary, keyed by the `main` folder name.
var wantTargets = map[string][]string{
	"memortex":       {"darwin/arm64", "linux/amd64", "windows/amd64"},
	"memortex-tui":   {"darwin/arm64", "linux/amd64", "windows/amd64"},
	"memortex-panel": {"darwin/arm64", "linux/amd64", "windows/amd64"},
	"memortex-tray":  {"linux/amd64", "windows/amd64"},
}

// goreleaser holds only the fields of .goreleaser.yaml that the checks need.
//
// @created-by T001
type goreleaser struct {
	Env      []string `yaml:"env"`
	Builds   []build  `yaml:"builds"`
	Archives []struct {
		Formats         []string `yaml:"formats"`
		FormatOverrides []struct {
			Goos    string   `yaml:"goos"`
			Formats []string `yaml:"formats"`
		} `yaml:"format_overrides"`
		Files []string `yaml:"files"`
	} `yaml:"archives"`
	Checksum struct {
		NameTemplate string `yaml:"name_template"`
		Algorithm    string `yaml:"algorithm"`
		Disable      any    `yaml:"disable"`
	} `yaml:"checksum"`
	Changelog struct {
		Filters struct {
			Exclude []string `yaml:"exclude"`
		} `yaml:"filters"`
	} `yaml:"changelog"`
	Release struct {
		Prerelease string `yaml:"prerelease"`
	} `yaml:"release"`
}

// build is one entry of `builds`.
//
// @created-by T001
type build struct {
	ID      string       `yaml:"id"`
	Main    string       `yaml:"main"`
	Ldflags []string     `yaml:"ldflags"`
	Goos    []string     `yaml:"goos"`
	Goarch  []string     `yaml:"goarch"`
	Ignore  []ignoreRule `yaml:"ignore"`
}

// ignoreRule is one entry of a build `ignore` list.
//
// @created-by T001
type ignoreRule struct {
	Goos   string `yaml:"goos"`
	Goarch string `yaml:"goarch"`
}

// workflow holds only the fields of release.yml that the checks need.
//
// @created-by T001
type workflow struct {
	On struct {
		Push struct {
			Tags []string `yaml:"tags"`
		} `yaml:"push"`
	} `yaml:"on"`
	Jobs map[string]wfJob `yaml:"jobs"`
}

// wfJob is one job of the workflow.
//
// @created-by T001
type wfJob struct {
	Permissions map[string]string `yaml:"permissions"`
	Steps       []wfStep          `yaml:"steps"`
}

// wfStep is one step of a job.
//
// @created-by T001
type wfStep struct {
	Name string         `yaml:"name"`
	Uses string         `yaml:"uses"`
	Run  string         `yaml:"run"`
	With map[string]any `yaml:"with"`
}

// readRepoFile reads a file of the repository by a slash path.
//
// @created-by T001
func readRepoFile(t *testing.T, name string) []byte {
	t.Helper()
	data, err := fs.ReadFile(repoFS, name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return data
}

// loadGoreleaser parses the real .goreleaser.yaml into a fresh struct (aliases resolve).
//
// @created-by T001
func loadGoreleaser(t *testing.T) *goreleaser {
	t.Helper()
	var g goreleaser
	if err := yaml.Unmarshal(readRepoFile(t, ".goreleaser.yaml"), &g); err != nil {
		t.Fatalf("parse .goreleaser.yaml: %v", err)
	}
	return &g
}

// loadReleaseWorkflow parses the real release workflow into a fresh struct.
//
// @created-by T001
func loadReleaseWorkflow(t *testing.T) *workflow {
	t.Helper()
	var w workflow
	if err := yaml.Unmarshal(readRepoFile(t, ".github/workflows/release.yml"), &w); err != nil {
		t.Fatalf("parse release.yml: %v", err)
	}
	return &w
}

// modulePath reads the module path from go.mod.
//
// @created-by T001
func modulePath(t *testing.T) string {
	t.Helper()
	sc := bufio.NewScanner(bytes.NewReader(readRepoFile(t, "go.mod")))
	for sc.Scan() {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(sc.Text()), "module "); ok {
			return strings.TrimSpace(rest)
		}
	}
	t.Fatal("go.mod has no module line")
	return ""
}

// mainName returns the folder name of a build `main`, for example "memortex-tray".
//
// @created-by T001
func mainName(main string) string {
	return strings.TrimPrefix(strings.TrimPrefix(main, "./"), "cmd/")
}

// targets returns the os/arch pairs that a build produces after `ignore`.
//
// @created-by T001
func (b build) targets() []string {
	var out []string
	for _, goos := range b.Goos {
		for _, goarch := range b.Goarch {
			if !b.ignored(goos, goarch) {
				out = append(out, goos+"/"+goarch)
			}
		}
	}
	return out
}

// ignored reports whether an ignore entry matches the pair; an empty field matches any value.
//
// @created-by T001
func (b build) ignored(goos, goarch string) bool {
	for _, ig := range b.Ignore {
		if (ig.Goos == "" || ig.Goos == goos) && (ig.Goarch == "" || ig.Goarch == goarch) {
			return true
		}
	}
	return false
}

// checkBuilds covers requirement 1: platforms per binary, the Windows tray flag, main folders.
//
// @created-by T001
func checkBuilds(g *goreleaser) []string {
	var problems []string
	got := map[string][]string{}
	for _, b := range g.Builds {
		name := mainName(b.Main)
		got[name] = append(got[name], b.targets()...)
		if _, err := fs.Stat(repoFS, "cmd/"+name); err != nil {
			problems = append(problems, fmt.Sprintf("builds[%s].main: folder cmd/%s does not exist", b.ID, name))
		}
		if slices.Contains(b.targets(), "windows/amd64") && name == "memortex-tray" &&
			!slices.Contains(b.Ldflags, "-H=windowsgui") {
			problems = append(problems, fmt.Sprintf("builds[%s].ldflags: the Windows tray build needs -H=windowsgui", b.ID))
		}
	}
	for name, want := range wantTargets {
		have := slices.Clone(got[name])
		slices.Sort(have)
		have = slices.Compact(have)
		if !slices.Equal(have, want) {
			problems = append(problems, fmt.Sprintf("builds(%s).goos/goarch/ignore: platforms are %v, want %v", name, have, want))
		}
	}
	return problems
}

// checkEnv covers requirement 2: CGO_ENABLED=0 and GOWORK=off.
//
// @created-by T001
func checkEnv(g *goreleaser) []string {
	var problems []string
	for _, want := range []string{"CGO_ENABLED=0", "GOWORK=off"} {
		if !slices.Contains(g.Env, want) {
			problems = append(problems, "env: missing "+want)
		}
	}
	return problems
}

// checkVersionStamp covers requirement 3: every build sets the three version variables.
//
// @created-by T001
func checkVersionStamp(g *goreleaser, module string) []string {
	var problems []string
	for _, b := range g.Builds {
		joined := strings.Join(b.Ldflags, " ")
		for _, name := range stampNames {
			flag := "-X " + module + "/internal/version." + name + "="
			if !strings.Contains(joined, flag) {
				problems = append(problems, fmt.Sprintf("builds[%s].ldflags: missing %s", b.ID, flag))
			}
		}
	}
	return problems
}

// checkArchives covers requirement 4: formats and the archive files.
//
// @created-by T001
func checkArchives(g *goreleaser) []string {
	if len(g.Archives) == 0 {
		return []string{"archives: no archive defined"}
	}
	var problems []string
	for i, a := range g.Archives {
		if !slices.Equal(a.Formats, []string{"tar.gz"}) {
			problems = append(problems, fmt.Sprintf("archives[%d].formats: %v, want [tar.gz]", i, a.Formats))
		}
		windows := false
		for _, o := range a.FormatOverrides {
			if o.Goos != "windows" {
				continue
			}
			windows = true
			if !slices.Equal(o.Formats, []string{"zip"}) {
				problems = append(problems, fmt.Sprintf("archives[%d].format_overrides(windows).formats: %v, want [zip]", i, o.Formats))
			}
		}
		if !windows {
			problems = append(problems, fmt.Sprintf("archives[%d].format_overrides: no windows override", i))
		}
		for _, f := range a.Files {
			if _, err := fs.Stat(repoFS, f); err != nil {
				problems = append(problems, fmt.Sprintf("archives[%d].files: %s does not exist", i, f))
			}
		}
		for _, f := range []string{"LICENSE", "README.md", "docs/installation.md"} {
			if !slices.Contains(a.Files, f) {
				problems = append(problems, fmt.Sprintf("archives[%d].files: missing %s", i, f))
			}
		}
	}
	return problems
}

// checkChecksum covers requirement 5: checksums.txt with sha256, not disabled.
//
// @created-by T001
func checkChecksum(g *goreleaser) []string {
	var problems []string
	if g.Checksum.NameTemplate != "checksums.txt" {
		problems = append(problems, fmt.Sprintf("checksum.name_template: %q, want checksums.txt", g.Checksum.NameTemplate))
	}
	if g.Checksum.Algorithm != "sha256" {
		problems = append(problems, fmt.Sprintf("checksum.algorithm: %q, want sha256", g.Checksum.Algorithm))
	}
	if g.Checksum.Disable != nil && g.Checksum.Disable != false {
		problems = append(problems, "checksum.disable: checksums must not be disabled")
	}
	return problems
}

// Sample commit subjects for the changelog filters.
var (
	hiddenTypes  = []string{"docs", "test", "chore", "ci", "style"}
	visibleTypes = []string{"feat", "fix", "perf", "refactor", "build", "revert"}
)

// checkChangelog covers requirement 6: the exclude filters hide the noise and keep the rest.
//
// @created-by T001
func checkChangelog(g *goreleaser) []string {
	var filters []*regexp.Regexp
	var problems []string
	for i, expr := range g.Changelog.Filters.Exclude {
		re, err := regexp.Compile(expr)
		if err != nil {
			problems = append(problems, fmt.Sprintf("changelog.filters.exclude[%d]: invalid regexp", i))
			continue
		}
		filters = append(filters, re)
	}
	excluded := func(subject string) bool {
		return slices.ContainsFunc(filters, func(re *regexp.Regexp) bool { return re.MatchString(subject) })
	}
	hidden := []string{"chore(scoop): memortex v1.0.0"}
	for _, typ := range hiddenTypes {
		hidden = append(hidden, typ+": x", typ+"(t001): x")
	}
	for _, s := range hidden {
		if !excluded(s) {
			problems = append(problems, fmt.Sprintf("changelog.filters.exclude: subject %q must be excluded", s))
		}
	}
	for _, typ := range visibleTypes {
		for _, s := range []string{typ + ": x", typ + "(t002): x"} {
			if excluded(s) {
				problems = append(problems, fmt.Sprintf("changelog.filters.exclude: subject %q must stay in the changelog", s))
			}
		}
	}
	return problems
}

// checkRelease covers requirement 7: prerelease is auto.
//
// @created-by T001
func checkRelease(g *goreleaser) []string {
	if g.Release.Prerelease != "auto" {
		return []string{fmt.Sprintf("release.prerelease: %q, want auto", g.Release.Prerelease)}
	}
	return nil
}

// checkWorkflow covers requirement 8: trigger, checkout depth, permissions and step order.
//
// @created-by T001
func checkWorkflow(w *workflow) []string {
	var problems []string
	if !slices.Equal(w.On.Push.Tags, []string{"v*"}) {
		problems = append(problems, fmt.Sprintf("on.push.tags: %v, want [v*]", w.On.Push.Tags))
	}
	job, ok := w.Jobs["release"]
	if !ok {
		return append(problems, "jobs.release: job is missing")
	}
	if job.Permissions["contents"] != "write" {
		problems = append(problems, "jobs.release.permissions.contents: want write")
	}
	checkout := slices.IndexFunc(job.Steps, func(s wfStep) bool { return strings.HasPrefix(s.Uses, "actions/checkout@") })
	if checkout < 0 {
		problems = append(problems, "jobs.release.steps: no checkout step")
	} else if fmt.Sprint(job.Steps[checkout].With["fetch-depth"]) != "0" {
		problems = append(problems, "jobs.release.steps.checkout.with.fetch-depth: want 0")
	}
	gate := slices.IndexFunc(job.Steps, func(s wfStep) bool { return strings.Contains(s.Run, "mise run check") })
	rel := slices.IndexFunc(job.Steps, func(s wfStep) bool { return strings.Contains(s.Run, "goreleaser release") })
	switch {
	case gate < 0:
		problems = append(problems, "jobs.release.steps: no `mise run check` step")
	case rel < 0:
		problems = append(problems, "jobs.release.steps: no `goreleaser release` step")
	case gate > rel:
		problems = append(problems, "jobs.release.steps: `mise run check` must run before `goreleaser release`")
	}
	if rel >= 0 && !strings.Contains(job.Steps[rel].Run, "--clean") {
		problems = append(problems, "jobs.release.steps.goreleaser.run: missing --clean")
	}
	return problems
}

// allProblems runs every check on one pair of configs.
//
// @created-by T001
func allProblems(g *goreleaser, w *workflow, module string) []string {
	var problems []string
	problems = append(problems, checkBuilds(g)...)
	problems = append(problems, checkEnv(g)...)
	problems = append(problems, checkVersionStamp(g, module)...)
	problems = append(problems, checkArchives(g)...)
	problems = append(problems, checkChecksum(g)...)
	problems = append(problems, checkChangelog(g)...)
	problems = append(problems, checkRelease(g)...)
	problems = append(problems, checkWorkflow(w)...)
	return problems
}

// TestReleaseConfigIsValid runs every check on the real files and expects no problem.
//
// @created-by T001
func TestReleaseConfigIsValid(t *testing.T) {
	problems := allProblems(loadGoreleaser(t), loadReleaseWorkflow(t), modulePath(t))
	for _, p := range problems {
		t.Error(p)
	}
}

// buildByID returns a pointer to the build with the given id, or stops the test.
//
// @created-by T001
func buildByID(t *testing.T, g *goreleaser, id string) *build {
	t.Helper()
	for i := range g.Builds {
		if g.Builds[i].ID == id {
			return &g.Builds[i]
		}
	}
	t.Fatalf("no build with id %s", id)
	return nil
}

// editRelease changes the release job of the workflow.
//
// @created-by T001
func editRelease(w *workflow, edit func(j *wfJob)) {
	j := w.Jobs["release"]
	edit(&j)
	w.Jobs["release"] = j
}

// stepIndex returns the index of the first step whose run contains the text.
//
// @created-by T001
func stepIndex(t *testing.T, j *wfJob, text string) int {
	t.Helper()
	i := slices.IndexFunc(j.Steps, func(s wfStep) bool { return strings.Contains(s.Run, text) })
	if i < 0 {
		t.Fatalf("no step that runs %q", text)
	}
	return i
}

// TestReleaseConfigChecksCatchBreakage breaks a fresh copy of the real config in one way per
// case and expects a problem that names the broken field.
//
// @created-by T001
func TestReleaseConfigChecksCatchBreakage(t *testing.T) {
	module := modulePath(t)
	cases := []struct {
		name   string
		mutate func(t *testing.T, g *goreleaser, w *workflow)
		want   string
	}{
		{"drop the Windows tray build", func(t *testing.T, g *goreleaser, _ *workflow) {
			g.Builds = slices.DeleteFunc(g.Builds, func(b build) bool { return b.ID == "memortex-tray-windows" })
		}, "builds(memortex-tray)"},
		{"add darwin/amd64 to the core binary", func(t *testing.T, g *goreleaser, _ *workflow) {
			b := buildByID(t, g, "memortex")
			b.Ignore = slices.DeleteFunc(b.Ignore, func(i ignoreRule) bool { return i.Goos == "darwin" })
		}, "builds(memortex)"},
		{"drop darwin/arm64 from the TUI binary", func(t *testing.T, g *goreleaser, _ *workflow) {
			b := buildByID(t, g, "memortex-tui")
			b.Goos = slices.DeleteFunc(b.Goos, func(s string) bool { return s == "darwin" })
		}, "builds(memortex-tui)"},
		{"build the tray for darwin", func(t *testing.T, g *goreleaser, _ *workflow) {
			b := buildByID(t, g, "memortex-tray-linux")
			b.Goos = append(b.Goos, "darwin")
			b.Goarch = []string{"arm64", "amd64"}
		}, "builds(memortex-tray)"},
		{"remove -H=windowsgui", func(t *testing.T, g *goreleaser, _ *workflow) {
			b := buildByID(t, g, "memortex-tray-windows")
			b.Ldflags = slices.DeleteFunc(b.Ldflags, func(s string) bool { return s == "-H=windowsgui" })
		}, "-H=windowsgui"},
		{"point a build at a missing main folder", func(t *testing.T, g *goreleaser, _ *workflow) {
			buildByID(t, g, "memortex-panel").Main = "./cmd/memortex-missing"
		}, "does not exist"},
		{"change the ldflags package path", func(t *testing.T, g *goreleaser, _ *workflow) {
			b := buildByID(t, g, "memortex")
			for i := range b.Ldflags {
				b.Ldflags[i] = strings.ReplaceAll(b.Ldflags[i], "/internal/version.", "/internal/versions.")
			}
		}, "builds[memortex].ldflags"},
		{"drop one stamped variable", func(t *testing.T, g *goreleaser, _ *workflow) {
			b := buildByID(t, g, "memortex-tui")
			for i := range b.Ldflags {
				b.Ldflags[i] = strings.ReplaceAll(b.Ldflags[i], "BuildDate=", "Built=")
			}
		}, "BuildDate="},
		{"drop GOWORK=off", func(t *testing.T, g *goreleaser, _ *workflow) {
			g.Env = slices.DeleteFunc(g.Env, func(s string) bool { return s == "GOWORK=off" })
		}, "GOWORK=off"},
		{"drop CGO_ENABLED=0", func(t *testing.T, g *goreleaser, _ *workflow) {
			g.Env = slices.DeleteFunc(g.Env, func(s string) bool { return s == "CGO_ENABLED=0" })
		}, "CGO_ENABLED=0"},
		{"set the default archive format to zip", func(t *testing.T, g *goreleaser, _ *workflow) {
			g.Archives[0].Formats = []string{"zip"}
		}, "archives[0].formats"},
		{"set the Windows archive format to tar.gz", func(t *testing.T, g *goreleaser, _ *workflow) {
			g.Archives[0].FormatOverrides[0].Formats = []string{"tar.gz"}
		}, "format_overrides(windows)"},
		{"list a missing archive file", func(t *testing.T, g *goreleaser, _ *workflow) {
			g.Archives[0].Files = append(g.Archives[0].Files, "docs/no-such-file.md")
		}, "no-such-file.md"},
		{"drop an archive file", func(t *testing.T, g *goreleaser, _ *workflow) {
			g.Archives[0].Files = []string{"LICENSE", "README.md"}
		}, "docs/installation.md"},
		{"disable checksums", func(t *testing.T, g *goreleaser, _ *workflow) {
			g.Checksum.Disable = true
		}, "checksum.disable"},
		{"rename the checksum file", func(t *testing.T, g *goreleaser, _ *workflow) {
			g.Checksum.NameTemplate = "sums.txt"
		}, "checksum.name_template"},
		{"change the checksum algorithm", func(t *testing.T, g *goreleaser, _ *workflow) {
			g.Checksum.Algorithm = "md5"
		}, "checksum.algorithm"},
		{"add a ^feat changelog filter", func(t *testing.T, g *goreleaser, _ *workflow) {
			g.Changelog.Filters.Exclude = append(g.Changelog.Filters.Exclude, "^feat")
		}, "changelog.filters.exclude"},
		{"remove the ^chore changelog filter", func(t *testing.T, g *goreleaser, _ *workflow) {
			g.Changelog.Filters.Exclude = slices.DeleteFunc(g.Changelog.Filters.Exclude, func(s string) bool { return s == "^chore" })
		}, "changelog.filters.exclude"},
		{"add an unanchored fix filter", func(t *testing.T, g *goreleaser, _ *workflow) {
			g.Changelog.Filters.Exclude = append(g.Changelog.Filters.Exclude, "fix")
		}, "changelog.filters.exclude"},
		{"set prerelease to true", func(t *testing.T, g *goreleaser, _ *workflow) {
			g.Release.Prerelease = "true"
		}, "release.prerelease"},
		{"change the tag trigger", func(t *testing.T, g *goreleaser, w *workflow) {
			w.On.Push.Tags = []string{"release-*"}
		}, "on.push.tags"},
		{"change the checkout depth", func(t *testing.T, g *goreleaser, w *workflow) {
			editRelease(w, func(j *wfJob) {
				for i := range j.Steps {
					if strings.HasPrefix(j.Steps[i].Uses, "actions/checkout@") {
						j.Steps[i].With["fetch-depth"] = 1
					}
				}
			})
		}, "fetch-depth"},
		{"set contents permission to read", func(t *testing.T, g *goreleaser, w *workflow) {
			editRelease(w, func(j *wfJob) { j.Permissions["contents"] = "read" })
		}, "permissions.contents"},
		{"run the check step after the release step", func(t *testing.T, g *goreleaser, w *workflow) {
			editRelease(w, func(j *wfJob) {
				a, b := stepIndex(t, j, "mise run check"), stepIndex(t, j, "goreleaser release")
				j.Steps[a], j.Steps[b] = j.Steps[b], j.Steps[a]
			})
		}, "must run before"},
		{"remove the check step", func(t *testing.T, g *goreleaser, w *workflow) {
			editRelease(w, func(j *wfJob) {
				i := stepIndex(t, j, "mise run check")
				j.Steps = slices.Delete(j.Steps, i, i+1)
			})
		}, "mise run check"},
		{"release without --clean", func(t *testing.T, g *goreleaser, w *workflow) {
			editRelease(w, func(j *wfJob) {
				i := stepIndex(t, j, "goreleaser release")
				j.Steps[i].Run = strings.ReplaceAll(j.Steps[i].Run, " --clean", "")
			})
		}, "--clean"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, w := loadGoreleaser(t), loadReleaseWorkflow(t)
			tc.mutate(t, g, w)
			problems := allProblems(g, w, module)
			if len(problems) == 0 {
				t.Fatal("the checks found no problem in a broken config")
			}
			if !slices.ContainsFunc(problems, func(p string) bool { return strings.Contains(p, tc.want) }) {
				t.Fatalf("no problem names %q; problems: %v", tc.want, problems)
			}
		})
	}
}
