package main

import (
	"fmt"
	"github.com/MiguelRodo/authmjr"
	"os"
)

var version = "dev"

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println("authmjr", version)
		return
	}
	if err := authmjr.Run("authmjr", os.Args[1:], nil); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
