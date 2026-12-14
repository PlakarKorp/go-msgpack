# MessagePack encoding for Go

[![PkgGoDev](https://pkg.go.dev/badge/github.com/PlakarKorp/go-msgpack)](https://pkg.go.dev/github.com/PlakarKorp/go-msgpack)

This is a fork of [vmihailenco/msgpack](https://github.com/vmihailenco/msgpack) v5.4.1, maintained
by [Plakar](https://github.com/PlakarKorp). Upstream has had no release since 2023. The fork keeps
its API and the bytes it encodes; the first goal is safe decoding of untrusted input.

## Resources

- [Reference](https://pkg.go.dev/github.com/PlakarKorp/go-msgpack)
- [Examples](https://pkg.go.dev/github.com/PlakarKorp/go-msgpack#pkg-examples)

## Features

- Primitives, arrays, maps, structs, time.Time and interface{}.
- [CustomEncoder]/[CustomDecoder] interfaces for custom encoding.
- [Extensions](https://pkg.go.dev/github.com/PlakarKorp/go-msgpack#example-RegisterExt) to encode
  type information.
- Renaming fields via `msgpack:"my_field_name"` and alias via `msgpack:"alias:another_name"`.
- Omitting individual empty fields via `msgpack:",omitempty"` tag or all
  [empty fields in a struct](https://pkg.go.dev/github.com/PlakarKorp/go-msgpack#example-Marshal-OmitEmpty).
- [Map keys sorting](https://pkg.go.dev/github.com/PlakarKorp/go-msgpack#Encoder.SetSortMapKeys).
- Encoding/decoding all
  [structs as arrays](https://pkg.go.dev/github.com/PlakarKorp/go-msgpack#Encoder.UseArrayEncodedStructs)
  or
  [individual structs](https://pkg.go.dev/github.com/PlakarKorp/go-msgpack#example-Marshal-AsArray).
- [Encoder.SetCustomStructTag] with [Decoder.SetCustomStructTag] can turn msgpack into drop-in
  replacement for any tag.
- Simple but very fast and efficient
  [queries](https://pkg.go.dev/github.com/PlakarKorp/go-msgpack#example-Decoder.Query).

[customencoder]: https://pkg.go.dev/github.com/PlakarKorp/go-msgpack#CustomEncoder
[customdecoder]: https://pkg.go.dev/github.com/PlakarKorp/go-msgpack#CustomDecoder
[encoder.setcustomstructtag]:
  https://pkg.go.dev/github.com/PlakarKorp/go-msgpack#Encoder.SetCustomStructTag
[decoder.setcustomstructtag]:
  https://pkg.go.dev/github.com/PlakarKorp/go-msgpack#Decoder.SetCustomStructTag

## Installation

go-msgpack supports the last two Go releases.

```shell
go get github.com/PlakarKorp/go-msgpack
```

Code using vmihailenco/msgpack v5 only needs its import path changed.

## Quickstart

```go
import "github.com/PlakarKorp/go-msgpack"

func ExampleMarshal() {
    type Item struct {
        Foo string
    }

    b, err := msgpack.Marshal(&Item{Foo: "bar"})
    if err != nil {
        panic(err)
    }

    var item Item
    err = msgpack.Unmarshal(b, &item)
    if err != nil {
        panic(err)
    }
    fmt.Println(item.Foo)
    // Output: bar
}
```

## Contributors

Thanks to Vladimir Mihailenco and to all the
[people who contributed to the original library](https://github.com/vmihailenco/msgpack/graphs/contributors).
