# Container

**Documentation:** <https://concertalis.github.io/container/> — guides, the public contract ADR and the API reference.

Dependency injection descriptors, graph compiler and generated plain-Go runtime.

> **Status: v0.1.0, contract only.** v0.1.0 publishes the public contract in
> [ADR 0001](docs/adr/0001-public-contract.md); no implementation ships yet, so
> the importable package carries only its package documentation. The proposed
> surface comes from the
> [ecosystem specification](https://github.com/concertalis/documentation/blob/master/spec/concertalis-ecosystem-spec.md) (§3 Container).

## Module

```text
github.com/concertalis/container
```

## Place in the ecosystem

| | |
|---|---|
| Layer | foundation |
| Umbrella milestone | M1 |
| Ecosystem dependencies | `contracts` |
| Optional adapters | none |
| Used by | `kernel`, `concertalis` |

No global service locator. Generated code calls constructors directly.

Every Concertalis component works without the framework distribution, an LLM,
MCP, a network connection or telemetry.

## License

BSD-3-Clause. See [LICENSE](LICENSE).

---

Part of the Concertalis ecosystem. A Phillarmonic Software project.
