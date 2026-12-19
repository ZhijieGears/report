package main

import (
	"os"

	gearkit "github.com/ZhijieGears/gearkit/go"

	"github.com/ZhijieGears/report"
)

var version = "dev"

func main() {
	os.Exit(gearkit.Main(gearkit.Gear{
		Name: "report", Version: version, Manifest: report.Manifest, Open: report.Open,
	}, os.Args[1:], os.Stdout, os.Stderr))
}
