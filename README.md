# go-msgpack

A [MessagePack](https://github.com/msgpack/msgpack/blob/master/spec.md)
implementation for Go, written to replace
[vmihailenco/msgpack](https://github.com/vmihailenco/msgpack) v5 in plakar
and kloset.

- **Byte-compatible with vmihailenco/msgpack v5.4.1.** Go values encode to
  the same bytes, so content-addressed objects keep their address, and
  data written by one decodes with the other. `compat/` checks this
  against the real library, on fixed values and by differential fuzzing.
- **Safe on hostile input.** Decoding never panics, bounds nesting
  (`SetMaxDepth`, custom codecs included) and skips values iteratively.
  What it allocates ahead of a container is bounded by the input it was
  given, halved at each nesting level, and counted in elements: a slice of
  large structs still costs one element's size per claimed element, up to
  1024 from a reader. `DecodeArrayLen` and friends return the length the
  input claims; a `CustomDecoder` must not allocate from it blindly.
- **Faster.** See below: 2-3x on struct encoding, 1.4-1.8x on decoding,
  with less memory.
- 100% statement coverage, fuzzed, race-tested.

```go
b, err := msgpack.Marshal(v)
err = msgpack.Unmarshal(b, &v)

enc := msgpack.NewEncoder(w)
err = enc.Encode(v)
dec := msgpack.NewDecoder(r)
err = dec.Decode(&v) // io.EOF at the end of the stream
```

## Differences from vmihailenco/msgpack

Encoding is identical, with one deliberate exception: `Encoder` sorts map
keys by default, so equal values always encode to equal bytes.
`SetSortMapKeys(false)` restores Go's map order.

Decoding accepts everything vmihailenco/msgpack accepts, except where it
silently loses data or crashes. Where they differ:

| Input | vmihailenco/msgpack | here |
|---|---|---|
| integer too large for its target (`300` into `int8`) | truncated | error |
| negative integer into an unsigned target | wraps | error |
| float64 beyond float32 range into `float32` | `+Inf` | error |
| uint64 above 2^63 into a float | negative number | exact |
| timestamp with nanoseconds > 999999999 | accepted | error |
| array length differing from a Go array's | truncated or zero-padded | error |
| unhashable map key (`[]any` into `map[any]any`) | panic | error |
| struct with an unexported embedded pointer | panic | decoded |
| array or map header claiming 2^32 elements | allocates up to 16 GiB | fails at the end of input |
| deeply nested input | stack overflow | `ErrMaxDepth` |
| extension header before a map | accepted | error |
| nil into a `[]string` already holding values (a repeated key) | values kept | nil, as for any other slice |

Interning (`intern` tag option, `UseInternedStrings`) and `Query` are not
implemented; a struct tag asking for interning is an error rather than
silently producing incompatible bytes.

## Feature comparison

Checked against vmihailenco/msgpack v5, tinylib/msgp, ugorji/go/codec,
shamaton/msgpack v2 and hashicorp/go-msgpack v2.

Implemented:

- the whole format: every integer, float, str, bin, array, map and ext
  form, the timestamp extension in its three sizes, nil and booleans;
- `Marshal`, `Unmarshal`, `Append`, streaming `Encoder`/`Decoder` with
  `Reset`, `EncodeMulti`/`DecodeMulti`, `EncodeValue`/`DecodeValue`;
- the low-level API: `Encode*`/`Decode*` per type, length headers,
  `PeekCode`, `Skip`, `DecodeRaw`, `RawMessage`, `RawExt`, `Valid`;
- struct tags: renaming, `-`, `omitempty` (with `IsZero`), `inline`,
  `noinline`, `alias:`, `as_array`/`asArray`, embedded structs and
  pointers, custom tag names (`SetCustomStructTag`);
- `CustomEncoder`/`CustomDecoder`, `Marshaler`/`Unmarshaler`,
  `encoding.BinaryMarshaler`, `encoding.TextMarshaler`, extensions
  (`RegisterExt`), `time.Time` and `time.Duration`, `error` values;
- options: `SetSortMapKeys`, `SetOmitEmpty`, `UseArrayEncodedStructs`,
  `UseCompactInts`, `UseCompactFloats`, `UseLooseInterfaceDecoding`,
  `DisallowUnknownFields`, `SetMaxDepth`;
- decoding into `any` with the wire types kept (`int8`, `uint32`,
  `float32`, ...) or loosened to `int64`/`uint64`/`float64`.

Not implemented, on purpose:

- code generation (tinylib/msgp, ugorji codecgen): reflection with cached
  codecs is fast enough here and keeps the API of vmihailenco/msgpack;
- string interning and dictionaries, `Query`, `SetMapDecoder`
  (vmihailenco/msgpack);
- zero-copy decoding into the input buffer (tinylib/msgp, ugorji):
  decoded strings and byte slices never alias the input;
- structs keyed by integers, `MissingFielder`, `complex64/128` (ugorji);
- MessagePack to JSON conversion (tinylib/msgp): see
  `examples/msgpack2json`.

## Performance

`cd compat && go test -run '^$' -bench .` on an Apple M4 Pro, ns/op
(allocated bytes):

| | go-msgpack | vmihailenco/msgpack |
|---|---|---|
| Marshal kloset-like entry | 303 (312 B) | 617 (1128 B) |
| Marshal object with 64 chunks | 4750 (5.3 KiB) | 12975 (21 KiB) |
| Marshal 256 int64 | 1296 | 4362 |
| Unmarshal entry | 583 | 806 |
| Unmarshal object with 64 chunks | 8317 | 12899 |
| 100 entries, a new Decoder each over an io.LimitReader, as kloset reads a dirpack | 73 µs (103 KiB) | 135 µs (468 KiB) |
| 100 entries through one Encoder and one Decoder | 117 µs | 124 µs |
| Marshal `map[string]any`, 5 keys | 442 | 353 |
| Unmarshal `[]string`, 8 short strings | 259 | 221 |

The `map[string]any` case is slower because keys are sorted; vmihailenco
does not sort them by default.

## Examples

- `examples/msgpack2json`: prints each value of a stream as JSON.
- `examples/msgpackcheck`: walks a stream without decoding it and reports
  the offset of the first malformed value.
- `examples/stress`: round-trips random values from many goroutines while
  others decode garbage and register extensions; run it with `-race`.

## Testing

```
go test -race ./...
go test -run '^$' -fuzz FuzzDecode ./
go test -run '^$' -fuzz FuzzRoundTrip ./
cd compat && go test ./... && go test -run '^$' -fuzz FuzzDifferential ./
cd compat && go test -run '^$' -bench . ./
```

`compat/` is a separate module so that the library itself has no
dependency.
