package container_test

import (
	"errors"
	"fmt"

	"github.com/concertalis/container"
)

func Example() {
	graph := []container.Descriptor{
		{Provider: "NewUserRepository", Provides: container.Key{Type: "*app.UserRepository"}, Lifetime: container.Singleton},
		{Provider: "NewUserService", Provides: container.Key{Type: "*app.UserService"}, Requires: []container.Key{{Type: "*app.UserRepository"}}, Lifetime: container.Singleton},
	}
	if violations := container.Validate(graph); violations != nil {
		fmt.Println(violations)
		return
	}
	fmt.Println("graph is sound")
	// Output: graph is sound
}

func ExampleValidate() {
	graph := []container.Descriptor{{
		Provider: "NewUserService",
		Provides: container.Key{Type: "*app.UserService"},
		Requires: []container.Key{{Type: "*app.UserRepository"}},
		Lifetime: container.Singleton,
	}}
	for _, violation := range container.Validate(graph) {
		fmt.Println(violation)
	}
	// Output:
	// missing binding: *app.UserRepository: required by NewUserService
}

func ExampleKey_String() {
	key := container.Key{Type: "*postgres.Repository", Qualifier: "read"}
	fmt.Println(key.String())
	// Output: *postgres.Repository#read
}

func ExampleKey_Validate() {
	if err := (container.Key{Type: "*app.UserService"}).Validate(); err != nil {
		fmt.Println(err)
	}
	if err := (container.Key{Type: "app User"}).Validate(); err != nil {
		fmt.Println(err)
	}
	// Output: container: key.type: want no whitespace
}

func ExampleParseLifetime() {
	lifetime, err := container.ParseLifetime("singleton")
	fmt.Println(lifetime, err)
	// Output: singleton <nil>
}

func ExampleReplace() {
	rt := container.NewRuntime()
	if err := container.Replace[fmt.Stringer](rt, fakeStringer{}); err != nil {
		fmt.Println(err)
		return
	}

	value, ok := rt.Override(container.Key{Type: "fmt.Stringer"})
	fmt.Println(value.(fmt.Stringer).String(), ok)

	if err := rt.Seal(); err != nil {
		fmt.Println(err)
		return
	}
	err := container.Replace[fmt.Stringer](rt, fakeStringer{})
	fmt.Println(errors.Is(err, container.ErrAlreadyBooted))
	// Output:
	// fake true
	// true
}

func ExampleRuntime_Unused() {
	rt := container.NewRuntime()
	_ = container.Replace[fmt.Stringer](rt, fakeStringer{})
	fmt.Println(rt.Unused())
	// Output: container: overrides nothing consumed: fmt.Stringer
}

// fakeStringer is the replacement the examples install for fmt.Stringer.
type fakeStringer struct{}

func (fakeStringer) String() string { return "fake" }
