# Glossary

## Accessor

The optional method name a descriptor gives the generated container so the composition root can reach that one constructed value after `Start`.

## Cleanup

The function a constructor may return beside its value, with signature `func()` or `func() error`, which `Stop` runs in reverse creation order.

## Descriptor

A value that names one provider, the keys it requires, the single key it provides and the lifetime its instance lives under.

## Key

A type name plus an optional qualifier, which is how the container tells two providers of the same Go type apart.

## Qualifier

The optional second half of a key that distinguishes one provider of a type from another, such as a readonly repository from a writable one.

## Lifetime

The rule that decides how long an instance lives: one per application, one per scope, or a new one per resolution.

## Singleton

The lifetime that gives an application exactly one instance, and the lifetime that may never require a scoped or transient one.

## Scoped

The lifetime that gives one instance per request, message or explicit scope.

## Transient

The lifetime that constructs a new instance on every resolution.

## Graph

The slice of descriptors a caller builds and validates, which is a value rather than a registry anything can register into by importing a package.

## Scope leak

A violation where a singleton requires a scoped or transient binding, so the long-lived object captures a short-lived one.

## Violation

A single graph problem — a duplicate provider, missing binding, cycle, scope leak or invalid descriptor — returned as a value the caller can print, test and diff.
