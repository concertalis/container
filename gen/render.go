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
// alias each one needs.
type imports struct {
	local     string
	byName    map[string]string
	byPath    map[string]string
	collision string
}

func newImports(local string) *imports {
	im := &imports{
		local:  local,
		byName: make(map[string]string),
		byPath: make(map[string]string),
	}
	im.add("context", "context")
	im.add("errors", "errors")
	im.add("fmt", "fmt")
	im.add("sync", "sync")
	im.add("github.com/concertalis/container", "container")
	return im
}

func (im *imports) add(path, alias string) {
	if _, ok := im.byPath[path]; ok {
		return
	}
	im.byPath[path] = alias
	im.byName[alias] = path
}

func (im *imports) qualifier(pkg *types.Package) string {
	if pkg == nil || pkg.Path() == im.local {
		return ""
	}
	name := pkg.Name()
	if path, ok := im.byName[name]; ok && path != pkg.Path() {
		im.collision = name
		return name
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

	var body bytes.Buffer

	fmt.Fprintf(&body, "// %s is the generated container for this package.\ntype %s struct {\n\trt          *container.Runtime\n\tmu          sync.Mutex\n\trunning     bool\n\tstarted     bool\n\tstopClaimed bool\n\tcleanupNames []string\n\tcleanups     []func() error\n",
		req.TypeName, req.TypeName)
	for i, item := range ordered {
		if item.descriptor.Accessor != "" {
			fmt.Fprintf(&body, "\tv%d %s\n", i, rendered[i])
		}
	}
	body.WriteString("}\n\n")
	fmt.Fprintf(&body, "// New%s returns a container with its own runtime.\nfunc New%s() *%s {\n\treturn &%s{rt: container.NewRuntime()}\n}\n\n",
		req.TypeName, req.TypeName, req.TypeName, req.TypeName)
	fmt.Fprintf(&body, "// Runtime returns the runtime overrides attach to.\nfunc (a *%s) Runtime() *container.Runtime {\n\treturn a.rt\n}\n\n",
		req.TypeName)
	for i, item := range ordered {
		if item.descriptor.Accessor == "" {
			continue
		}
		fmt.Fprintf(&body, "// %s returns the %s constructed by Start.\nfunc (a *%s) %s() (%s, error) {\n\ta.mu.Lock()\n\tdefer a.mu.Unlock()\n\tif !a.running {\n\t\tvar zero %s\n\t\treturn zero, container.ErrNotStarted\n\t}\n\treturn a.v%d, nil\n}\n\n",
			item.descriptor.Accessor, item.descriptor.Provides.String(), req.TypeName, item.descriptor.Accessor,
			rendered[i], rendered[i], i)
	}

	fmt.Fprintf(&body, "// Start constructs the graph in dependency order.\nfunc (a *%s) Start(ctx context.Context) error {\n\t_ = ctx\n\tif err := a.rt.Seal(); err != nil {\n\t\treturn err\n\t}\n\n\tvar errs []error\n\tvar (\n",
		req.TypeName)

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
			fmt.Fprintf(&body, "\tif %s {\n\t\tbad%d = true\n\t} else if override, ok := a.rt.Override(container.Key{Type: %q}); ok {\n",
				strings.Join(guards, " || "), i, key)
		} else {
			fmt.Fprintf(&body, "\tif override, ok := a.rt.Override(container.Key{Type: %q}); ok {\n", key)
		}
		fmt.Fprintf(&body, "\t\tif value, ok := override.(%s); ok {\n\t\t\tp%d = value\n\t\t} else {\n\t\t\tbad%d = true\n\t\t\terrs = append(errs, fmt.Errorf(\"container: override for %%q has type %%T, want %%q\", %q, override, %q))\n\t\t}\n",
			rendered[i], i, i, key, rendered[i])

		args := make([]string, 0, len(item.descriptor.Requires))
		for _, required := range item.descriptor.Requires {
			args = append(args, fmt.Sprintf("p%d", index[required.String()]))
		}
		call := fmt.Sprintf("%s(%s)", item.descriptor.Provider, strings.Join(args, ", "))

		switch item.form {
		case formValue:
			fmt.Fprintf(&body, "\t} else {\n\t\tp%d = %s\n\t}\n\n", i, call)
		case formError:
			fmt.Fprintf(&body, "\t} else {\n\t\tvalue, err := %s\n\t\tif err != nil {\n\t\t\tbad%d = true\n\t\t\terrs = append(errs, fmt.Errorf(%q, err))\n\t\t} else {\n\t\t\tp%d = value\n\t\t}\n\t}\n\n",
				call, i, item.descriptor.Provider+": %w", i)
		case formCleanup:
			fmt.Fprintf(&body, "\t} else {\n\t\tvalue, cleanup, err := %s\n\t\tif err != nil {\n\t\t\tbad%d = true\n\t\t\terrs = append(errs, fmt.Errorf(%q, err))\n\t\t} else {\n\t\t\tp%d = value\n\t\t\tif cleanup != nil {\n\t\t\t\tcleanupNames = append(cleanupNames, %q)\n\t\t\t\tcleanups = append(cleanups, func() error { cleanup(); return nil })\n\t\t\t}\n\t\t}\n\t}\n\n",
				call, i, item.descriptor.Provider+": %w", i, item.descriptor.Provider)
		case formCleanupError:
			fmt.Fprintf(&body, "\t} else {\n\t\tvalue, cleanup, err := %s\n\t\tif err != nil {\n\t\t\tbad%d = true\n\t\t\terrs = append(errs, fmt.Errorf(%q, err))\n\t\t} else {\n\t\t\tp%d = value\n\t\t\tif cleanup != nil {\n\t\t\t\tcleanupNames = append(cleanupNames, %q)\n\t\t\t\tcleanups = append(cleanups, cleanup)\n\t\t\t}\n\t\t}\n\t}\n\n",
				call, i, item.descriptor.Provider+": %w", i, item.descriptor.Provider)
		}
	}

	uses := make([]string, 0, 2*len(ordered))
	targets := make([]string, 0, 2*len(ordered))
	for i := range ordered {
		uses = append(uses, fmt.Sprintf("p%d", i), fmt.Sprintf("bad%d", i))
		targets = append(targets, "_", "_")
	}
	fmt.Fprintf(&body, "\t%s = %s\n\n", strings.Join(targets, ", "), strings.Join(uses, ", "))

	fmt.Fprintf(&body, "\tif len(errs) > 0 {\n\t\terrs = append(errs, a.runCleanups(cleanupNames, cleanups)...)\n\t\treturn errors.Join(errs...)\n\t}\n\tif err := a.rt.Unused(); err != nil {\n\t\terrs = append(errs, err)\n\t\terrs = append(errs, a.runCleanups(cleanupNames, cleanups)...)\n\t\treturn errors.Join(errs...)\n\t}\n\ta.mu.Lock()\n\ta.started = true\n\ta.running = true\n\ta.cleanupNames = cleanupNames\n\ta.cleanups = cleanups\n")
	for i, item := range ordered {
		if item.descriptor.Accessor != "" {
			fmt.Fprintf(&body, "\ta.v%d = p%d\n", i, i)
		}
	}
	fmt.Fprintf(&body, "\ta.mu.Unlock()\n\treturn nil\n}\n\n")

	fmt.Fprintf(&body, "// Stop runs every cleanup in reverse creation order and joins their errors.\nfunc (a *%s) Stop(ctx context.Context) error {\n\t_ = ctx\n\ta.mu.Lock()\n\tif !a.started || a.stopClaimed {\n\t\ta.mu.Unlock()\n\t\treturn nil\n\t}\n\ta.stopClaimed = true\n\ta.running = false\n\tnames := a.cleanupNames\n\tcleanups := a.cleanups\n\ta.cleanupNames = nil\n\ta.cleanups = nil\n\ta.mu.Unlock()\n\treturn errors.Join(a.runCleanups(names, cleanups)...)\n}\n\n", req.TypeName)
	fmt.Fprintf(&body, "func (a *%s) runCleanups(names []string, cleanups []func() error) []error {\n\tvar errs []error\n\tfor i := len(cleanups) - 1; i >= 0; i-- {\n\t\tif cleanups[i] == nil {\n\t\t\tcontinue\n\t\t}\n\t\tif err := cleanups[i](); err != nil {\n\t\t\terrs = append(errs, fmt.Errorf(\"%%s: cleanup: %%w\", names[i], err))\n\t\t}\n\t}\n\treturn errs\n}\n", req.TypeName)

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
