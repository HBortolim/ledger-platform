package arch

import (
	"bufio"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The helpers in this file are copied into each Go service's arch package. Each service is its own
// module, so sharing them would add a cross-module dependency for ~100 lines of stdlib code.

// rule describes what one package of the service may import.
type rule struct {
	// internal lists the service's own packages (relative to the module root, e.g. "internal/domain")
	// this package may import. Anything else under the module path is a violation.
	internal []string
	// externalOnly, when set, is an allow-list of third-party import prefixes; any other non-stdlib
	// import is a violation. Use it for packages that must stay pure, such as domain.
	externalOnly []string
	// forbidden lists import prefixes this package must never use (stdlib or third party).
	forbidden []string
}

// moduleRoot is the service's module directory, seen from this test package.
const moduleRoot = ".."

// otherServices are module paths of sibling services. go.work makes importing them compile, so the
// tests forbid it explicitly.
var otherServices = []string{
	"github.com/HBortolim/ledger-platform/services/",
}

func modulePath(t *testing.T) string {
	t.Helper()
	f, err := os.Open(filepath.Join(moduleRoot, "go.mod"))
	if err != nil {
		t.Fatalf("open go.mod: %v", err)
	}
	defer func() { _ = f.Close() }()
	s := bufio.NewScanner(f)
	for s.Scan() {
		if line := strings.TrimSpace(s.Text()); strings.HasPrefix(line, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "module "))
		}
	}
	if err := s.Err(); err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	t.Fatal("no module line in go.mod")
	return ""
}

// loadImports returns, for every package directory under internal/ and cmd/, the set of imports
// used by its non-test Go files. Keys are directories relative to the module root.
func loadImports(t *testing.T) map[string]map[string]bool {
	t.Helper()
	pkgs := map[string]map[string]bool{}
	fset := token.NewFileSet()
	for _, top := range []string{"internal", "cmd"} {
		root := filepath.Join(moduleRoot, top)
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(moduleRoot, filepath.Dir(path))
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if pkgs[rel] == nil {
				pkgs[rel] = map[string]bool{}
			}
			for _, imp := range file.Imports {
				p, _ := strconv.Unquote(imp.Path.Value)
				pkgs[rel][p] = true
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}
	return pkgs
}

func isStdlib(importPath string) bool {
	first, _, _ := strings.Cut(importPath, "/")
	return !strings.Contains(first, ".")
}

func hasPrefix(importPath string, prefixes []string) bool {
	for _, p := range prefixes {
		if importPath == p || strings.HasPrefix(importPath, strings.TrimSuffix(p, "/")+"/") {
			return true
		}
	}
	return false
}

// checkRules fails the test for every import that breaks the rules, and for every package that has
// no rule (new packages must declare where they sit in the architecture).
func checkRules(t *testing.T, rules map[string]rule) {
	t.Helper()
	mod := modulePath(t)
	pkgs := loadImports(t)

	dirs := make([]string, 0, len(pkgs))
	for d := range pkgs {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)

	for _, dir := range dirs {
		r, ok := rules[dir]
		if !ok {
			t.Errorf("%s: no architecture rule; add it to the rules map in arch_test.go", dir)
			continue
		}
		imports := make([]string, 0, len(pkgs[dir]))
		for imp := range pkgs[dir] {
			imports = append(imports, imp)
		}
		sort.Strings(imports)

		for _, imp := range imports {
			switch {
			case strings.HasPrefix(imp, mod+"/"):
				own := strings.TrimPrefix(imp, mod+"/")
				if !hasPrefix(own, r.internal) {
					t.Errorf("%s must not import %s", dir, own)
				}
			case hasPrefix(imp, otherServices):
				t.Errorf("%s must not import another service's module: %s", dir, imp)
			case hasPrefix(imp, r.forbidden):
				t.Errorf("%s must not import %s", dir, imp)
			case r.externalOnly != nil && !isStdlib(imp) && !hasPrefix(imp, r.externalOnly):
				t.Errorf("%s may only use stdlib and %v, but imports %s", dir, r.externalOnly, imp)
			}
		}
	}

	for dir := range rules {
		if _, ok := pkgs[dir]; !ok {
			t.Errorf("rule for %s matches no package; remove or rename it", dir)
		}
	}
}
