package main

import (
	"github.com/ZhijieGears/report/bench/adapt/tdewolff"
	"github.com/ZhijieGears/report/bench/footprint/measure"
)

func main() { measure.Run("subset", tdewolff.Prepare, tdewolff.Run) }
