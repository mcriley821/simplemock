package main

import (
	"bytes"
	"flag"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/packages"
)

func TestUsage(t *testing.T) {
	original := flag.CommandLine
	t.Cleanup(func() { flag.CommandLine = original })
	flag.CommandLine = flag.NewFlagSet("simplemock", flag.ContinueOnError)

	var out bytes.Buffer
	flag.CommandLine.SetOutput(&out)
	flag.String("iface", "", "interface to mock")
	usage()

	assert.True(t, strings.HasPrefix(out.String(), usageLine[1:]))
	assert.Contains(t, out.String(), "-iface string")
	assert.NotContains(t, out.String(), longHelp)
}

func TestTypeString(t *testing.T) {
	ioReader := func() types.Type {
		pkg := types.NewPackage("io", "io")
		iface := types.NewInterfaceType(nil, nil)
		iface.Complete()
		return types.NewNamed(types.NewTypeName(token.NoPos, pkg, "Reader", nil), iface, nil)
	}()

	tests := []struct {
		name string
		typ  types.Type
		want string
	}{
		{"int", types.Typ[types.Int], "int"},
		{"string", types.Typ[types.String], "string"},
		{"bool", types.Typ[types.Bool], "bool"},
		{"byte/uint8", types.Typ[types.Byte], "uint8"},
		{"[]byte/[]uint8", types.NewSlice(types.Typ[types.Byte]), "[]uint8"},
		{"map[string]int", types.NewMap(types.Typ[types.String], types.Typ[types.Int]), "map[string]int"},
		{"*int", types.NewPointer(types.Typ[types.Int]), "*int"},
		{"error", types.Universe.Lookup("error").Type(), "error"},
		{"io.Reader", ioReader, "io.Reader"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, typeString(tc.typ))
		})
	}
}

func TestSignature(t *testing.T) {
	noPos := token.NoPos
	intType := types.Typ[types.Int]
	errType := types.Universe.Lookup("error").Type()
	byteSlice := types.NewSlice(types.Typ[types.Byte])
	strType := types.Typ[types.String]

	tests := []struct {
		name string
		sig  *types.Signature
		want string
	}{
		{
			"no params no results",
			types.NewSignatureType(nil, nil, nil, nil, nil, false),
			"()",
		},
		{
			"no params one result",
			types.NewSignatureType(nil, nil, nil, nil,
				types.NewTuple(types.NewVar(noPos, nil, "", intType)),
				false),
			"() int",
		},
		{
			"no params two results",
			types.NewSignatureType(nil, nil, nil, nil,
				types.NewTuple(
					types.NewVar(noPos, nil, "", intType),
					types.NewVar(noPos, nil, "", errType),
				),
				false),
			"() (int, error)",
		},
		{
			"named param",
			types.NewSignatureType(nil, nil, nil,
				types.NewTuple(types.NewVar(noPos, nil, "n", intType)),
				nil, false),
			"(n int)",
		},
		{
			"unnamed param",
			types.NewSignatureType(nil, nil, nil,
				types.NewTuple(types.NewVar(noPos, nil, "", byteSlice)),
				types.NewTuple(
					types.NewVar(noPos, nil, "", intType),
					types.NewVar(noPos, nil, "", errType),
				),
				false),
			"(arg0 []uint8) (int, error)",
		},
		{
			"multiple named params",
			types.NewSignatureType(nil, nil, nil,
				types.NewTuple(
					types.NewVar(noPos, nil, "a", strType),
					types.NewVar(noPos, nil, "b", strType),
				),
				nil, false),
			"(a string, b string)",
		},
		{
			"variadic named",
			types.NewSignatureType(nil, nil, nil,
				types.NewTuple(types.NewVar(noPos, nil, "args", types.NewSlice(intType))),
				nil, true),
			"(args ...int)",
		},
		{
			"variadic unnamed",
			types.NewSignatureType(nil, nil, nil,
				types.NewTuple(types.NewVar(noPos, nil, "", types.NewSlice(strType))),
				nil, true),
			"(arg0 ...string)",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, signature(tc.sig))
		})
	}
}

func TestDefaultedArgs(t *testing.T) {
	noPos := token.NoPos
	intType := types.Typ[types.Int]
	strType := types.Typ[types.String]

	tests := []struct {
		name string
		sig  *types.Signature
		want string
	}{
		{
			"no params",
			types.NewSignatureType(nil, nil, nil, nil, nil, false),
			"",
		},
		{
			"named params",
			types.NewSignatureType(nil, nil, nil,
				types.NewTuple(
					types.NewVar(noPos, nil, "a", intType),
					types.NewVar(noPos, nil, "b", intType),
				),
				nil, false),
			"a, b",
		},
		{
			"unnamed params",
			types.NewSignatureType(nil, nil, nil,
				types.NewTuple(
					types.NewVar(noPos, nil, "", intType),
					types.NewVar(noPos, nil, "", strType),
				),
				nil, false),
			"arg0, arg1",
		},
		{
			"mixed named and unnamed",
			types.NewSignatureType(nil, nil, nil,
				types.NewTuple(
					types.NewVar(noPos, nil, "a", intType),
					types.NewVar(noPos, nil, "", strType),
				),
				nil, false),
			"a, arg1",
		},
		{
			"variadic named",
			types.NewSignatureType(nil, nil, nil,
				types.NewTuple(types.NewVar(noPos, nil, "args", types.NewSlice(intType))),
				nil, true),
			"args...",
		},
		{
			"variadic unnamed",
			types.NewSignatureType(nil, nil, nil,
				types.NewTuple(types.NewVar(noPos, nil, "", types.NewSlice(strType))),
				nil, true),
			"arg0...",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, defaultedArgs(tc.sig))
		})
	}
}

func TestRelativeTo(t *testing.T) {
	mainPkg := types.NewPackage("main", "main")
	ioPkg := types.NewPackage("io", "io")

	tests := []struct {
		name string
		pkg  *types.Package
		want string
	}{
		{"main package returns empty string", mainPkg, ""},
		{"non-main package returns package name", ioPkg, "io"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, relativeTo(tc.pkg))
		})
	}
}

func TestInterfaceVisitor(t *testing.T) {
	const source = `package sample
import "io"

type Service interface {
	Copy(io.Reader, io.Reader) error
}`

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "sample.go", source, 0)
	require.NoError(t, err)
	info := &types.Info{
		Uses: make(map[*ast.Ident]types.Object),
		Defs: make(map[*ast.Ident]types.Object),
	}
	conf := types.Config{Importer: importer.Default()}
	pkg, err := conf.Check("sample", fset, []*ast.File{file}, info)
	require.NoError(t, err)

	spec := file.Decls[1].(*ast.GenDecl).Specs[0].(*ast.TypeSpec)
	method := spec.Type.(*ast.InterfaceType).Methods.List[0].Type.(*ast.FuncType)
	reader := method.Params.List[0].Type.(*ast.SelectorExpr).Sel
	builtin := method.Results.List[0].Type
	ioPkg := pkg.Imports()[0]

	for _, tc := range []struct {
		name string
		node ast.Node
		want []*types.Package
	}{
		{"use of imported type", reader, []*types.Package{ioPkg}},
		{"definition of local type", spec.Name, []*types.Package{pkg}},
		{"builtin has no package", builtin, nil},
		{"walk interface and deduplicate packages", spec, []*types.Package{pkg, ioPkg}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := &interfaceVisitor{info: info, pkgs: make(map[*types.Package]struct{})}
			ast.Walk(v, tc.node)
			require.Len(t, v.pkgs, len(tc.want))
			for _, want := range tc.want {
				require.Contains(t, v.pkgs, want)
			}
		})
	}
}

func TestFindSourcePkg(t *testing.T) {
	pkgA := &packages.Package{GoFiles: []string{"/a/foo.go", "/a/bar.go"}}
	pkgB := &packages.Package{GoFiles: []string{"/b/baz.go"}}

	tests := []struct {
		name     string
		pkgs     []*packages.Package
		absInput string
		want     *packages.Package
	}{
		{"no packages", nil, "/a/foo.go", nil},
		{"no match", []*packages.Package{pkgA, pkgB}, "/c/other.go", nil},
		{"match in first package", []*packages.Package{pkgA, pkgB}, "/a/foo.go", pkgA},
		{"match second file in first package", []*packages.Package{pkgA, pkgB}, "/a/bar.go", pkgA},
		{"match in second package", []*packages.Package{pkgA, pkgB}, "/b/baz.go", pkgB},
		{"returns first match", []*packages.Package{pkgA, pkgB}, "/a/foo.go", pkgA},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, findSourcePkg(tc.pkgs, tc.absInput))
		})
	}
}

func TestConstraintString(t *testing.T) {
	emptyIface := func() *types.Interface {
		i := types.NewInterfaceType(nil, nil)
		i.Complete()
		return i
	}()

	ioReaderNamed := func() types.Type {
		pkg := types.NewPackage("io", "io")
		iface := types.NewInterfaceType(nil, nil)
		iface.Complete()
		return types.NewNamed(types.NewTypeName(token.NoPos, pkg, "Reader", nil), iface, nil)
	}()

	comparableType := types.Universe.Lookup("comparable").Type()

	tests := []struct {
		name string
		typ  types.Type
		want string
	}{
		{"empty interface yields any", emptyIface, "any"},
		{"named interface uses package-qualified name", ioReaderNamed, "io.Reader"},
		{"comparable predeclared interface", comparableType, "comparable"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, constraintString(tc.typ))
		})
	}
}

func TestTypeParamDecl(t *testing.T) {
	tests := []struct {
		name   string
		params []typeParam
		want   string
	}{
		{"nil params", nil, ""},
		{"empty params", []typeParam{}, ""},
		{"single any", []typeParam{{Name: "T", Constraint: "any"}}, "[T any]"},
		{"single comparable", []typeParam{{Name: "T", Constraint: "comparable"}}, "[T comparable]"},
		{"two params", []typeParam{{Name: "K", Constraint: "comparable"}, {Name: "V", Constraint: "any"}}, "[K comparable, V any]"},
		{"named constraint", []typeParam{{Name: "T", Constraint: "io.Reader"}}, "[T io.Reader]"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, typeParamDecl(tc.params))
		})
	}
}

func TestTypeParamUse(t *testing.T) {
	tests := []struct {
		name   string
		params []typeParam
		want   string
	}{
		{"nil params", nil, ""},
		{"empty params", []typeParam{}, ""},
		{"single param", []typeParam{{Name: "T", Constraint: "any"}}, "[T]"},
		{"two params", []typeParam{{Name: "K", Constraint: "comparable"}, {Name: "V", Constraint: "any"}}, "[K, V]"},
		{"constraint is not included", []typeParam{{Name: "T", Constraint: "io.Reader"}}, "[T]"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, typeParamUse(tc.params))
		})
	}
}

func TestHelp(t *testing.T) {
	original := flag.CommandLine
	t.Cleanup(func() { flag.CommandLine = original })
	flag.CommandLine = flag.NewFlagSet("simplemock", flag.ContinueOnError)

	var out bytes.Buffer
	flag.CommandLine.SetOutput(&out)
	help()

	assert.True(t, strings.HasPrefix(out.String(), usageLine[1:]))
	assert.True(t, strings.HasSuffix(out.String(), longHelp))
}
