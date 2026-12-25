// Package gen generates the wiring that constructs a validated container graph.
//
// The caller keeps the descriptors and the constructor functions they name. The
// generator loads the package into go/packages, resolves each constructor's
// signature through go/types, and emits plain Go that calls those constructors
// directly. Nothing is evaluated: the generated file is the only output, and it
// carries a fingerprint of its inputs. The compiler does not read that
// fingerprint: call Check from a test or a CI step to fail on a stale copy.
package gen

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"go/types"
	"maps"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/tools/go/packages"

	"github.com/concertalis/container"
)

// Request is one generator run.
type Request struct {
	// Dir is the module root; go.mod must be there.
	Dir string
	// Package is the import path of the package declaring the constructors.
	Package string
	// TypeName is the generated type, for example "App".
	TypeName string
	// Output is the file under Dir; it defaults to container_gen.go.
	Output string
	// Overlay replaces the content of files while the package loads, by
	// absolute path. A file does not have to exist. Use it when this package
	// needs another generated file that is missing or old. It writes nothing,
	// and Output is always ignored whatever Overlay says about it.
	Overlay map[string][]byte
	// Graph is the validated descriptor set.
	Graph []container.Descriptor
}

// Result is the generated file and the fingerprint of its inputs.
type Result struct {
	Fingerprint string
	Source      []byte
}

var (
	// ErrStale reports a generated file that no longer matches its inputs.
	ErrStale = errors.New("container/gen: generated file is stale")

	// ErrUnsupportedLifetime reports a Scoped descriptor. The v0.2.0 runtime
	// has no request or message scope, so generating one would silently change
	// its lifetime.
	ErrUnsupportedLifetime = errors.New("container/gen: lifetime needs a scope the v0.2.0 runtime does not have")
)

type form int

const (
	formValue form = iota + 1
	formError
	formCleanup
	formCleanupError
)

// binding is one descriptor resolved against a constructor signature.
type binding struct {
	value      types.Type
	shape      string
	params     []types.Type
	descriptor container.Descriptor
	form       form
}

// Generate resolves the graph against the request's package and returns the
// generated source and its fingerprint.
func Generate(req Request) (Result, error) {
	if req.Output == "" {
		req.Output = "container_gen.go"
	}
	if err := validate(req); err != nil {
		return Result{}, err
	}
	if violations := container.Validate(req.Graph); violations != nil {
		return Result{}, fmt.Errorf("container/gen: graph is invalid:\n%w", violations)
	}
	for _, descriptor := range req.Graph {
		if descriptor.Lifetime == container.Scoped {
			return Result{}, fmt.Errorf("%w: %s", ErrUnsupportedLifetime, descriptor.Provides)
		}
	}

	pkg, bindings, err := loadGraph(req)
	if err != nil {
		return Result{}, err
	}
	ordered, err := order(bindings)
	if err != nil {
		return Result{}, err
	}
	fingerprint := fingerprint(bindings)
	source, err := renderSource(req, pkg, ordered, fingerprint)
	if err != nil {
		return Result{}, err
	}
	return Result{Source: source, Fingerprint: fingerprint}, nil
}

func validate(req Request) error {
	if strings.TrimSpace(req.Dir) == "" {
		return errors.New("container/gen: dir: want a module directory")
	}
	if strings.TrimSpace(req.Package) == "" {
		return errors.New("container/gen: package: want an import path")
	}
	if !validTypeName(req.TypeName) {
		return fmt.Errorf("container/gen: type name %q: want an exported Go identifier", req.TypeName)
	}
	if filepath.Base(req.Output) != req.Output {
		return fmt.Errorf("container/gen: output %q: want a file name, not a path", req.Output)
	}
	if len(req.Graph) == 0 {
		return errors.New("container/gen: graph: want at least one descriptor")
	}
	return nil
}

func validTypeName(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		if i == 0 {
			if !unicode.IsUpper(r) {
				return false
			}
			continue
		}
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
			return false
		}
	}
	return true
}

func loadGraph(req Request) (*types.Package, []binding, error) {
	pkgDir, pkgName, err := locate(req)
	if err != nil {
		return nil, nil, err
	}
	outputPath := filepath.Join(pkgDir, req.Output)
	if abs, absErr := filepath.Abs(outputPath); absErr == nil {
		outputPath = abs
	}
	pkg, loadErr := loadTypes(req, outputPath, outputStub(pkgName, req.TypeName))
	if pkg == nil {
		if loadErr != nil {
			return nil, nil, loadErr
		}
		return nil, nil, fmt.Errorf("container/gen: %s has no type information", req.Package)
	}
	if loadErr == nil {
		if err = validateAccessors(req.Graph, pkg, req.TypeName); err != nil {
			return nil, nil, err
		}
		var bindings []binding
		bindings, err = resolve(req.Graph, pkg)
		if err != nil {
			return nil, nil, err
		}
		return pkg, bindings, nil
	}
	// Without accessor methods in the stub, a package that calls one fails to
	// type-check. Resolve the constructor result types, add the accessors to
	// the stub and load once more so real errors keep their own positions.
	if !hasAccessors(req.Graph) {
		return nil, nil, loadErr
	}
	if err = validateAccessors(req.Graph, pkg, req.TypeName); err != nil {
		return nil, nil, err
	}
	provisional, err := resolve(req.Graph, pkg)
	if err != nil {
		return nil, nil, loadErr
	}
	stub, err := renderStub(pkg, req.TypeName, provisional)
	if err != nil {
		return nil, nil, err
	}
	pkg, loadErr = loadTypes(req, outputPath, stub)
	if loadErr != nil {
		return nil, nil, loadErr
	}
	if pkg == nil {
		return nil, nil, fmt.Errorf("container/gen: %s has no type information", req.Package)
	}
	bindings, err := resolve(req.Graph, pkg)
	if err != nil {
		return nil, nil, err
	}
	return pkg, bindings, nil
}

func hasAccessors(graph []container.Descriptor) bool {
	for _, descriptor := range graph {
		if descriptor.Accessor != "" {
			return true
		}
	}
	return false
}

func loadTypes(req Request, outputPath string, stub []byte) (*types.Package, error) {
	// Ignore whatever the existing generated file contains: an old file can
	// stop compiling after a constructor changes, and the package may already
	// use NewApp before the first run. Replacing it with the same declarations
	// makes generation independent of that file's contents.
	overlay := make(map[string][]byte, len(req.Overlay)+1)
	maps.Copy(overlay, req.Overlay)
	overlay[filepath.Clean(outputPath)] = stub
	cfg := &packages.Config{
		Dir: req.Dir,
		Mode: packages.NeedName | packages.NeedTypes | packages.NeedImports |
			packages.NeedDeps,
		Overlay: overlay,
	}
	pkgs, err := packages.Load(cfg, req.Package)
	if err != nil {
		return nil, fmt.Errorf("container/gen: load %s: %w", req.Package, err)
	}
	if len(pkgs) != 1 {
		return nil, fmt.Errorf("container/gen: %s matched %d packages, want one", req.Package, len(pkgs))
	}
	pkg := pkgs[0]
	if len(pkg.Errors) > 0 {
		messages := make([]string, 0, len(pkg.Errors))
		for _, loadErr := range pkg.Errors {
			messages = append(messages, loadErr.Error())
		}
		return pkg.Types, fmt.Errorf("container/gen: %s does not type-check:\n%s", req.Package, strings.Join(messages, "\n"))
	}
	if pkg.Types == nil {
		return nil, fmt.Errorf("container/gen: %s has no type information", req.Package)
	}
	return pkg.Types, nil
}

// locate finds the package folder and name without type-checking it, because
// the existing generated file may not compile.
func locate(req Request) (string, string, error) {
	cfg := &packages.Config{
		Dir:  req.Dir,
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles,
	}
	pkgs, err := packages.Load(cfg, req.Package)
	if err != nil {
		return "", "", fmt.Errorf("container/gen: load %s: %w", req.Package, err)
	}
	if len(pkgs) != 1 {
		return "", "", fmt.Errorf("container/gen: %s matched %d packages, want one", req.Package, len(pkgs))
	}
	pkg := pkgs[0]
	if pkg.Name == "" {
		return "", "", fmt.Errorf("container/gen: %s has no package name", req.Package)
	}
	files := pkg.GoFiles
	if len(files) == 0 {
		files = pkg.CompiledGoFiles
	}
	// Prefer a file that is not the output being replaced, so a package whose
	// only readable file is the generated one still gets a folder.
	var dir string
	for _, file := range files {
		candidate := filepath.Dir(file)
		if filepath.Base(file) != req.Output {
			dir = candidate
			break
		}
		if dir == "" {
			dir = candidate
		}
	}
	if dir == "" {
		return "", "", fmt.Errorf("container/gen: %s has no Go files", req.Package)
	}
	return dir, pkg.Name, nil
}

func outputStub(pkgName, typeName string) []byte {
	return []byte(fmt.Sprintf(`package %s

import (
	containerstubcontext "context"

	containerstub "github.com/concertalis/container"
)

type %s struct{}

func New%s() *%s { return &%s{} }

func (*%s) Start(containerstubcontext.Context) error { return nil }
func (*%s) Stop(containerstubcontext.Context) error  { return nil }
func (*%s) Runtime() *containerstub.Runtime { return nil }
`, pkgName, typeName, typeName, typeName, typeName, typeName, typeName, typeName))
}

// validateAccessors refuses accessor names that would collide with the
// generated container's own methods or with methods the application declares
// on the generated type in another file.
func validateAccessors(graph []container.Descriptor, pkg *types.Package, typeName string) error {
	declared := map[string]bool{
		"Start":   true,
		"Stop":    true,
		"Runtime": true,
	}
	if obj := pkg.Scope().Lookup(typeName); obj != nil {
		if named, ok := types.Unalias(obj.Type()).(*types.Named); ok {
			methods := types.NewMethodSet(types.NewPointer(named))
			for method := range methods.Methods() {
				declared[method.Obj().Name()] = true
			}
		}
	}
	accessors := make(map[string][]string)
	for _, descriptor := range graph {
		if descriptor.Accessor == "" {
			continue
		}
		if declared[descriptor.Accessor] {
			return fmt.Errorf("container/gen: accessor %q on %s collides with a method on %s",
				descriptor.Accessor, descriptor.Provider, typeName)
		}
		accessors[descriptor.Accessor] = append(accessors[descriptor.Accessor], descriptor.Provider)
	}
	names := make([]string, 0, len(accessors))
	for name, providers := range accessors {
		if len(providers) > 1 {
			names = append(names, name)
		}
	}
	if len(names) > 0 {
		sort.Strings(names)
		name := names[0]
		providers := accessors[name]
		sort.Strings(providers)
		return fmt.Errorf("container/gen: accessor %q is declared by %s", name, strings.Join(providers, ", "))
	}
	return nil
}

// resolve matches every descriptor with the constructor it names.
func resolve(graph []container.Descriptor, pkg *types.Package) ([]binding, error) {
	scope := pkg.Scope()
	bindings := make([]binding, 0, len(graph))
	for _, descriptor := range graph {
		obj := scope.Lookup(descriptor.Provider)
		if obj == nil {
			return nil, fmt.Errorf("container/gen: provider %q is not declared in %s", descriptor.Provider, pkg.Path())
		}
		if !obj.Exported() {
			return nil, fmt.Errorf("container/gen: provider %q is not exported", descriptor.Provider)
		}
		fn, ok := obj.(*types.Func)
		if !ok {
			return nil, fmt.Errorf("container/gen: provider %q is not a function", descriptor.Provider)
		}
		sig, ok := fn.Type().(*types.Signature)
		if !ok {
			return nil, fmt.Errorf("container/gen: provider %q has no signature", descriptor.Provider)
		}
		if sig.Variadic() {
			return nil, fmt.Errorf("container/gen: provider %q is variadic, which v0.2.0 does not generate", descriptor.Provider)
		}

		params := sig.Params()
		if params.Len() != len(descriptor.Requires) {
			return nil, fmt.Errorf(
				"container/gen: %s takes %d parameters but requires %d keys",
				descriptor.Provider, params.Len(), len(descriptor.Requires))
		}
		resolved := binding{descriptor: descriptor}
		for i := 0; i < params.Len(); i++ {
			param := params.At(i).Type()
			got := canonical(param)
			if want := descriptor.Requires[i].String(); got != want {
				return nil, fmt.Errorf(
					"container/gen: %s parameter %d is %s but the descriptor requires %s",
					descriptor.Provider, i+1, got, want)
			}
			resolved.params = append(resolved.params, param)
		}

		value, kind, err := resultForm(descriptor.Provider, sig.Results())
		if err != nil {
			return nil, err
		}
		if got, want := canonical(value), descriptor.Provides.Type; got != want {
			return nil, fmt.Errorf(
				"container/gen: %s provides %s but the descriptor provides %s",
				descriptor.Provider, got, want)
		}
		resolved.value = value
		resolved.form = kind
		resolved.shape = shapeOf(kind)
		bindings = append(bindings, resolved)
	}
	return bindings, nil
}

func resultForm(provider string, results *types.Tuple) (types.Type, form, error) {
	errorType := types.Universe.Lookup("error").Type()
	switch results.Len() {
	case 1:
		return results.At(0).Type(), formValue, nil
	case 2:
		if !types.Identical(results.At(1).Type(), errorType) {
			return nil, 0, fmt.Errorf("container/gen: %s returns a second value that is not error", provider)
		}
		return results.At(0).Type(), formError, nil
	case 3:
		cleanupForm, ok := cleanupResult(results.At(1).Type())
		if !ok {
			return nil, 0, fmt.Errorf("container/gen: %s returns a second value that is not func() or func() error", provider)
		}
		if !types.Identical(results.At(2).Type(), errorType) {
			return nil, 0, fmt.Errorf("container/gen: %s returns a third value that is not error", provider)
		}
		return results.At(0).Type(), cleanupForm, nil
	default:
		return nil, 0, fmt.Errorf(
			"container/gen: %s returns %d values; want T, (T, error), (T, func(), error) or (T, func() error, error)",
			provider, results.Len())
	}
}

func cleanupResult(t types.Type) (form, bool) {
	sig, ok := t.(*types.Signature)
	if !ok || sig.Variadic() || sig.Params().Len() != 0 {
		return 0, false
	}
	switch sig.Results().Len() {
	case 0:
		return formCleanup, true
	case 1:
		if types.Identical(sig.Results().At(0).Type(), types.Universe.Lookup("error").Type()) {
			return formCleanupError, true
		}
	}
	return 0, false
}

func shapeOf(f form) string {
	switch f {
	case formError:
		return "T,error"
	case formCleanup:
		return "T,func(),error"
	case formCleanupError:
		return "T,func()error,error"
	default:
		return "T"
	}
}

// canonical renders a type the way a descriptor key writes it: the package name
// and the type as written, with a pointer star.
func canonical(t types.Type) string {
	return types.TypeString(t, func(pkg *types.Package) string {
		if pkg == nil {
			return ""
		}
		return pkg.Name()
	})
}

// order sorts bindings so every provider follows the ones it requires, breaking
// ties by key so two runs of the same graph agree.
func order(bindings []binding) ([]binding, error) {
	byKey := make(map[string]binding, len(bindings))
	remaining := make(map[string]int, len(bindings))
	dependents := make(map[string][]string, len(bindings))
	for _, item := range bindings {
		key := item.descriptor.Provides.String()
		byKey[key] = item
		remaining[key] = len(item.descriptor.Requires)
		for _, required := range item.descriptor.Requires {
			dependents[required.String()] = append(dependents[required.String()], key)
		}
	}

	ready := make([]string, 0, len(bindings))
	for key, count := range remaining {
		if count == 0 {
			ready = append(ready, key)
		}
	}
	sort.Strings(ready)

	ordered := make([]binding, 0, len(bindings))
	for len(ready) > 0 {
		key := ready[0]
		ready = ready[1:]
		ordered = append(ordered, byKey[key])
		for _, dependent := range dependents[key] {
			remaining[dependent]--
			if remaining[dependent] == 0 {
				ready = append(ready, dependent)
				sort.Strings(ready)
			}
		}
	}
	if len(ordered) != len(bindings) {
		return nil, errors.New("container/gen: the graph has a cycle")
	}
	return ordered, nil
}

// generatorVersion is the version of the generated code shape and fingerprint
// algorithm. Bumping it makes Check reject files produced by an older generator
// even when their descriptors and constructors did not change.
const generatorVersion = 2

// fingerprint identifies the descriptors and the constructor signatures they
// resolve to, so a changed signature changes the value.
func fingerprint(bindings []binding) string {
	sorted := append([]binding(nil), bindings...)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].descriptor.Provides.String() < sorted[j].descriptor.Provides.String()
	})

	var b strings.Builder
	fmt.Fprintf(&b, "container/gen %d\n", generatorVersion)
	for _, item := range sorted {
		params := make([]string, 0, len(item.params))
		for _, param := range item.params {
			params = append(params, canonical(param))
		}
		fmt.Fprintf(&b, "%s|%s|%s|%s|%s|%s",
			item.descriptor.Provider,
			item.descriptor.Provides.String(),
			item.descriptor.Lifetime.String(),
			strings.Join(params, ","),
			canonical(item.value),
			item.shape,
		)
		if item.descriptor.Accessor != "" {
			b.WriteString("|" + item.descriptor.Accessor)
		}
		b.WriteString("\n")
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}
