//go:build js && wasm

// Command wasm exposes the parser to the browser. It registers r6dissect.parse(bytes, movement), which
// takes a .rec file as a Uint8Array and returns the round as a JSON string (the same JSON as
// `r6-dissect -m round.rec`), or throws on error. Build: scripts/build-wasm.sh.
package main

import (
	"bytes"
	"encoding/json"
	"syscall/js"

	"github.com/nicktstewart/r6-dissect/dissect"
	"github.com/rs/zerolog"
)

var Version = "dev"

func parse(data []byte, movement bool) (string, error) {
	r, err := dissect.NewReader(bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	r.ReadMovement = movement
	if err := r.Read(); !dissect.Ok(err) {
		return "", err
	}
	out, err := json.Marshal(r.Export())
	return string(out), err
}

func main() {
	zerolog.SetGlobalLevel(zerolog.ErrorLevel)
	api := js.Global().Get("Object").New()
	api.Set("version", Version)
	api.Set("parse", js.FuncOf(func(this js.Value, args []js.Value) (result any) {
		defer func() {
			if p := recover(); p != nil {
				result = js.Global().Get("Error").New("r6-dissect: parser panic")
			}
		}()
		if len(args) < 1 || args[0].Type() != js.TypeObject {
			return js.Global().Get("Error").New("r6dissect.parse(bytes: Uint8Array, movement?: boolean)")
		}
		data := make([]byte, args[0].Get("length").Int())
		js.CopyBytesToGo(data, args[0])
		movement := len(args) < 2 || args[1].Truthy()
		s, err := parse(data, movement)
		if err != nil {
			return js.Global().Get("Error").New(err.Error())
		}
		return s
	}))
	js.Global().Set("r6dissect", api)
	select {}
}
