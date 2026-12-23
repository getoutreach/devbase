// Copyright 2026 Outreach Corporation. All Rights Reserved.

// Description: Tests for Tier 1 rule classification and *.graphql file
// discovery.

package lint

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/getoutreach/devbase/v2/internal/graphql/config"
	"github.com/vektah/gqlparser/v2/ast"
	"gotest.tools/v3/assert"
)

// writeFile writes contents to path relative to dir, creating parent
// directories as needed.
func writeFile(t *testing.T, dir, path, contents string) string {
	t.Helper()
	full := filepath.Join(dir, path)
	assert.NilError(t, os.MkdirAll(filepath.Dir(full), 0o755))
	assert.NilError(t, os.WriteFile(full, []byte(contents), 0o600))
	return full
}

// singleViolationCase is a Tier 3 rule's minimal, independently-valid SDL
// fixture: sdl violates exactly the rule under test, in isolation, and is
// expected to produce exactly one violation of it.
type singleViolationCase struct {
	name string
	sdl  string
}

// runSingleViolationCases runs cases against Files with rule enabled
// (enableRule), asserting each produces exactly one violation tagged rule
// whose error contains wantErrSubstring. It is shared by any Tier 3 rule
// whose invalid cases all report the same message shape.
func runSingleViolationCases(t *testing.T, rule, wantErrSubstring string, cases []singleViolationCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			path := writeFile(t, dir, "schema.graphql", c.sdl)

			violations, err := Files([]string{path}, enableRule(rule))
			assert.NilError(t, err)
			assert.Equal(t, len(violations), 1)
			assert.Equal(t, violations[0].Rule, rule)
			assert.ErrorContains(t, violations[0].err, wantErrSubstring)
		})
	}
}

// orderedViolationCase is a Tier 3 rule's SDL fixture, the Lint config
// to run it under, and the sequence of violation messages Files is
// expected to report, in order.
type orderedViolationCase struct {
	name         string
	sdl          string
	cfg          *config.Lint
	wantMessages []string
}

// runOrderedViolationCases runs cases against Files, asserting the
// resulting violations match wantMessages in order and are all tagged
// rule. Unlike runSingleViolationCases, it is shared by any Tier 3 rule
// whose invalid cases report more than one violation in a fixed order.
func runOrderedViolationCases(t *testing.T, rule string, cases []orderedViolationCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			path := writeFile(t, dir, "schema.graphql", c.sdl)

			violations, err := Files([]string{path}, c.cfg)
			assert.NilError(t, err)
			assert.Equal(t, len(violations), len(c.wantMessages))
			for i, want := range c.wantMessages {
				assert.Equal(t, violations[i].Rule, rule)
				assert.ErrorContains(t, violations[i].err, want)
			}
		})
	}
}

// tier1Case is a single Tier 1 rule's minimal SDL fixture: sdl violates
// exactly the rule under test, and wantErrSubstring is a substring of
// the resulting Violation's error confirming it failed for that rule,
// not some other validation.
type tier1Case struct {
	rule             string
	sdl              string
	wantErrSubstring string
}

// TestLintFilesClassifiesTier1Rules empirically confirms, for each of
// the 10 Tier 1 rules, that Files both surfaces a gqlparser parse error
// for a minimal SDL fixture violating it and tags the resulting
// Violation with that rule's name, using the gqlparser/v2 version
// pinned in go.mod.
func TestLintFilesClassifiesTier1Rules(t *testing.T) {
	cases := []tier1Case{
		{
			rule: config.RuleUniqueDirectiveNames,
			sdl: `
				directive @foo on FIELD_DEFINITION
				directive @foo on FIELD_DEFINITION
			`,
			wantErrSubstring: "Cannot redeclare directive foo.",
		},
		{
			rule: config.RuleUniqueFieldDefinitionNames,
			sdl: `
				type Foo {
					bar: String
					bar: Int
				}
			`,
			wantErrSubstring: "Field Foo.bar can only be defined once.",
		},
		{
			rule: config.RuleUniqueTypeNames,
			sdl: `
				type Foo { a: String }
				type Foo { b: String }
			`,
			wantErrSubstring: "Cannot redeclare type Foo.",
		},
		{
			rule: config.RuleUniqueEnumValueNames,
			sdl: `
				enum Foo {
					BAR
					BAR
				}
			`,
			wantErrSubstring: "Enum value Foo.BAR can only be defined once.",
		},
		{
			rule: config.RuleKnownArgumentNames,
			sdl: `
				directive @foo(arg: String) on FIELD_DEFINITION
				type Foo {
					bar: String @foo(argX: "test")
				}
			`,
			wantErrSubstring: "Undefined argument argX for directive foo.",
		},
		{
			rule: config.RuleKnownDirectives,
			sdl: `
				type Foo {
					bar: String @undefinedDirective
				}
			`,
			wantErrSubstring: "Undefined directive undefinedDirective.",
		},
		{
			rule: config.RuleKnownTypeNames,
			sdl: `
				type Foo {
					bar: UndefinedType
				}
			`,
			wantErrSubstring: "Undefined type UndefinedType.",
		},
		{
			rule: config.RuleProvidedRequiredArguments,
			sdl: `
				directive @foo(arg: String!) on FIELD_DEFINITION
				type Foo {
					bar: String @foo
				}
			`,
			wantErrSubstring: "Argument arg for directive foo cannot be null.",
		},
		{
			rule: config.RuleLoneSchemaDefinition,
			sdl: `
				schema { query: Query }
				schema { mutation: Mutation }
				type Query { a: String }
				type Mutation { a: String }
			`,
			wantErrSubstring: "Cannot have multiple schema entry points",
		},
		{
			rule: config.RuleUniqueOperationTypes,
			sdl: `
				schema {
					query: Query
					query: OtherQuery
				}
				type Query { a: String }
				type OtherQuery { a: String }
			`,
			wantErrSubstring: "There can be only one query type in schema.",
		},
		{
			rule: config.RuleUniqueOperationTypes,
			sdl: `
				schema { query: Query }
				extend schema { query: OtherQuery }
				type Query { a: String }
				type OtherQuery { a: String }
			`,
			wantErrSubstring: "There can be only one query type in schema.",
		},
	}

	for _, c := range cases {
		t.Run(c.rule, func(t *testing.T) {
			dir := t.TempDir()
			path := writeFile(t, dir, "schema.graphql", c.sdl)

			violations, err := Files([]string{path}, nil)
			assert.NilError(t, err)
			assert.Equal(t, len(violations), 1)
			assert.Equal(t, violations[0].Rule, c.rule)
			assert.ErrorContains(t, violations[0].err, c.wantErrSubstring)
		})
	}
}

// TestLintFilesCombinesMultipleFilesIntoOneSchema confirms that
// Files parses its inputs as a single schema, so a type defined in
// one file is visible when validating a reference to it in another.
func TestLintFilesCombinesMultipleFilesIntoOneSchema(t *testing.T) {
	dir := t.TempDir()
	typesPath := writeFile(t, dir, "types.graphql", `type Foo { a: String }`)
	queryPath := writeFile(t, dir, "query.graphql", `type Query { foo: Foo }`)

	violations, err := Files([]string{typesPath, queryPath}, nil)
	assert.NilError(t, err)
	assert.Equal(t, len(violations), 0)
}

// TestLintFilesUnclassifiedRule confirms that a gqlparser schema error
// outside the 9 named Tier 1 rules -- here, the reserved "__" name
// prefix gqlparser also rejects -- is still reported, tagged with
// UnclassifiedRule rather than dropped.
func TestLintFilesUnclassifiedRule(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, "schema.graphql", `type Foo { __bar: String }`)

	violations, err := Files([]string{path}, nil)
	assert.NilError(t, err)
	assert.Equal(t, len(violations), 1)
	assert.Equal(t, violations[0].Rule, UnclassifiedRule)
}

// TestLintFilesSkipsOperationDocuments confirms that a file holding only
// executable definitions (operations and fragments, such as a genqlient
// input) is not linted as schema SDL.
func TestLintFilesSkipsOperationDocuments(t *testing.T) {
	operations := map[string]string{
		"query":        `query Foo($id: ID!) { foo(id: $id) { a } }`,
		"mutation":     `mutation Foo { setFoo { a } }`,
		"subscription": `subscription Foo { foo { a } }`,
		"fragment":     `fragment FooParts on Foo { a }`,
		"shorthand":    `{ foo { a } }`,
	}
	for name, doc := range operations {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			schemaPath := writeFile(t, dir, "schema.graphql", `type Foo { a: String }`)
			opPath := writeFile(t, dir, "op.graphql", doc)

			violations, err := Files([]string{schemaPath, opPath}, nil)
			assert.NilError(t, err)
			assert.Equal(t, len(violations), 0)
		})
	}
}

// TestLintFilesReportsMixedOperationAndSchemaDocument confirms that a
// file mixing schema and executable definitions is not skipped: it is
// valid as neither a schema nor an operation document.
func TestLintFilesReportsMixedOperationAndSchemaDocument(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, "mixed.graphql", "type Foo { a: String }\nquery Q { a }")

	violations, err := Files([]string{path}, nil)
	assert.NilError(t, err)
	assert.Equal(t, len(violations), 1)
	assert.Equal(t, violations[0].Rule, UnclassifiedRule)
}

// TestWithoutOperationDocumentsKeepsSchemaAndEmptySources confirms that
// only sources with at least one operation or fragment are dropped:
// schema, empty, and comment-only sources are kept, in order.
func TestWithoutOperationDocumentsKeepsSchemaAndEmptySources(t *testing.T) {
	schema := &ast.Source{Name: "schema.graphql", Input: `type Foo { a: String }`}
	empty := &ast.Source{Name: "empty.graphql", Input: ""}
	comment := &ast.Source{Name: "comment.graphql", Input: "# nothing here"}
	operation := &ast.Source{Name: "op.graphql", Input: `query Q { a }`}

	got := withoutOperationDocuments([]*ast.Source{schema, operation, empty, comment})
	assert.DeepEqual(t, got, []*ast.Source{schema, empty, comment})
}

func TestFindGraphQLFilesSkipsExcludedAndNonGraphQLFiles(t *testing.T) {
	dir := t.TempDir()
	included := writeFile(t, dir, "schema/types.graphql", "type Foo { a: String }")
	writeFile(t, dir, "schema/shared.graphql", "type Bar { a: String }")
	writeFile(t, dir, "schema/nested/shared.graphql", "type Baz { a: String }")
	writeFile(t, dir, "schema/README.md", "not graphql")

	got, err := FindGraphQLFiles([]string{dir}, []string{"**/shared.graphql"})
	assert.NilError(t, err)
	assert.DeepEqual(t, got, []string{included})
}

func TestFindGraphQLFilesAcceptsADirectFilePath(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, "schema.graphql", "type Foo { a: String }")

	got, err := FindGraphQLFiles([]string{path}, nil)
	assert.NilError(t, err)
	assert.DeepEqual(t, got, []string{path})
}

func TestMatchGlobDoublestarMatchesAnyDepth(t *testing.T) {
	cases := []struct {
		pattern string
		path    string
		want    bool
	}{
		{"**/shared.graphql", "shared.graphql", true},
		{"**/shared.graphql", "a/b/shared.graphql", true},
		{"**/shared.graphql", "shared.graphql.bak", false},
		{"**/shared.graphql", "sharedx.graphql", false},
		{"internal/*.graphql", "internal/foo.graphql", true},
		{"internal/*.graphql", "internal/nested/foo.graphql", false},
	}

	for _, c := range cases {
		got := matchGlob(c.pattern, c.path)
		assert.Equal(t, got, c.want, "matchGlob(%q, %q)", c.pattern, c.path)
	}
}

func TestExcludesWholeDir(t *testing.T) {
	cases := []struct {
		name     string
		excludes []string
		dir      string
		want     bool
	}{
		{"trailing doublestar prunes its prefix", []string{"dist/**"}, "dist", true},
		{"trailing doublestar prunes a nested match", []string{"**/node_modules/**"}, "x/y/node_modules", true},
		{"trailing doublestar prunes a top-level match", []string{"**/node_modules/**"}, "node_modules", true},
		{"hidden directory pattern prunes .git", []string{"**/.*/**"}, ".git", true},
		{"hidden directory pattern prunes a nested hidden directory", []string{"**/.*/**"}, "a/.cache", true},
		{"hidden directory pattern keeps a visible directory", []string{"**/.*/**"}, "a/src", false},
		{"lone doublestar prunes everything", []string{"**"}, "anything/at/all", true},
		{"single star does not prune a matching directory", []string{"a/*"}, "a/x", false},
		{"file glob does not prune", []string{"dist/*.graphql"}, "dist", false},
		{"suffix glob does not prune", []string{"**/*.generated.graphql"}, "gen", false},
		{"suffix glob does not prune a directory named like the pattern", []string{"**/*.generated.graphql"}, "a/x.generated.graphql", false},
		{"inner doublestar does not prune", []string{"src/**/foo.graphql"}, "src", false},
		{"inner doublestar does not prune a nested directory", []string{"src/**/foo.graphql"}, "src/a/b", false},
		{"non-matching directory is kept", []string{"dist/**"}, "src", false},
		{"deeper directory than the prefix matches too", []string{"dist/**"}, "dist/a/b", true},
		{"any matching pattern is enough", []string{"a/*", "build/**"}, "build", true},
		{"no patterns never prunes", nil, "dist", false},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, excludesWholeDir(c.excludes, c.dir), c.want,
				"excludesWholeDir(%q, %q)", c.excludes, c.dir)
		})
	}
}

// findWithoutPruning is FindGraphQLFiles as it behaved before excluded
// directories were pruned: every directory is walked and the exclude
// patterns only ever filter file paths. It is the oracle the pruning
// tests compare against.
func findWithoutPruning(t *testing.T, root string, excludes []string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || filepath.Ext(path) != ".graphql" {
			return nil
		}
		files = appendIfIncluded(files, excludes, path)
		return nil
	})
	assert.NilError(t, err)
	slices.Sort(files)
	return files
}

// writePruningTree builds a tree that mixes directories pruned by
// trailing-doublestar patterns with ones that only look similar.
func writePruningTree(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, path := range []string{
		"schema/types.graphql",
		"schema/shared.graphql",
		"schema/nested/deep/types.graphql",
		"a/top.graphql",
		"a/x/f.graphql",
		"a/x/y/g.graphql",
		"dist/out.graphql",
		"dist/sub/out.graphql",
		"src/foo.graphql",
		"src/a/foo.graphql",
		"src/a/b/foo.graphql",
		"src/a/b/bar.graphql",
		"x/y/node_modules/pkg/schema.graphql",
		"node_modules/pkg/schema.graphql",
		".git/hooks/h.graphql",
		"pkg/.cache/c.graphql",
		"gen/a.generated.graphql",
		"gen/b.graphql",
		"notes/README.md",
	} {
		writeFile(t, dir, path, "type Foo { a: String }")
	}
	return dir
}

var pruningPatternSets = [][]string{
	nil,
	{"dist/**"},
	{"**/node_modules/**"},
	{"**/.*/**"},
	{"**/node_modules/**", "**/.*/**", "dist/**"},
	{"a/*"},
	{"a/**"},
	{"a/x/**"},
	{"dist/*.graphql"},
	{"**/*.generated.graphql"},
	{"src/**/foo.graphql"},
	{"**"},
	{"**/shared.graphql", "gen/**", "a/*"},
}

// TestFindGraphQLFilesMatchesUnprunedWalk asserts that skipping
// excluded directories never changes which files are returned, for a
// mix of patterns and for the root forms a user can pass: absolute,
// relative, "." and an uncleaned "./sub".
func TestFindGraphQLFilesMatchesUnprunedWalk(t *testing.T) {
	dir := writePruningTree(t)
	t.Chdir(dir)

	abs, err := filepath.Abs(dir)
	assert.NilError(t, err)

	for _, root := range []string{abs, ".", "./", "./src", "src", "./a/", "a/../a", "../" + filepath.Base(dir) + "/a"} {
		for _, excludes := range pruningPatternSets {
			t.Run(fmt.Sprintf("%s/%q", root, excludes), func(t *testing.T) {
				want := findWithoutPruning(t, root, excludes)
				got, err := FindGraphQLFiles([]string{root}, excludes)
				assert.NilError(t, err)
				assert.DeepEqual(t, got, want)
			})
		}
	}
}

// TestFindGraphQLFilesPruningKeepsFilesTodayKeeps pins the cases where
// pruning on a matching directory would be wrong:
//   - "a/*" matches the directory a/x but not the file a/x/f.graphql.
//   - With root ".", the root is reported as "." -- which "**/.*/**"
//     matches -- but its files are reported as "a/b", without the "./",
//     so they do not match and must still be linted.
//   - "**" matches every path, so nothing is returned.
func TestFindGraphQLFilesPruningKeepsFilesTodayKeeps(t *testing.T) {
	cases := []struct {
		name         string
		excludes     []string
		wantContains []string
		wantAbsent   []string
		wantEmpty    bool
	}{
		{
			name:         "single star pattern keeps files under a matching directory",
			excludes:     []string{"a/*"},
			wantContains: []string{"a/x/f.graphql", "a/x/y/g.graphql"},
			wantAbsent:   []string{"a/top.graphql"},
		},
		{
			name:         "hidden directory pattern keeps files when the root is dot",
			excludes:     []string{"**/.*/**"},
			wantContains: []string{"schema/types.graphql"},
			wantAbsent:   []string{".git/hooks/h.graphql", "pkg/.cache/c.graphql"},
		},
		{
			name:      "lone doublestar excludes everything",
			excludes:  []string{"**"},
			wantEmpty: true,
		},
	}

	dir := writePruningTree(t)
	t.Chdir(dir)

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := FindGraphQLFiles([]string{"."}, c.excludes)
			assert.NilError(t, err)
			if c.wantEmpty {
				assert.Equal(t, len(got), 0, "got %v", got)
			}
			for _, want := range c.wantContains {
				assert.Assert(t, slices.Contains(got, want), "%s missing from %v", want, got)
			}
			for _, absent := range c.wantAbsent {
				assert.Assert(t, !slices.Contains(got, absent), "%s unexpectedly in %v", absent, got)
			}
		})
	}
}

// TestCollectGraphQLFilesSkipsExcludedDirsButNotTheRoot checks the
// walk callback's SkipDir wiring directly, so it holds when the tests
// run as a user who can read any directory.
func TestCollectGraphQLFilesSkipsExcludedDirsButNotTheRoot(t *testing.T) {
	info, err := os.Stat(t.TempDir())
	assert.NilError(t, err)
	dir := fs.FileInfoToDirEntry(info)

	cases := []struct {
		name     string
		root     string
		path     string
		excludes []string
		want     error
	}{
		{"excluded directory is skipped", ".", "x/node_modules", []string{"**/node_modules/**"}, fs.SkipDir},
		{"directory no pattern prunes is walked", ".", "x/src", []string{"**/node_modules/**"}, nil},
		{"directory only a non-doublestar pattern matches is walked", ".", "a/x", []string{"a/*"}, nil},
		{"root matching a pattern is walked", ".", ".", []string{"**/.*/**"}, nil},
		{"uncleaned root matching a pattern is walked", "./src", "./src", []string{"**/.*/**"}, nil},
		{"root is walked even when a lone doublestar excludes it", "src", "src", []string{"**"}, nil},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var files []string
			got := collectGraphQLFiles(c.root, c.excludes, &files)(c.path, dir, nil)
			assert.Equal(t, got, c.want)
			assert.Equal(t, len(files), 0, "directories are never collected: %v", files)
		})
	}
}

// TestFindGraphQLFilesDoesNotReadExcludedDirs shows that pruning
// happens end to end: a directory nobody can read sits under an excluded
// one, and the walk would fail on it if it descended.
func TestFindGraphQLFilesDoesNotReadExcludedDirs(t *testing.T) {
	dir := t.TempDir()
	kept := writeFile(t, dir, "src/types.graphql", "type Foo { a: String }")
	writeFile(t, dir, "node_modules/pkg/schema.graphql", "type Bar { a: String }")
	locked := filepath.Join(dir, "node_modules", "locked")
	assert.NilError(t, os.Mkdir(locked, 0o755))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	assert.NilError(t, os.Chmod(locked, 0o000))
	if _, err := os.ReadDir(locked); err == nil {
		t.Skip("this user or filesystem can read a mode 000 directory, so the walk would not fail")
	}

	got, err := FindGraphQLFiles([]string{dir}, []string{"**/node_modules/**"})
	assert.NilError(t, err)
	assert.DeepEqual(t, got, []string{kept})

	// Without a trailing-doublestar pattern the walk must still read the
	// directory, so the failure is real and the test above proves pruning.
	_, err = FindGraphQLFiles([]string{dir}, []string{"**/node_modules/*"})
	assert.ErrorContains(t, err, "locked")
}

// TestMatchGlobMatchesOSSeparatedPaths matches an OS-separated path
// against a "/" pattern; the two differ only on Windows.
func TestMatchGlobMatchesOSSeparatedPaths(t *testing.T) {
	path := filepath.Join("a", "node_modules", "pkg", "f.graphql")

	assert.Assert(t, matchGlob("**/node_modules/**", path))
}
