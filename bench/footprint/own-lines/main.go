package main

import (
	"github.com/ZhijieGears/report/bench/adapt/own"
	"github.com/ZhijieGears/report/bench/footprint/measure"
)

func main() { measure.Run("lines", own.PrepareBreaks, own.BreaksRun) }
