//go:build tinygo

package main

// Example handler WASM plugin
// Build with: tinygo build -o handler.wasm -target=wasi main.go

import "fmt"

func main() {
	fmt.Println("Handler WASM Plugin initialized")
}

// TODO: Implement handler logic in WASM
