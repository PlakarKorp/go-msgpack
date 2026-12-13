module github.com/PlakarKorp/go-msgpack/compat

go 1.25

replace github.com/PlakarKorp/go-msgpack => ../

require (
	github.com/PlakarKorp/go-msgpack v0.0.0-00010101000000-000000000000
	github.com/vmihailenco/msgpack/v5 v5.4.1
)

require github.com/vmihailenco/tagparser/v2 v2.0.0 // indirect
