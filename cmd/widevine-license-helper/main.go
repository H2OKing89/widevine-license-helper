package main

import (
	"io"
	"os"
)

func main() { os.Exit(run(os.Stdin, os.Stdout)) }

func run(in io.Reader, out io.Writer) int {
	return runSession(in, out, options{supported: configSupported})
}
