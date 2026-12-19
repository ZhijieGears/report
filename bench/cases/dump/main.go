// Command dump writes the cases of a part (bench/cases) as JSON, for the candidates measured natively that cannot
// generate them (bench/subsetter-native/run.sh): go run ./cases/dump <part>.
package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/ZhijieGears/report/bench/adapt/fonts"
	"github.com/ZhijieGears/report/bench/cases"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: dump <part>")
		os.Exit(2)
	}
	src, err := cases.Of(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	cs, _, err := src.Read(os.Args[1], fonts.Root())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := json.NewEncoder(os.Stdout).Encode(cs); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
