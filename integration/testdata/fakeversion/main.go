// Command fakeversion stands in for a flutree binary that was upgraded on disk:
// `--version` prints the version it was built with (go build -ldflags "-X main.version=...").
package main

import "fmt"

var version = "9.9.9"

func main() {
	fmt.Println(version)
}
