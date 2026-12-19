package main

import (
	"github.com/ZhijieGears/report/bench/adapt/seehuhn"
	"github.com/ZhijieGears/report/bench/footprint/measure"
)

func main() { measure.Run("subset", seehuhn.Prepare, seehuhn.Run) }
