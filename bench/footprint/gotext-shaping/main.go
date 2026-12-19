package main

import (
	"github.com/ZhijieGears/report/bench/adapt/gotext"
	"github.com/ZhijieGears/report/bench/footprint/measure"
)

func main() { measure.Run("shaping", gotext.PrepareShape, gotext.ShapeRun) }
