package main

import (
	"os"

	"github.com/ZhijieGears/barcode"
	"github.com/ZhijieGears/calendar"
	gearkit "github.com/ZhijieGears/gearkit/go"

	"github.com/ZhijieGears/report"
)

var version = "dev"

func main() {
	os.Exit(gearkit.Main(gearkit.Gear{
		Name: "report", Version: version, Manifest: report.Manifest, Open: report.Open,
		Needs: map[string][]byte{"barcode": barcode.Manifest, "calendar": calendar.Manifest},
	}, os.Args[1:], os.Stdout, os.Stderr))
}
