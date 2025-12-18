//go:build tinygo

package main

// Example L4 filter WASM plugin
// Build with: tinygo build -o l4-filter.wasm -target=wasi main.go

import "fmt"

func main() {
	fmt.Println("L4 Filter WASM Plugin initialized")
}

// TODO: Implement WASM host functions
// export filter_connect
// export filter_data
