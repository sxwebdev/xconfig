module github.com/sxwebdev/xconfig/tests/integration

go 1.27.0

toolchain go1.27.5

require (
	github.com/go-playground/validator/v10 v10.30.6
	github.com/sxwebdev/xconfig v0.5.0
	github.com/sxwebdev/xconfig/decoders/xconfigjson v0.0.0
	github.com/sxwebdev/xconfig/decoders/xconfigyaml v0.0.0
)

require (
	github.com/gabriel-vasile/mimetype v1.4.16 // indirect
	github.com/go-playground/locales v0.14.2 // indirect
	github.com/go-playground/universal-translator v0.18.2 // indirect
	github.com/goccy/go-yaml v1.19.2 // indirect
	github.com/leodido/go-urn v1.5.0 // indirect
	golang.org/x/crypto v0.62.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/text v0.45.0 // indirect
)

replace github.com/sxwebdev/xconfig => ../../

replace github.com/sxwebdev/xconfig/decoders/xconfigyaml => ../../decoders/xconfigyaml

replace github.com/sxwebdev/xconfig/decoders/xconfigjson => ../../decoders/xconfigjson
