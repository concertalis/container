// Package container builds an application's dependency graph from explicit
// descriptors: a provider, the keys it needs and the key it provides, under a
// lifetime.
//
// The package validates a graph before anything is constructed — duplicate
// providers, missing bindings, cycles and scope leaks — and returns every
// violation it finds rather than the first. It never resolves a service through
// a package-level registry or a global lookup: instantiation belongs to the
// application's composition root, which is also where a request-scoped value
// may live.
package container
