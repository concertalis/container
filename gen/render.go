package gen

import (
	"bytes"
	"fmt"
	"go/format"
	"go/types"
	"path/filepath"
	"sort"
	"strings"
)

// imports collects the packages the generated file references and remembers the
// alias each one needs. The generator's own imports may be renamed when an
// application package uses the same name; two application packages sharing a
// name remain an error.
type imports struct {
	local     string
	byName    map[string]string
	byPath    map[string]string
	owned     map[string]bool
	collision string
}

func newImports(local string) *imports {
	im := &imports{
		local:  local,
		byName: make(map[string]string),
		byPath: make(map[string]string),
		owned:  make(map[string]bool),
	}
	im.addOwned("context", "context")
	im.addOwned("errors", "errors")
	im.addOwned("fmt", "fmt")
	im.addOwned("sync", "sync")
	im.addOwned("github.com/concertalis/container", "container")
	return im
}

func (im *imports) addOwned(path, alias string) {
	im.byPath[path] = alias
	im.byName[alias] = path
	im.owned[path] = true
}

// renameOwned gives a generator import a new alias after an application package
// claimed its current one.
func (im *imports) renameOwned(path, taken string) {
	delete(im.byName, taken)
	base := taken + "gen"
	candidate := base
	for i := 2; ; i++ {
		if _, used := im.byName[candidate]; !used {
			break
		}
		candidate = fmt.Sprintf("%s%d", base, i)
	}
	im.byName[candidate] = path
	im.byPath[path] = candidate
}

func (im *imports) qualifier(pkg *types.Package) string {
	if pkg == nil || pkg.Path() == im.local {
		return ""
	}
	name := pkg.Name()
	if path, ok := im.byName[name]; ok && path != pkg.Path() {
		if im.owned[path] {
			im.renameOwned(path, name)
		} else {
			im.collision = name
			return name
		}
	}
	im.byName[name] = pkg.Path()
	im.byPath[pkg.Path()] = name
	return name
}

func (im *imports) typeString(t types.Type) (string, error) {
	rendered := types.TypeString(t, im.qualifier)
	if im.collision != "" {
		return "", fmt.Errorf("container/gen: two packages share the name %q; rename one", im.collision)
	}
	return rendered, nil
}

// splitImports separates the standard library from the modules: a first path
// element without a dot is a standard-library package.
func splitImports(paths []string) (standard, external []string) {
	for _, path := range paths {
		if strings.Contains(strings.SplitN(path, "/", 2)[0], ".") {
			external = append(external, path)
			continue
		}
		standard = append(standard, path)
	}
	return standard, external
}

// renderSource writes the generated file and hands it to go/format so the output
// is canonical regardless of how it was assembled.
func renderSource(req Request, pkg *types.Package, ordered []binding, fingerprint string) ([]byte, error) {
	im := newImports(pkg.Path())

	rendered := make([]string, len(ordered))
	index := make(map[string]int, len(ordered))
	for i, item := range ordered {
		index[item.descriptor.Provides.String()] = i
		typ, err := im.typeString(item.value)
		if err != nil {
			return nil, err
		}
		rendered[i] = typ
	}

	contextPkg := im.byPath["context"]
	errorsPkg := im.byPath["errors"]
	fmtPkg := im.byPath["fmt"]
	syncPkg := im.byPath["sync"]
	containerPkg := im.byPath["github.com/concertalis/container"]

	var body bytes.Buffer

	fmt.Fprintf(&body, "// %s is the generated container for this package.\ntype %s struct {\n\trt          *%s.Runtime\n\tmu          %s.Mutex\n\trunning     bool\n\tstarted     bool\n\tstopClaimed bool\n\tcleanupNames []string\n\tcleanups     []func() error\n",
		req.TypeName, req.TypeName, containerPkg, syncPkg)
	for i, item := range ordered {
		if item.descriptor.Accessor != "" {
			fmt.Fprintf(&body, "\tv%d %s\n", i, rendered[i])
		}
	}
	body.WriteString("}\n\n")
	fmt.Fprintf(&body, "// New%s returns a container with its own runtime.\nfunc New%s() *%s {\n\treturn &%s{rt: %s.NewRuntime()}\n}\n\n",
		req.TypeName, req.TypeName, req.TypeName, req.TypeName, containerPkg)
	fmt.Fprintf(&body, "// Runtime returns the runtime overrides attach to.\nfunc (a *%s) Runtime() *%s.Runtime {\n\treturn a.rt\n}\n\n",
		req.TypeName, containerPkg)
	for i, item := range ordered {
		if item.descriptor.Accessor == "" {
			continue
		}
		fmt.Fprintf(&body, "// %s returns the %s constructed by Start.\nfunc (a *%s) %s() (%s, error) {\n\ta.mu.Lock()\n\tdefer a.mu.Unlock()\n\tif !a.running {\n\t\tvar zero %s\n\t\treturn zero, %s.ErrNotStarted\n\t}\n\treturn a.v%d, nil\n}\n\n",
			item.descriptor.Accessor, item.descriptor.Provides.String(), req.TypeName, item.descriptor.Accessor,
			rendered[i], rendered[i], containerPkg, i)
	}

	fmt.Fprintf(&body, "// Start constructs the graph in dependency order.\nfunc (a *%s) Start(ctx %s.Context) error {\n\t_ = ctx\n\tif err := a.rt.Seal(); err != nil {\n\t\treturn err\n\t}\n\n\tvar errs []error\n\tvar (\n",
		req.TypeName, contextPkg)

	for i := range ordered {
		fmt.Fprintf(&body, "\t\tp%d %s\n", i, rendered[i])
	}
	for i := range ordered {
		fmt.Fprintf(&body, "\t\tbad%d bool\n", i)
	}
	fmt.Fprintf(&body, "\t)\n\tvar cleanupNames []string\n\tvar cleanups []func() error\n\n")

	for i, item := range ordered {
		guards := make([]string, 0, len(item.descriptor.Requires))
		for _, required := range item.descriptor.Requires {
			if at, ok := index[required.String()]; ok {
				guards = append(guards, fmt.Sprintf("bad%d", at))
			}
		}

		key := item.descriptor.Provides.String()
		if len(guards) > 0 {
			fmt.Fprintf(&body, "\tif %s {\n\t\tbad%d = true\n\t} else if override, ok := a.rt.Override(%s.Key{Type: %q}); ok {\n",
				strings.Join(guards, " || "), i, containerPkg, key)
		} else {
			fmt.Fprintf(&body, "\tif override, ok := a.rt.Override(%s.Key{Type: %q}); ok {\n", containerPkg, key)
		}
		fmt.Fprintf(&body, "\t\tif value, ok := override.(%s); ok {\n\t\t\tp%d = value\n\t\t} else {\n\t\t\tbad%d = true\n\t\t\terrs = append(errs, %s.Errorf(\"container: override for %%q has type %%T, want %%q\", %q, override, %q))\n\t\t}\n",
			rendered[i], i, i, fmtPkg, key, rendered[i])

		args := make([]string, 0, len(item.descriptor.Requires))
		for _, required := range item.descriptor.Requires {
			args = append(args, fmt.Sprintf("p%d", index[required.String()]))
		}
		call := fmt.Sprintf("%s(%s)", item.descriptor.Provider, strings.Join(args, ", "))

		switch item.form {
		case formValue:
			fmt.Fprintf(&body, "\t} else {\n\t\tp%d = %s\n\t}\n\n", i, call)
		case formError:
			fmt.Fprintf(&body, "\t} else {\n\t\tvalue, err := %s\n\t\tif err != nil {\n\t\t\tbad%d = true\n\t\t\terrs = append(errs, %s.Errorf(%q, err))\n\t\t} else {\n\t\t\tp%d = value\n\t\t}\n\t}\n\n",
				call, i, fmtPkg, item.descriptor.Provider+": %w", i)
		case formCleanup:
			fmt.Fprintf(&body, "\t} else {\n\t\tvalue, cleanup, err := %s\n\t\tif err != nil {\n\t\t\tbad%d = true\n\t\t\terrs = append(errs, %s.Errorf(%q, err))\n\t\t} else {\n\t\t\tp%d = value\n\t\t\tif cleanup != nil {\n\t\t\t\tcleanupNames = append(cleanupNames, %q)\n\t\t\t\tcleanups = append(cleanups, func() error { cleanup(); return nil })\n\t\t\t}\n\t\t}\n\t}\n\n",
				call, i, fmtPkg, item.descriptor.Provider+": %w", i, item.descriptor.Provider)
		case formCleanupError:
			fmt.Fprintf(&body, "\t} else {\n\t\tvalue, cleanup, err := %s\n\t\tif err != nil {\n\t\t\tbad%d = true\n\t\t\terrs = append(errs, %s.Errorf(%q, err))\n\t\t} else {\n\t\t\tp%d = value\n\t\t\tif cleanup != nil {\n\t\t\t\tcleanupNames = append(cleanupNames, %q)\n\t\t\t\tcleanups = append(cleanups, cleanup)\n\t\t\t}\n\t\t}\n\t}\n\n",
				call, i, fmtPkg, item.descriptor.Provider+": %w", i, item.descriptor.Provider)
		}
	}

	uses := make([]string, 0, 2*len(ordered))
	targets := make([]string, 0, 2*len(ordered))
	for i := range ordered {
		uses = append(uses, fmt.Sprintf("p%d", i), fmt.Sprintf("bad%d", i))
		targets = append(targets, "_", "_")
	}
	fmt.Fprintf(&body, "\t%s = %s\n\n", strings.Join(targets, ", "), strings.Join(uses, ", "))

	fmt.Fprintf(&body, "\tif len(errs) > 0 {\n\t\terrs = append(errs, a.runCleanups(cleanupNames, cleanups)...)\n\t\treturn %s.Join(errs...)\n\t}\n\tif err := a.rt.Unused(); err != nil {\n\t\terrs = append(errs, err)\n\t\terrs = append(errs, a.runCleanups(cleanupNames, cleanups)...)\n\t\treturn %s.Join(errs...)\n\t}\n\ta.mu.Lock()\n\ta.started = true\n\ta.running = true\n\ta.cleanupNames = cleanupNames\n\ta.cleanups = cleanups\n",
		errorsPkg, errorsPkg)
	for i, item := range ordered {
		if item.descriptor.Accessor != "" {
			fmt.Fprintf(&body, "\ta.v%d = p%d\n", i, i)
		}
	}
	fmt.Fprintf(&body, "\ta.mu.Unlock()\n\treturn nil\n}\n\n")

	fmt.Fprintf(&body, "// Stop runs every cleanup in reverse creation order and joins their errors.\n// A second call returns at once and does not wait for cleanups that are still running.\nfunc (a *%s) Stop(ctx %s.Context) error {\n\t_ = ctx\n\ta.mu.Lock()\n\tif !a.started || a.stopClaimed {\n\t\ta.mu.Unlock()\n\t\treturn nil\n\t}\n\ta.stopClaimed = true\n\ta.running = false\n\tnames := a.cleanupNames\n\tcleanups := a.cleanups\n\ta.cleanupNames = nil\n\ta.cleanups = nil\n\ta.mu.Unlock()\n\treturn %s.Join(a.runCleanups(names, cleanups)...)\n}\n\n",
		req.TypeName, contextPkg, errorsPkg)
	fmt.Fprintf(&body, "func (a *%s) runCleanups(names []string, cleanups []func() error) []error {\n\tvar errs []error\n\tfor i := len(cleanups) - 1; i >= 0; i-- {\n\t\tif cleanups[i] == nil {\n\t\t\tcontinue\n\t\t}\n\t\tif err := cleanups[i](); err != nil {\n\t\t\terrs = append(errs, %s.Errorf(\"%%s: cleanup: %%w\", names[i], err))\n\t\t}\n\t}\n\treturn errs\n}\n",
		req.TypeName, fmtPkg)

	var out bytes.Buffer
	out.WriteString("// Code generated by container/gen. DO NOT EDIT.\n")
	fmt.Fprintf(&out, "// container: fingerprint %s\n\n", fingerprint)
	fmt.Fprintf(&out, "package %s\n\n", pkg.Name())
	out.WriteString("import (\n")
	paths := make([]string, 0, len(im.byPath))
	for path := range im.byPath {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	writeImport := func(path string) {
		alias := im.byPath[path]
		if alias == filepath.Base(path) {
			fmt.Fprintf(&out, "\t%q\n", path)
			return
		}
		fmt.Fprintf(&out, "\t%s %q\n", alias, path)
	}
	standard, external := splitImports(paths)
	for _, path := range standard {
		writeImport(path)
	}
	if len(standard) > 0 && len(external) > 0 {
		out.WriteString("\n")
	}
	for _, path := range external {
		writeImport(path)
	}
	out.WriteString(")\n\n")
	out.Write(body.Bytes())

	formatted, err := format.Source(out.Bytes())
	if err != nil {
		return nil, fmt.Errorf("container/gen: format generated source: %w\n%s", err, out.String())
	}
	return formatted, nil
}
