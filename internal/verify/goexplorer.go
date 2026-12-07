package verify

import (
	"errors"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// GoExplorer is a Go package's explorer, found by what the package's
// non-test files declare, whatever they're named: Init, and Try or
// Successors, as functions or as package-level function values, such as
// var Init = func() State {...}. The gate's harness only calls them, so an
// explorer explores wherever it's declared, and the driver's review and the
// check one size larger find it the same way (#933, #960), in different
// files: the review in every non-test file, whatever its build constraints,
// and the check in the files the sandbox's build takes.
type GoExplorer struct {
	// Files are the package's files that declare Init, Try or Successors,
	// by name, in name order.
	Files                 []string
	Init, Try, Successors bool
}

// Whole says whether the package declares a whole explorer: Init, and Try
// or Successors.
func (e GoExplorer) Whole() bool { return e.Init && (e.Try || e.Successors) }

// FindGoExplorer finds the explorer of the Go package in dir, as the
// driver's review reads it: in every non-test file, whatever its build
// constraints, since a gate on another machine may build a file this one
// leaves out, such as one for another architecture (#960). A file it can't
// read or parse is an error, never an explorer that isn't there.
func FindGoExplorer(dir string) (GoExplorer, error) {
	files, err := readGoFiles(dir, false)
	if err != nil {
		return GoExplorer{}, err
	}
	return explorerIn(files), nil
}

// goSource is one of a Go package's non-test files, read and parsed.
type goSource struct {
	name string // the file's name in the package
	src  []byte
	fset *token.FileSet
	file *ast.File
}

// goSourceError is why a Go package's files couldn't be read. Its reason
// names a file by its name in the package, never by where the package is,
// so a receipt can say it and every machine says it the same way.
type goSourceError struct {
	reason string
	err    error
}

func (e *goSourceError) Error() string {
	if e.err == nil {
		return e.reason
	}
	return e.reason + ": " + e.err.Error()
}

func (e *goSourceError) Unwrap() error { return e.err }

// sandboxBuild is the build the gate's sandbox runs a Go package with:
// Linux, on this machine's architecture, with cgo off (CGO_ENABLED=0).
var sandboxBuild = func() build.Context {
	c := build.Default
	c.GOOS, c.GOARCH, c.CgoEnabled, c.BuildTags = "linux", runtime.GOARCH, false, nil
	return c
}()

// readGoFiles reads and parses the non-test Go files in dir, in name order.
// Each must be a regular file. With built, it reads only the ones the
// sandbox's build takes on this machine, which are what the check one size
// larger explores. It leaves out a file its name or its build constraints
// exclude, such as a //go:build ignore generator or a file for another
// architecture, one that needs cgo, and one that declares another package
// than the first file the build takes (#960).
func readGoFiles(dir string, built bool) ([]goSource, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, &goSourceError{"the code package can't be read", withoutPath(err)}
	}
	var files []goSource
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		if !entry.Type().IsRegular() {
			return nil, &goSourceError{name + " isn't a regular file", nil}
		}
		if built {
			match, err := sandboxBuild.MatchFile(dir, name)
			if err != nil {
				return nil, &goSourceError{name + " doesn't parse", withoutPath(err)}
			}
			if !match {
				continue
			}
		}
		src, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, &goSourceError{name + " can't be read", withoutPath(err)}
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
		if err != nil {
			return nil, &goSourceError{name + " doesn't parse", err}
		}
		if built && (importsC(file) || len(files) > 0 && file.Name.Name != files[0].file.Name.Name) {
			continue
		}
		files = append(files, goSource{name: name, src: src, fset: fset, file: file})
	}
	return files, nil
}

// importsC says whether a Go file uses cgo, which the sandbox's build leaves
// out.
func importsC(file *ast.File) bool {
	for _, imp := range file.Imports {
		if imp.Path.Value == `"C"` {
			return true
		}
	}
	return false
}

// withoutPath is a file system error without the path it names.
func withoutPath(err error) error {
	var p *fs.PathError
	if errors.As(err, &p) {
		return p.Err
	}
	return err
}

// explorerIn finds the explorer's declarations among a package's files:
// functions, not methods, and package-level variables.
func explorerIn(files []goSource) GoExplorer {
	var e GoExplorer
	for _, f := range files {
		declares := false
		for _, decl := range f.file.Decls {
			var names []*ast.Ident
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					names = append(names, d.Name)
				}
			case *ast.GenDecl:
				if d.Tok != token.VAR {
					continue
				}
				for _, spec := range d.Specs {
					if v, ok := spec.(*ast.ValueSpec); ok {
						names = append(names, v.Names...)
					}
				}
			}
			for _, name := range names {
				switch name.Name {
				case "Init":
					e.Init, declares = true, true
				case "Try":
					e.Try, declares = true, true
				case "Successors":
					e.Successors, declares = true, true
				}
			}
		}
		if declares {
			e.Files = append(e.Files, f.name)
		}
	}
	return e
}
