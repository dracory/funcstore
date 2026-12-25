# Func Store

[![Go Report Card](https://goreportcard.com/badge/github.com/dracory/funcstore)](https://goreportcard.com/report/github.com/dracory/funcstore)
[![PkgGoDev](https://pkg.go.dev/badge/github.com/dracory/funcstore)](https://pkg.go.dev/github.com/dracory/funcstore)

Func Store is a Go package that provides persistent storage and execution for
serverless functions (FaaS). Store a function once, get an ID, invoke it
anywhere — in any supported runtime.

It is runtime-agnostic by design: runtimes are pluggable via the `Runtime`
interface rather than bolted on. The root package contains only the store and
runtime interfaces. Runtime implementations live in separate packages and are
compiled only into applications that import them:

- **js** — JavaScript via [`dop251/goja`](https://github.com/dop251/goja), in `runtimes/goja`
- **js-ekuma** — JavaScript via [`hajimehoshi/ekuma`](https://github.com/hajimehoshi/ekuma), in `runtimes/ekuma` (ES2026, pure Go; API is unstable)
- **go** — Go via [`traefik/yaegi`](https://github.com/traefik/yaegi), in `runtimes/yaegi` (Go interpreter; trusted code only)
- **php** — PHP via [`titpetric/phpscript`](https://github.com/titpetric/phpscript), in `runtimes/php`
- **lua** — Lua 5.5 via [`modernc.org/lua`](https://gitlab.com/cznic/lua), in `runtimes/lua` (sandboxed, experimental)
- **wasm** — WebAssembly via [`wazero`](https://github.com/tetratelabs/wazero), in `runtimes/wasm` (WASI JSON stdio contract)

Backed by [`dracory/neat`](https://github.com/dracory/neat), so it works with
any supported database (SQLite, MySQL, Postgres, etc.) through a single
`*sql.DB`.

## Table of contents

1. [Features](#features)
2. [Installation](#installation)
3. [Quick start](#quick-start)
4. [Functions & versions](#functions--versions)
5. [Groups](#groups)
6. [Runtimes](#runtimes)
7. [Testing](#testing)
8. [License](#license)

## Features

- **Persistent function registry** — functions are stored in the database with
  alias/alias-path lookup, metadata, timeout and memory-limit settings.
- **Pluggable runtimes** — implement `Runtime`/`Program` to add new languages.
- **Source versioning** — every save snapshots the source; `FunctionRestore`
  rolls back to any previous version.
- **Groups** — hierarchical organisation with denormalised paths
  (`GroupCreate` resolves `Path` automatically).
- **Invoke by ID, alias path, or alias** — `FunctionInvoke` tries each in turn.
- **Compile-checked on save** — `FunctionCreate` fails fast if the source does
  not compile under the registered runtime.
- **Auto-migration** — optional schema bootstrap via `AutomigrateEnabled`.

## Installation

```bash
go get github.com/dracory/funcstore
```

## Quick start

```go
package main

import (
    "context"
    "database/sql"
    _ "modernc.org/sqlite" // or your preferred driver

    "github.com/dracory/funcstore"
    funcgoja "github.com/dracory/funcstore/runtimes/goja"
)

func main() {
    db, err := sql.Open("sqlite", "file:faas.db")
    if err != nil {
        panic(err)
    }

    store, err := funcstore.NewStore(funcstore.StoreOptions{
        DB:                 db,
        Driver:             "sqlite",
        Runtimes:           []funcstore.Runtime{funcgoja.NewRuntime()},
        AutomigrateEnabled: true,
    })
    if err != nil {
        panic(err)
    }

    ctx := context.Background()

    err = store.FunctionCreate(ctx, funcstore.NewFunction().
        SetRuntime(funcgoja.RuntimeName).
        SetSource("return input * 2").
        SetAlias("double"))
    if err != nil {
        panic(err)
    }

    out, err := store.FunctionInvoke(ctx, "double", 21) // -> 42
    if err != nil {
        panic(err)
    }
    println(out.(int64))
}
```

## Functions & versions

`FunctionInterface` exposes fluent setters/getters (`SetRuntime`, `SetSource`,
`SetAlias`, `SetTimeoutMs`, `SetMetadata`, ...). On every update the current
source is snapshotted into `funcstore_function_versions`; manage them with
`FunctionVersionList`, `FunctionVersionGet`, `FunctionVersionDelete`, and
`FunctionRestore` (which first snapshots the live source so the rollback itself
is recoverable).

## Groups

Groups form a tree (`parent_id` + denormalised `path`). `GroupCreate` accepts a
group whose `Parent` is either an ID or a path, and refuses to delete
non-empty groups unless `DeleteOpts.Cascade` is set.

## Runtimes

A `Runtime` compiles source into a `Program`; `Program.Run(input)` executes it
with a per-invocation timeout. Register the implementations you need via
`StoreOptions.Runtimes`.

The root `funcstore` package does not provide runtime implementations. Import
only the runtime packages your application uses; other runtime engines are not
compiled or linked into the application.

| Package | Runtime name | Engine | Example |
| --- | --- | --- | --- |
| `runtimes/goja` | `js` | Goja JavaScript | [`examples/goja`](examples/goja) |
| `runtimes/ekuma` | `js-ekuma` | Ekuma JavaScript | [`examples/ekuma`](examples/ekuma) |
| `runtimes/yaegi` | `go` | Yaegi Go interpreter | [`examples/yaegi`](examples/yaegi) |
| `runtimes/php` | `php` | phpscript | [`examples/php`](examples/php) |
| `runtimes/lua` | `lua` | Lua 5.5 | [`examples/lua`](examples/lua) |
| `runtimes/wasm` | `wasm` | wazero WebAssembly | [`examples/wasm`](examples/wasm) |

Each package exposes `NewRuntime()` and a `RuntimeName` constant. For example,
to use Goja:

```go
import funcgoja "github.com/dracory/funcstore/runtimes/goja"

Runtimes: []funcstore.Runtime{
    funcgoja.NewRuntime(),
}
```

JavaScript sources in both JavaScript runtimes receive input as the global
`input` and can use `return` directly:

```js
return input.x * 2
```

### Ekuma

Ekuma implements modern JavaScript in pure Go, but its Go API is unstable. Use
`funcekuma.RuntimeName` (`js-ekuma`) when registering functions.

### Yaegi

Yaegi sources are complete Go programs that must define:

```go
func faasRun(input map[string]interface{}) interface{}
```

The Yaegi runtime exposes much of the Go standard library and is **not** a
sandbox. Only use it for trusted function sources.

### PHP

The PHP runtime sandboxes filesystem access to `data/faas/files` relative to
the working directory. PHP scripts write their response with `echo` or `print`;
response headers set with `header()` are returned in the invocation result.

### Lua

Lua sources are chunks whose input is available as the global `input`:

```lua
return input.x * 2
```

Tables are converted to Go maps and slices. Multiple Lua return values are
returned as `[]any`; empty tables are treated as arrays. Before user code
runs, the runtime removes `os`, `io`, `package`, `require`, `debug`, `load`,
`loadfile`, and `dofile`. Binary Lua chunks are rejected. The remaining
standard libraries include `string`, `table`, `math`, `utf8`, and `coroutine`.
Memory-limit enforcement is not currently available.

### WebAssembly

The WebAssembly runtime uses wazero and executes compiled `.wasm` binaries; it
does not compile source languages or `.wat` files. Store the binary as base64
text in the function source. Guests must be WASI command modules that read one
JSON value from stdin and write exactly one JSON value to stdout:

```text
funcstore input  → JSON → guest stdin
guest stdout     → JSON → funcstore result
```

For example, a TinyGo guest can read `os.Stdin` and write the result with
`json.NewEncoder(os.Stdout)`. Diagnostic output should be written to stderr;
stdout must contain only the JSON result.

Guests are instantiated fresh for every invocation. They receive no arguments,
environment variables, filesystem mounts, or network access. The default memory
limit is 64 MiB per instance. It can be changed with
`funcwasm.WithMemoryLimitPages(pages)`; one WebAssembly page is 64 KiB.
Captured stdout is limited to 1 MiB by default and can be changed with
`funcwasm.WithOutputLimitBytes(bytes)`.

See [`examples/wasm`](examples/wasm) for a complete runnable example, including
the small WAT module used to produce the embedded `.wasm` fixture.

## Testing

```bash
go test ./...
```

Tests run against in-memory SQLite via `modernc.org/sqlite` — no external
services required.

## License

This project is licensed under the MIT License. You can find a copy of the
license at [LICENSE](LICENSE).
