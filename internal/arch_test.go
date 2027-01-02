// Package internal holds the platform's business logic. This file enforces the
// module boundaries: the platform (this module) knows no
// conversation layer and no channel app. Clients live in their own modules and
// repositories, outside this one, so the compiler already stops them from
// importing the platform's internal packages.
package internal

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// platformDirs are the module-relative roots that make up the platform
var platformDirs = []string{"cmd", "internal", "pkg"}

// bannedWords may not appear in platform identifiers or string literals (comments are allowed).
// The platform names a channel only by an opaque models.ChannelType, its endpoint by an
// opaque identifier, and a user by an address.
var bannedWords = []string{
	"whatsapp", "phone_number_id", "access_token", "waba", "business_account", "webhook_verify",
	"userphone", "user_phone", "tophone", "to_phone", "fromphone", "from_phone", "businessphone", "tenant:phone",
}

func walkPlatformFiles(t *testing.T, fn func(path string, file *ast.File, fset *token.FileSet)) {
	t.Helper()
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("resolve module root: %v", err)
	}

	for _, dir := range platformDirs {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") {
				return nil
			}
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			fn(rel, file, fset)
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
	}
}

// directDependencies are the only modules go.mod may require directly. A client
// built on the platform, or any new library, fails the test until it is added
// here, with its reason in the pull request.
var directDependencies = []string{
	// Object storage and key services (pkg/storage, pkg/vault): used only
	// when STORAGE_BACKEND or VAULT_PROVIDER selects them
	"cloud.google.com/go/kms",
	"cloud.google.com/go/storage",
	"github.com/aws/aws-sdk-go-v2",
	"github.com/aws/aws-sdk-go-v2/config",
	"github.com/aws/aws-sdk-go-v2/service/kms",
	"github.com/aws/aws-sdk-go-v2/service/s3",
	"github.com/aws/smithy-go",
	"google.golang.org/api",
	"google.golang.org/protobuf",
	// IAM database sign-in (pkg/db): used only when DB_AUTH is aws-iam or gcp-iam
	"github.com/aws/aws-sdk-go-v2/feature/rds/auth",
	"golang.org/x/oauth2",

	"github.com/anthropics/anthropic-sdk-go",
	"github.com/coreos/go-oidc/v3",
	"github.com/gin-gonic/gin",
	"github.com/go-jose/go-jose/v4",
	"github.com/google/uuid",
	"github.com/jackc/pgx/v5",
	"github.com/modelcontextprotocol/go-sdk",
	"github.com/segmentio/kafka-go",
	"go.uber.org/zap",
	"golang.org/x/sync",
	"golang.org/x/text",
}

// bannedImports are libraries of the conversation layer the platform does not use
var bannedImports = []string{"github.com/redis/go-redis"}

func TestPlatformDoesNotImportClients(t *testing.T) {
	walkPlatformFiles(t, func(path string, file *ast.File, _ *token.FileSet) {
		for _, imp := range file.Imports {
			importPath, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Errorf("%s: bad import %s", path, imp.Path.Value)
				continue
			}
			for _, m := range bannedImports {
				if importPath == m || strings.HasPrefix(importPath, m+"/") {
					t.Errorf("%s imports %s: not part of the platform", path, importPath)
				}
			}
		}
	})
}

// TestModuleIsSelfContained: the platform builds from this repository alone.
// go.mod has no replace directives and requires only the listed modules, and no
// directory below the root holds another Go module.
func TestModuleIsSelfContained(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	gomod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	inRequire := false
	for _, line := range strings.Split(string(gomod), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "replace") {
			t.Errorf("go.mod: %q: the platform must build without replace directives", line)
		}
		switch {
		case line == "require (":
			inRequire = true
			continue
		case inRequire && line == ")":
			inRequire = false
			continue
		case strings.HasPrefix(line, "require "):
			line = strings.TrimPrefix(line, "require ")
		case !inRequire:
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.Contains(line, "// indirect") {
			continue
		}
		if !slices.Contains(directDependencies, fields[0]) {
			t.Errorf("go.mod requires %s: not a listed direct dependency of the platform", fields[0])
		}
	}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "data" || d.Name() == "logs" || d.Name() == "bin") {
			return filepath.SkipDir
		}
		if !d.IsDir() && d.Name() == "go.mod" && filepath.Dir(path) != root {
			rel, _ := filepath.Rel(root, path)
			t.Errorf("%s: another Go module inside the platform repository; clients live in their own repositories", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPlatformHasNoChannelSpecificNames(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping source scan in short mode")
	}
	walkPlatformFiles(t, func(path string, file *ast.File, fset *token.FileSet) {
		if strings.HasSuffix(path, "arch_test.go") {
			return
		}
		ast.Inspect(file, func(n ast.Node) bool {
			var text string
			switch node := n.(type) {
			case *ast.Ident:
				text = node.Name
			case *ast.BasicLit:
				if node.Kind == token.STRING {
					text = node.Value
				}
			default:
				return true
			}
			lower := strings.ToLower(text)
			for _, word := range bannedWords {
				if strings.Contains(lower, word) {
					t.Errorf("%s: %q contains channel-specific word %q", fset.Position(n.Pos()), text, word)
				}
			}
			return true
		})
	})
}

// TestMigrationsAreChannelNeutral: no migration names a channel
func TestMigrationsAreChannelNeutral(t *testing.T) {
	root, err := filepath.Abs("../migrations")
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".sql") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		lower := strings.ToLower(string(data))
		for _, word := range bannedWords {
			if strings.Contains(lower, word) {
				t.Errorf("migrations/%s contains channel-specific word %q", name, word)
			}
		}
	}
}

// TestEraserRoleOnlyInErase: the database role that may delete facts is named
// only by internal/erase (and its migration), so no other code path can
// remove clinical history
func TestEraserRoleOnlyInErase(t *testing.T) {
	walkPlatformFiles(t, func(path string, file *ast.File, fset *token.FileSet) {
		if strings.HasPrefix(path, filepath.Join("internal", "erase")+string(filepath.Separator)) || strings.HasSuffix(path, "arch_test.go") {
			return
		}
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if ok && lit.Kind == token.STRING && strings.Contains(lit.Value, "noemr_eraser") {
				t.Errorf("%s: only internal/erase may use the eraser role", fset.Position(n.Pos()))
			}
			sel, ok := n.(*ast.SelectorExpr)
			if ok && sel.Sel.Name == "EraserRole" {
				t.Errorf("%s: only internal/erase may use the eraser role", fset.Position(n.Pos()))
			}
			return true
		})
	})
}
