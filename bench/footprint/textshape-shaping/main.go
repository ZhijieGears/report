package main

import (
	"github.com/ZhijieGears/report/bench/adapt/textshape"
	"github.com/ZhijieGears/report/bench/footprint/measure"
)

func main() { measure.Run("shaping", textshape.PrepareShape, textshape.ShapeRun) }
